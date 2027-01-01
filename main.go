// Package main is a Navidrome plugin that builds artist radio from the chosen artist and the
// similar artists that Navidrome's metadata agents list.
package main

import (
	"math/rand/v2"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
	"github.com/navidrome/navidrome/plugins/pdk/go/types"
)

type artistRadio struct{}

var (
	_ metadata.SimilarSongsByArtistProvider = (*artistRadio)(nil)
	_ metadata.SimilarSongsByTrackProvider  = (*artistRadio)(nil)
	_ metadata.SimilarSongsByAlbumProvider  = (*artistRadio)(nil)
)

func init() {
	metadata.Register(&artistRadio{})
}

func main() {}

// GetSimilarSongsByArtist answers artist radio. A nil response passes the request to the next agent.
func (*artistRadio) GetSimilarSongsByArtist(req metadata.SimilarSongsByArtistRequest) (*metadata.SimilarSongsResponse, error) {
	return answer(req.Username, func(r *radio) []song { return r.byArtist(req.ID, int(req.Count)) })
}

// GetSimilarSongsByTrack answers radio started from a song. Apps also use it to ask for more songs
// while radio plays.
func (*artistRadio) GetSimilarSongsByTrack(req metadata.SimilarSongsByTrackRequest) (*metadata.SimilarSongsResponse, error) {
	return answer(req.Username, func(r *radio) []song { return r.bySong(req.ID, int(req.Count)) })
}

// GetSimilarSongsByAlbum answers radio started from an album.
func (*artistRadio) GetSimilarSongsByAlbum(req metadata.SimilarSongsByAlbumRequest) (*metadata.SimilarSongsResponse, error) {
	return answer(req.Username, func(r *radio) []song { return r.byAlbum(req.ID, int(req.Count)) })
}

func answer(user string, build func(*radio) []song) (*metadata.SimilarSongsResponse, error) {
	if user == "" {
		pdk.Log(pdk.LogWarn, "No radio built, because the plugin has no access to this listener. Allow all users in its settings.")
		return nil, nil
	}
	songs := build(newRadio(user))
	if len(songs) == 0 {
		return nil, nil
	}
	refs := make([]types.SongRef, len(songs))
	for i, s := range songs {
		refs[i] = types.SongRef{ID: s.ID, Name: s.Title}
	}
	return &metadata.SimilarSongsResponse{Songs: refs}, nil
}

func newRadio(user string) *radio {
	return &radio{
		library: library{user: user, call: host.SubsonicAPICall},
		store:   store{get: host.KVStoreGet, set: host.KVStoreSetWithTTL},
		set:     loadSettings(host.ConfigGet),
		rng:     rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())),
		clock:   wallClock,
		log:     func(message string) { pdk.Log(pdk.LogDebug, message) },
		started: wallClock(),
	}
}

// wallClock returns the time in milliseconds. Navidrome gives plugins no working timer, so time spent
// must be worked out from the time of day, not with time.Since.
func wallClock() int64 {
	return time.Now().UnixMilli()
}
