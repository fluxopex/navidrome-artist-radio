package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// topSongCount is always the same, because metadata agents cache their answers by count.
	topSongCount = 50
	// searchCount is how many songs to search through for an artist with no albums of their own.
	searchCount = 200
)

type artist struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// isReal is false for the names Navidrome uses when a song or album has no one artist.
func (a artist) isReal() bool {
	return a.ID != "" && a.Name != "Various Artists" && a.Name != "[Unknown Artist]"
}

type song struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	AlbumID    string   `json:"albumId"`
	Artist     string   `json:"artist"`
	ArtistID   string   `json:"artistId"`
	Artists    []artist `json:"artists"`
	AlbumOwner []artist `json:"albumArtists"`
	Starred    string   `json:"starred"`
	Rating     int      `json:"userRating"`
	PlayCount  int64    `json:"playCount"`
}

type album struct {
	ID       string   `json:"id"`
	Artist   string   `json:"artist"`
	ArtistID string   `json:"artistId"`
	Artists  []artist `json:"artists"`
	Songs    []song   `json:"song"`
}

// mainArtist returns the first artist credited on the song.
func (s song) mainArtist() artist {
	if len(s.Artists) > 0 {
		return s.Artists[0]
	}
	return artist{ID: s.ArtistID, Name: s.Artist}
}

// involves reports whether the artist is credited on the song or owns its album.
func (s song) involves(artistID string) bool {
	return s.ArtistID == artistID || slices.ContainsFunc(slices.Concat(s.Artists, s.AlbumOwner), func(a artist) bool { return a.ID == artistID })
}

// isBy reports whether the song is credited to the artist. On the artist's own albums that includes
// a joint credit tagged as a single name, such as "Artist feat. Guest".
func (s song) isBy(a artist) bool {
	if s.ArtistID == a.ID {
		return true
	}
	for _, credited := range s.Artists {
		if credited.ID == a.ID {
			return true
		}
	}
	for _, owner := range s.AlbumOwner {
		if owner.ID == a.ID {
			return startsWithName(s.Artist, a.Name)
		}
	}
	return false
}

// startsWithName reports whether credit begins with name as a whole word, ignoring case.
func startsWithName(credit, name string) bool {
	if name == "" || len(credit) < len(name) || !strings.EqualFold(credit[:len(name)], name) {
		return false
	}
	next, _ := utf8.DecodeRuneInString(credit[len(name):])
	return !unicode.IsLetter(next) && !unicode.IsNumber(next)
}

// owner returns the album's main artist.
func (a album) owner() artist {
	if len(a.Artists) > 0 {
		return a.Artists[0]
	}
	return artist{ID: a.ArtistID, Name: a.Artist}
}

// library reads Navidrome's library as one listener, so it only sees what that listener can play.
type library struct {
	user string
	call func(uri string) (string, error)
}

type subsonicAnswer struct {
	Status string `json:"status"`
	Error  struct {
		Message string `json:"message"`
	} `json:"error"`
	Artist struct {
		artist
		Albums []album `json:"album"`
	} `json:"artist"`
	Album album `json:"album"`
	Song  song  `json:"song"`
	Info  struct {
		Similar []artist `json:"similarArtist"`
	} `json:"artistInfo2"`
	TopSongs struct {
		Songs []song `json:"song"`
	} `json:"topSongs"`
	Search struct {
		Songs []song `json:"song"`
	} `json:"searchResult3"`
}

func (l library) get(endpoint string, params url.Values) (subsonicAnswer, error) {
	params.Set("u", l.user)
	raw, err := l.call(endpoint + "?" + params.Encode())
	if err != nil {
		return subsonicAnswer{}, fmt.Errorf("%s: %w", endpoint, err)
	}
	var body struct {
		Answer subsonicAnswer `json:"subsonic-response"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return subsonicAnswer{}, fmt.Errorf("%s: %w", endpoint, err)
	}
	if body.Answer.Status != "ok" {
		return subsonicAnswer{}, fmt.Errorf("%s: %w", endpoint, errors.New(body.Answer.Error.Message))
	}
	return body.Answer, nil
}

// artist returns an artist and the IDs of their own albums.
func (l library) artist(id string) (artist, []string, error) {
	answer, err := l.get("getArtist", url.Values{"id": {id}})
	if err != nil {
		return artist{}, nil, err
	}
	var albums []string
	for _, a := range answer.Artist.Albums {
		albums = append(albums, a.ID)
	}
	return answer.Artist.artist, albums, nil
}

// similar returns up to count similar artists that are in the library, closest first.
func (l library) similar(id string, count int) ([]artist, error) {
	answer, err := l.get("getArtistInfo2", url.Values{"id": {id}, "count": {strconv.Itoa(count)}})
	if err != nil {
		return nil, err
	}
	var artists []artist
	for _, a := range answer.Info.Similar {
		if a.ID != "" && a.ID != "-1" {
			artists = append(artists, a)
		}
	}
	return artists, nil
}

func (l library) album(id string) (album, error) {
	answer, err := l.get("getAlbum", url.Values{"id": {id}})
	return answer.Album, err
}

func (l library) song(id string) (song, error) {
	answer, err := l.get("getSong", url.Values{"id": {id}})
	return answer.Song, err
}

// topSongs returns the artist's top songs that are in the library, most popular first.
func (l library) topSongs(a artist) ([]song, error) {
	answer, err := l.get("getTopSongs", url.Values{
		"id": {a.ID}, "artist": {a.Name}, "count": {strconv.Itoa(topSongCount)},
	})
	return answer.TopSongs.Songs, err
}

// searchSongs finds songs credited to an artist. It reaches artists who only appear on other
// people's albums, which an artist's album list leaves out.
func (l library) searchSongs(a artist) ([]song, error) {
	answer, err := l.get("search3", url.Values{
		"query": {a.Name}, "songCount": {strconv.Itoa(searchCount)}, "albumCount": {"0"}, "artistCount": {"0"},
	})
	if err != nil {
		return nil, err
	}
	var songs []song
	for _, s := range answer.Search.Songs {
		if s.isBy(a) {
			songs = append(songs, s)
		}
	}
	return songs, nil
}
