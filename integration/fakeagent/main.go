//go:build integration

// Package main is a metadata agent for the integration tests. It answers similar artists and
// top songs from its own settings, so that nothing contacts an outside service.
package main

import (
	"encoding/json"
	"fmt"

	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
	"github.com/navidrome/navidrome/plugins/pdk/go/types"
)

// errThrottled asks Navidrome to leave this agent alone for one second.
const errThrottled = metadata.MetadataAgentError("agent(retry_later:1)")

// data is the "data" setting. Both maps are keyed by artist name.
type data struct {
	Similar map[string][]string `json:"similar"`
	Top     map[string][]string `json:"top"`
}

type fakeAgent struct{}

var (
	_ metadata.SimilarArtistsProvider = (*fakeAgent)(nil)
	_ metadata.ArtistTopSongsProvider = (*fakeAgent)(nil)
)

func init() {
	metadata.Register(&fakeAgent{})
}

func main() {}

// GetSimilarArtists lists the similar artists given in the settings.
func (*fakeAgent) GetSimilarArtists(req metadata.SimilarArtistsRequest) (*metadata.SimilarArtistsResponse, error) {
	d, err := load("similar artists", req.Name)
	if err != nil {
		return nil, err
	}
	res := &metadata.SimilarArtistsResponse{}
	for _, name := range d.Similar[req.Name] {
		res.Artists = append(res.Artists, types.ArtistRef{Name: name})
	}
	return res, nil
}

// GetArtistTopSongs lists the top songs given in the settings.
func (*fakeAgent) GetArtistTopSongs(req metadata.TopSongsRequest) (*metadata.TopSongsResponse, error) {
	d, err := load("top songs", req.Name)
	if err != nil {
		return nil, err
	}
	res := &metadata.TopSongsResponse{}
	for _, title := range d.Top[req.Name] {
		res.Songs = append(res.Songs, types.SongRef{Name: title, Artist: req.Name})
	}
	return res, nil
}

// load logs the lookup, which the tests count, and reads the settings.
func load(kind, artist string) (data, error) {
	var d data
	if v, _ := pdk.GetConfig("throttle"); v == "true" {
		pdk.Log(pdk.LogInfo, fmt.Sprintf("fakeagent throttled %s of %s", kind, artist))
		return d, errThrottled
	}
	pdk.Log(pdk.LogInfo, fmt.Sprintf("fakeagent lookup %s of %s", kind, artist))
	raw, ok := pdk.GetConfig("data")
	if !ok {
		return d, nil
	}
	err := json.Unmarshal([]byte(raw), &d)
	return d, err
}
