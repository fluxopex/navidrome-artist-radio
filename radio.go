package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
)

const (
	// Navidrome stops a call after 30 seconds. Lookups that may leave the server end well before
	// that, and reading the library soon after.
	outsideLimit = 5_000
	libraryLimit = 10_000

	maxArtistAlbums  = 60
	maxSimilarAlbums = 3
	minSimilarPools  = 30
	maxWidened       = 10
)

// reach limits how far a radio goes to services outside Navidrome, so they don't refuse the plugin.
type reach struct {
	topSongs int // artists whose top songs may be looked up
	widen    int // similar artists whose own similar artists may be looked up
}

var (
	fullReach = reach{topSongs: 5, widen: 3}
	// Navidrome builds playlist and genre mixes from five song radios at once.
	songReach = reach{topSongs: 2, widen: 1}
)

// radio builds one answer for one listener.
type radio struct {
	library library
	store   store
	set     settings
	rng     *rand.Rand
	clock   func() int64 // milliseconds
	log     func(message string)
	started int64
}

// byArtist builds radio for an artist and remembers it, so later requests can stay on that artist.
func (r *radio) byArtist(artistID string, count int) []song {
	songs := r.build(artistID, count, fullReach, r.past(nil, song{}))
	r.remember(songs)
	if r.set.stayOnArtist && len(songs) > 0 {
		r.store.saveSession(r.library.user, session{ArtistID: artistID, Songs: ids(songs)})
	}
	return songs
}

// bySong continues the current artist radio if the song came from it. Otherwise it builds radio for
// the song's artist.
func (r *radio) bySong(songID string, count int) []song {
	user := r.library.user
	var current session
	if r.set.stayOnArtist {
		current = r.store.session(user)
	}
	if slices.Contains(current.Songs, songID) {
		songs := r.build(current.ArtistID, count, songReach, r.past(current.Songs, song{ID: songID}))
		r.remember(songs)
		r.store.extendSession(user, current.ArtistID, ids(songs))
		return songs
	}

	start, err := r.library.song(songID)
	if err != nil {
		r.log(err.Error())
		return nil
	}
	// A song by the same artist doesn't end their radio. Navidrome asks about some of them itself when
	// a radio comes up short.
	if current.ArtistID != "" && !start.involves(current.ArtistID) {
		r.store.saveSession(user, session{})
	}
	if !r.set.songRadio || !start.mainArtist().isReal() {
		return nil
	}
	songs := r.build(start.mainArtist().ID, count, songReach, r.past(nil, start))
	r.remember(songs)
	return songs
}

// byAlbum builds radio for an album's artist. Later requests don't stay on that artist, because some
// apps use the same request to list similar albums.
func (r *radio) byAlbum(albumID string, count int) []song {
	if !r.set.albumRadio {
		return nil
	}
	start, err := r.library.album(albumID)
	if err != nil {
		r.log(err.Error())
		return nil
	}
	if !start.owner().isReal() {
		return nil
	}
	songs := r.build(start.owner().ID, count, fullReach, r.past(nil, song{}))
	r.remember(songs)
	return songs
}

// past gathers what the listener has heard.
func (r *radio) past(served []string, start song) history {
	past := history{recent: map[string]bool{}, served: map[string]bool{}, start: start}
	if r.set.avoidRepeats {
		for _, sent := range r.store.recent(r.library.user, r.clock()/1000) {
			for _, id := range sent.Songs {
				past.recent[id] = true
			}
		}
	}
	for _, id := range served {
		past.served[id] = true
	}
	return past
}

func (r *radio) remember(songs []song) {
	if r.set.avoidRepeats && len(songs) > 0 {
		r.store.addRecent(r.library.user, ids(songs), r.clock()/1000)
	}
}

func (r *radio) spent() int64 {
	return r.clock() - r.started
}

// found is an artist with the songs read from the library.
type found struct {
	artist  artist
	weight  float64
	songs   []song
	top     []topSong
	topRead bool // the store had an answer about top songs
}

// build makes a radio of up to count songs for an artist.
func (r *radio) build(artistID string, count int, limits reach, past history) []song {
	if artistID == "" || count <= 0 {
		return nil
	}
	chosen, err := r.read(artist{ID: artistID}, 1, maxArtistAlbums)
	if err != nil {
		r.log(err.Error())
		return nil
	}

	var similar []*found
	share, others := r.set.split(count)
	if others > 0 || len(chosen.songs) < share*2 {
		similar = r.readSimilar(chosen.artist, count)
	}
	r.readTopSongs(append([]*found{chosen}, similar...), limits.topSongs)

	toPool := func(f *found) *pool {
		return newPool(f.artist.ID, f.weight, f.songs, f.top, past, r.set, r.rng)
	}
	pools := make([]*pool, len(similar))
	for i, f := range similar {
		pools[i] = toPool(f)
	}
	widen := func() []*pool {
		var wider []*pool
		for _, f := range r.readWider(chosen.artist, similar, limits.widen) {
			wider = append(wider, toPool(f))
		}
		return wider
	}
	songs := buildMix(count, r.set, toPool(chosen), pools, widen, r.rng)
	r.log(fmt.Sprintf("Built radio for %s: %d of %d songs, %d similar artists, %d ms",
		chosen.artist.Name, len(songs), count, len(similar), r.spent()))
	return songs
}

