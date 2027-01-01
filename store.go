package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

const (
	hour = int64(60 * 60)
	day  = 24 * hour

	topSongsTTL = 7 * day
	// noTopSongsTTL is short because Navidrome also gives an empty list when a metadata agent is
	// too busy to answer.
	noTopSongsTTL = hour
	recentTTL     = 7 * day
	sessionTTL    = 6 * hour

	maxRecent  = 500
	maxSession = 1000
)

// store keeps what the plugin remembers between calls. It's a cache: a failed read counts as
// nothing stored, and a failed write is ignored.
type store struct {
	get func(key string) ([]byte, bool, error)
	set func(key string, value []byte, ttlSeconds int64) error
}

// topSong is a top song and the album that holds it.
type topSong struct {
	ID      string `json:"s"`
	AlbumID string `json:"a"`
}

// batch is the songs sent to a listener in one answer.
type batch struct {
	Time  int64    `json:"t"`
	Songs []string `json:"s"`
}

// session is the artist radio a listener started last, and every song it has sent.
type session struct {
	ArtistID string   `json:"a"`
	Songs    []string `json:"s"`
}

func (s store) load(key string, value any) bool {
	raw, ok, err := s.get(key)
	return err == nil && ok && json.Unmarshal(raw, value) == nil
}

func (s store) save(key string, value any, ttlSeconds int64) {
	if raw, err := json.Marshal(value); err == nil {
		_ = s.set(key, raw, ttlSeconds)
	}
}

// topSongs returns an artist's stored top songs, and whether any answer is stored.
func (s store) topSongs(artistID string) ([]topSong, bool) {
	var songs []topSong
	ok := s.load("top:"+artistID, &songs)
	return songs, ok
}

func (s store) saveTopSongs(artistID string, songs []topSong) {
	ttl := topSongsTTL
	if len(songs) == 0 {
		songs, ttl = []topSong{}, noTopSongsTTL
	}
	s.save("top:"+artistID, songs, ttl)
}

// listenerKey hides the listener's name, so the plugin's storage holds no user names.
func listenerKey(prefix, user string) string {
	sum := sha256.Sum256([]byte(user))
	return prefix + hex.EncodeToString(sum[:16])
}

// recent returns the batches sent to a listener in the last week, oldest first.
func (s store) recent(user string, now int64) []batch {
	var batches []batch
	s.load(listenerKey("recent:", user), &batches)
	return slices.DeleteFunc(batches, func(b batch) bool { return now-b.Time > recentTTL })
}

// addRecent remembers songs sent to a listener, keeping only the newest ones.
func (s store) addRecent(user string, songs []string, now int64) {
	batches := append(s.recent(user, now), batch{Time: now, Songs: songs})
	total := 0
	for i := len(batches) - 1; i >= 0; i-- {
		if total += len(batches[i].Songs); total > maxRecent {
			batches[i].Songs = batches[i].Songs[min(total-maxRecent, len(batches[i].Songs)):]
			batches = batches[i:]
			break
		}
	}
	s.save(listenerKey("recent:", user), batches, recentTTL)
}

func (s store) session(user string) session {
	var current session
	s.load(listenerKey("radio:", user), &current)
	return current
}

func (s store) saveSession(user string, current session) {
	if extra := len(current.Songs) - maxSession; extra > 0 {
		current.Songs = current.Songs[extra:]
	}
	s.save(listenerKey("radio:", user), current, sessionTTL)
}

// extendSession adds songs to a listener's artist radio. It reads the radio again first, because
// other requests may have added to it, or started a new one, while these songs were being chosen.
func (s store) extendSession(user, artistID string, songs []string) {
	current := s.session(user)
	if current.ArtistID != artistID {
		return
	}
	current.Songs = append(current.Songs, songs...)
	s.saveSession(user, current)
}
