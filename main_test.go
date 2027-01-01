package main

import (
	"testing"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
	"github.com/stretchr/testify/mock"
)

func TestPassesOnWithoutAListener(t *testing.T) {
	pdk.PDKMock.On("Log", pdk.LogWarn, mock.Anything).Return().Times(3)
	plugin := &artistRadio{}
	if got, err := plugin.GetSimilarSongsByArtist(metadata.SimilarSongsByArtistRequest{ID: "solo", Count: 10}); got != nil || err != nil {
		t.Errorf("artist: %v, %v", got, err)
	}
	if got, err := plugin.GetSimilarSongsByTrack(metadata.SimilarSongsByTrackRequest{ID: "solo-0-0", Count: 10}); got != nil || err != nil {
		t.Errorf("song: %v, %v", got, err)
	}
	if got, err := plugin.GetSimilarSongsByAlbum(metadata.SimilarSongsByAlbumRequest{ID: "solo-0", Count: 10}); got != nil || err != nil {
		t.Errorf("album: %v, %v", got, err)
	}
	pdk.PDKMock.AssertExpectations(t)
}

func TestAnswersNavidrome(t *testing.T) {
	w := newWorld()
	w.addArtist("solo", 1, 3)
	pdk.PDKMock.On("Log", pdk.LogDebug, mock.Anything).Return()
	host.ConfigMock.On("Get", mock.Anything).Return("", false)
	host.KVStoreMock.On("Get", mock.Anything).Return([]byte(nil), false, nil)
	host.KVStoreMock.On("SetWithTTL", mock.Anything, mock.Anything, mock.Anything).Return(nil)
	for _, uri := range []string{
		"getArtist?id=solo&u=ana", "getArtistInfo2?count=20&id=solo&u=ana", "getAlbum?id=solo-0&u=ana",
		"getSong?id=solo-0-0&u=ana", "getTopSongs?artist=The+solo&count=50&id=solo&u=ana",
	} {
		answer, err := w.call(uri)
		if err != nil {
			t.Fatal(err)
		}
		host.SubsonicAPIMock.On("Call", uri).Return(answer, nil)
	}
	plugin := &artistRadio{}
	byArtist, err := plugin.GetSimilarSongsByArtist(metadata.SimilarSongsByArtistRequest{ID: "solo", Count: 10, Username: "ana"})
	if err != nil || byArtist == nil || len(byArtist.Songs) != 3 || byArtist.Songs[0].ID == "" || byArtist.Songs[0].Name == "" {
		t.Errorf("artist: %+v, %v", byArtist, err)
	}
	bySong, err := plugin.GetSimilarSongsByTrack(metadata.SimilarSongsByTrackRequest{ID: "solo-0-0", Count: 10, Username: "ana"})
	if err != nil || bySong == nil || len(bySong.Songs) != 2 {
		t.Errorf("song: %+v, %v", bySong, err)
	}
	byAlbum, err := plugin.GetSimilarSongsByAlbum(metadata.SimilarSongsByAlbumRequest{ID: "solo-0", Count: 2, Username: "ana"})
	if err != nil || byAlbum == nil || len(byAlbum.Songs) != 2 {
		t.Errorf("album: %+v, %v", byAlbum, err)
	}
}