// readSimilar reads the songs of similar artists, closest first. With a long list it reads a random
// part, which is enough to fill the radio.
func (r *radio) readSimilar(chosen artist, count int) []*found {
	artists, err := r.library.similar(chosen.ID, r.set.similarArtists)
	if err != nil {
		r.log(err.Error())
		return nil
	}
	artists = slices.DeleteFunc(artists, func(a artist) bool { return a.ID == chosen.ID })

	places := r.rng.Perm(len(artists))
	if enough := max(minSimilarPools, 2*count/r.set.maxPerSimilar); len(places) > enough {
		places = places[:enough]
	}
	slices.Sort(places)
	var similar []*found
	for _, place := range places {
		if r.spent() > libraryLimit {
			break
		}
		if f := r.readOther(chosen, artists[place], closeness(place, len(artists), r.set)); f != nil {
			similar = append(similar, f)
		}
	}
	return similar
}

// readWider reads artists similar to the closest similar artists.
func (r *radio) readWider(chosen artist, similar []*found, count int) []*found {
	known := map[string]bool{chosen.ID: true}
	for _, f := range similar {
		known[f.artist.ID] = true
	}
	var wider []*found
	for _, from := range similar[:min(count, len(similar))] {
		if r.spent() > outsideLimit {
			break
		}
		artists, err := r.library.similar(from.artist.ID, r.set.similarArtists)
		if err != nil {
			r.log(err.Error())
			continue
		}
		added := 0
		for _, a := range artists {
			if known[a.ID] {
				continue
			}
			if added == maxWidened || r.spent() > libraryLimit {
				break
			}
			known[a.ID] = true
			if f := r.readOther(chosen, a, 1); f != nil {
				wider = append(wider, f)
				added++
			}
		}
	}
	return wider
}

// readOther reads an artist other than the chosen one, leaving out songs they made together. Those
// belong to the chosen artist's share.
func (r *radio) readOther(chosen, a artist, weight float64) *found {
	f, err := r.read(a, weight, maxSimilarAlbums)
	if err != nil {
		r.log(err.Error())
		return nil
	}
	f.songs = slices.DeleteFunc(f.songs, func(s song) bool { return s.isBy(chosen) })
	if len(f.songs) == 0 {
		return nil
	}
	return f
}

// read gathers an artist's songs from up to maxAlbums of their albums.
func (r *radio) read(a artist, weight float64, maxAlbums int) (*found, error) {
	details, albums, err := r.library.artist(a.ID)
	if err != nil {
		return nil, err
	}
	f := &found{artist: details, weight: weight}
	if r.set.songChoice != songChoiceRandom {
		f.top, f.topRead = r.store.topSongs(details.ID)
	}
	for _, id := range r.chooseAlbums(albums, f.top, maxAlbums) {
		if r.spent() > libraryLimit {
			break
		}
		content, err := r.library.album(id)
		if err != nil {
			r.log(err.Error())
			continue
		}
		for _, s := range content.Songs {
			if s.isBy(details) {
				f.songs = append(f.songs, s)
			}
		}
	}
	if len(f.songs) == 0 {
		f.songs, err = r.library.searchSongs(details)
	}
	return f, err
}

// chooseAlbums returns up to count albums in random order. When it can't return them all, at least
// one is fully random and the rest are those with top songs, if there are any.
func (r *radio) chooseAlbums(albums []string, top []topSong, count int) []string {
	chosen := slices.Clone(albums)
	r.rng.Shuffle(len(chosen), func(i, j int) { chosen[i], chosen[j] = chosen[j], chosen[i] })
	if len(chosen) <= count {
		return chosen
	}
	hasTop := map[string]bool{}
	for _, s := range top {
		hasTop[s.AlbumID] = true
	}
	rest := chosen[1:]
	slices.SortStableFunc(rest, func(a, b string) int {
		switch {
		case hasTop[a] == hasTop[b]:
			return 0
		case hasTop[a]:
			return -1
		default:
			return 1
		}
	})
	return chosen[:count]
}

// readTopSongs looks up top songs the store doesn't have, for the first artists in the list.
func (r *radio) readTopSongs(artists []*found, count int) {
	if r.set.songChoice == songChoiceRandom {
		return
	}
	for _, f := range artists {
		if f.topRead {
			continue
		}
		if count == 0 || r.spent() > outsideLimit {
			return
		}
		count--
		songs, err := r.library.topSongs(f.artist)
		if err != nil {
			r.log(err.Error())
			continue
		}
		for _, s := range songs {
			f.top = append(f.top, topSong{ID: s.ID, AlbumID: s.AlbumID})
		}
		r.store.saveTopSongs(f.artist.ID, f.top)
	}
}

func ids(songs []song) []string {
	list := make([]string, len(songs))
	for i, s := range songs {
		list[i] = s.ID
	}
	return list
}
