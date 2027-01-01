package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// fakeServer answers Subsonic calls from a made-up library, in the shape Navidrome uses.
type fakeServer struct {
	names    map[string]string   // artist ID to name
	albums   map[string][]string // artist ID to album IDs
	owners   map[string]string   // album ID to artist ID
	songs    map[string][]song   // album ID to songs
	similar  map[string][]string // artist ID to artist IDs
	top      map[string][]string // artist ID to song IDs
	hidden   map[string]bool     // artists the listener can't see
	broken   map[string]bool     // endpoints that fail
	slow     map[string]int64    // endpoint to milliseconds
	calls    map[string]int      // endpoint to number of calls
	now      int64
	lastUser string
}

func newFakeServer() *fakeServer {
	return &fakeServer{
		names: map[string]string{}, albums: map[string][]string{}, owners: map[string]string{}, songs: map[string][]song{},
		similar: map[string][]string{}, top: map[string][]string{}, hidden: map[string]bool{}, broken: map[string]bool{},
		slow: map[string]int64{}, calls: map[string]int{}, now: 1_800_000_000_000,
	}
}

// addArtist adds an artist with albums of the same size. Song IDs look like "artist-album-track".
func (f *fakeServer) addArtist(id string, albums, songsEach int) {
	f.names[id] = "The " + id
	for a := range albums {
		albumID := fmt.Sprintf("%s-%d", id, a)
		f.albums[id] = append(f.albums[id], albumID)
		f.owners[albumID] = id
		for n := range songsEach {
			f.songs[albumID] = append(f.songs[albumID], f.newSong(fmt.Sprintf("%s-%d", albumID, n), albumID, id))
		}
	}
}

func (f *fakeServer) newSong(id, albumID, artistID string) song {
	by := []artist{{ID: artistID, Name: f.names[artistID]}}
	return song{ID: id, Title: "Song " + id, AlbumID: albumID, Artist: f.names[artistID], ArtistID: artistID, Artists: by, AlbumOwner: by}
}

func (f *fakeServer) find(songID string) (song, bool) {
	for _, songs := range f.songs {
		for _, s := range songs {
			if s.ID == songID {
				return s, true
			}
		}
	}
	return song{}, false
}

func (f *fakeServer) call(uri string) (string, error) {
	endpoint, rawQuery, _ := strings.Cut(uri, "?")
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return "", err
	}
	f.calls[endpoint]++
	f.now += 1 + f.slow[endpoint]
	f.lastUser = query.Get("u")
	if f.broken[endpoint] {
		return "", errors.New("broken")
	}
	id := query.Get("id")
	count, _ := strconv.Atoi(query.Get("count"))
	var body any
	switch endpoint {
	case "getArtist":
		if f.names[id] == "" || f.hidden[id] {
			return failed("Artist not found")
		}
		albums := []map[string]any{}
		for _, albumID := range f.albums[id] {
			albums = append(albums, map[string]any{"id": albumID})
		}
		body = map[string]any{"artist": map[string]any{"id": id, "name": f.names[id], "album": albums}}
	case "getArtistInfo2":
		similar := []map[string]any{}
		for _, other := range f.similar[id] {
			if len(similar) < count {
				similar = append(similar, map[string]any{"id": other, "name": f.names[other]})
			}
		}
		body = map[string]any{"artistInfo2": map[string]any{"similarArtist": similar}}
	case "getAlbum":
		songs, ok := f.songs[id]
		if !ok {
			return failed("Album not found")
		}
		owner := artist{ID: f.owners[id], Name: f.names[f.owners[id]]}
		body = map[string]any{"album": album{ID: id, Artist: owner.Name, ArtistID: owner.ID, Artists: []artist{owner}, Songs: songs}}
	case "getSong":
		s, ok := f.find(id)
		if !ok {
			return failed("Song not found")
		}
		body = map[string]any{"song": s}
	case "getTopSongs":
		songs := []song{}
		for _, songID := range f.top[id] {
			if s, ok := f.find(songID); ok && len(songs) < count {
				songs = append(songs, s)
			}
		}
		body = map[string]any{"topSongs": map[string]any{"song": songs}}
	case "search3":
		songs := []song{}
		for _, all := range f.songs {
			for _, s := range all {
				if strings.Contains(s.Artist, query.Get("query")) || strings.Contains(s.Title, query.Get("query")) {
					songs = append(songs, s)
				}
			}
		}
		body = map[string]any{"searchResult3": map[string]any{"song": songs}}
	default:
		return failed("Unknown endpoint " + endpoint)
	}
	answer := map[string]any{"status": "ok"}
	for key, value := range body.(map[string]any) {
		answer[key] = value
	}
	raw, err := json.Marshal(map[string]any{"subsonic-response": answer})
	return string(raw), err
}

func failed(message string) (string, error) {
	return `{"subsonic-response":{"status":"failed","error":{"code":70,"message":"` + message + `"}}}`, nil
}

// fakeStore keeps values in memory and lets them expire.
type fakeStore struct {
	values  map[string][]byte
	expires map[string]int64
	now     func() int64 // milliseconds
	broken  bool
}

func newFakeStore(now func() int64) *fakeStore {
	return &fakeStore{values: map[string][]byte{}, expires: map[string]int64{}, now: now}
}

func (f *fakeStore) get(key string) ([]byte, bool, error) {
	if f.broken {
		return nil, false, errors.New("broken")
	}
	value, ok := f.values[key]
	if !ok || f.now()/1000 >= f.expires[key] {
		return nil, false, nil
	}
	return value, true, nil
}

func (f *fakeStore) set(key string, value []byte, ttlSeconds int64) error {
	if f.broken {
		return errors.New("broken")
	}
	f.values[key], f.expires[key] = value, f.now()/1000+ttlSeconds
	return nil
}
