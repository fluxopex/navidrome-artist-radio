// Package main is a Navidrome plugin that builds artist radio from the chosen artist and the
// similar artists that Navidrome's metadata agents list.
package main

import (
	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

type artistRadio struct{}

var (
	_ metadata.SimilarSongsByArtistProvider = (*artistRadio)(nil)
	_ metadata.SimilarSongsByTrackProvider  = (*artistRadio)(nil)
)

func init() {
	metadata.Register(&artistRadio{})
}

func main() {}

// GetSimilarSongsByArtist answers artist radio. A nil response passes the request to the next agent.
func (*artistRadio) GetSimilarSongsByArtist(metadata.SimilarSongsByArtistRequest) (*metadata.SimilarSongsResponse, error) {
	return nil, nil
}

// GetSimilarSongsByTrack answers radio started from a song. A nil response passes the request to the next agent.
func (*artistRadio) GetSimilarSongsByTrack(metadata.SimilarSongsByTrackRequest) (*metadata.SimilarSongsResponse, error) {
	return nil, nil
}
