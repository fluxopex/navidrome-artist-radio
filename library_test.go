package main

import "testing"

func TestIsBy(t *testing.T) {
	band := artist{ID: "b", Name: "The Band"}
	owned := []artist{band}
	tests := []struct {
		name string
		song song
		want bool
	}{
		{"main artist", song{ArtistID: "b", Artist: "The Band"}, true},
		{"one of several", song{ArtistID: "x", Artists: []artist{{ID: "x"}, {ID: "b"}}}, true},
		{"joint credit on their album", song{ArtistID: "x", Artist: "the band feat. Guest", AlbumOwner: owned}, true},
		{"someone else on an album they compiled", song{ArtistID: "x", Artist: "Guest", AlbumOwner: owned}, false},
		{"a longer name", song{ArtistID: "x", Artist: "The Bandits", AlbumOwner: owned}, false},
		{"joint credit on another album", song{ArtistID: "x", Artist: "The Band & Guest"}, false},
	}
	for _, test := range tests {
		if got := test.song.isBy(band); got != test.want {
			t.Errorf("%s: %v, want %v", test.name, got, test.want)
		}
	}
}

// The answers below are cut from real ones, with made-up names.
func TestReadsNavidromeAnswers(t *testing.T) {
	answers := map[string]string{
		"getArtistInfo2?count=20&id=a1&u=ana": `{"subsonic-response":{"status":"ok","version":"1.16.1","type":"navidrome","serverVersion":"0.66.0",
			"openSubsonic":true,"artistInfo2":{"biography":"","similarArtist":[{"id":"a2","name":"Second","albumCount":2,"roles":["artist"]},{"id":"-1","name":"Absent","albumCount":0}]}}}`,
		"getAlbum?id=l1&u=ana": `{"subsonic-response":{"status":"ok","album":{"id":"l1","name":"One","artist":"First","artistId":"a1",
			"artists":[{"id":"a1","name":"First"}],"song":[{"id":"s1","isDir":false,"title":"Opening","albumId":"l1","artist":"First","artistId":"a1",
			"starred":"2026-12-30T10:00:00Z","playCount":7,"userRating":4,"artists":[{"id":"a1","name":"First"}],"albumArtists":[{"id":"a1","name":"First"}]}]}}}`,
		"getSong?id=gone&u=ana": `{"subsonic-response":{"status":"failed","error":{"code":70,"message":"Song not found"}}}`,
	}
	l := library{user: "ana", call: func(uri string) (string, error) {
		answer, ok := answers[uri]
		if !ok {
			t.Errorf("unexpected call %s", uri)
		}
		return answer, nil
	}}
	similar, err := l.similar("a1", 20)
	if err != nil || len(similar) != 1 || similar[0] != (artist{ID: "a2", Name: "Second"}) {
		t.Errorf("similar artists %v, %v", similar, err)
	}
	content, err := l.album("l1")
	if err != nil || len(content.Songs) != 1 || content.owner().ID != "a1" {
		t.Fatalf("album %+v, %v", content, err)
	}
	if s := content.Songs[0]; s.Starred == "" || s.PlayCount != 7 || s.Rating != 4 || s.mainArtist().Name != "First" {
		t.Errorf("song %+v", s)
	}
	if _, err := l.song("gone"); err == nil || err.Error() != "getSong: Song not found" {
		t.Errorf("error %v", err)
	}
}
