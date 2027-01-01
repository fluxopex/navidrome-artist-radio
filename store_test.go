package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestTopSongsExpire(t *testing.T) {
	now := int64(1_800_000_000_000)
	fake := newFakeStore(func() int64 { return now })
	s := store{get: fake.get, set: fake.set}
	if _, ok := s.topSongs("a"); ok {
		t.Error("found top songs in an empty store")
	}
	s.saveTopSongs("a", []topSong{{ID: "1", AlbumID: "x"}})
	s.saveTopSongs("none", nil)
	if songs, ok := s.topSongs("none"); !ok || len(songs) != 0 {
		t.Error("forgot an empty answer at once")
	}
	now += 2 * hour * 1000
	if _, ok := s.topSongs("none"); ok {
		t.Error("kept an empty answer for more than an hour")
	}
	if songs, ok := s.topSongs("a"); !ok || songs[0].AlbumID != "x" {
		t.Errorf("got %v, %v", songs, ok)
	}
	now += 7 * day * 1000
	if _, ok := s.topSongs("a"); ok {
		t.Error("kept top songs for more than a week")
	}
}

func TestRecentSongsAreLimited(t *testing.T) {
	now := int64(1_800_000_000)
	fake := newFakeStore(func() int64 { return now * 1000 })
	s := store{get: fake.get, set: fake.set}
	send := func(prefix string, count int) {
		var songs []string
		for i := range count {
			songs = append(songs, fmt.Sprint(prefix, i))
		}
		s.addRecent("ana", songs, now)
	}
	recent := func() (list []string) {
		for _, b := range s.recent("ana", now) {
			list = append(list, b.Songs...)
		}
		return list
	}
	send("old", 200)
	now += 4 * day
	send("new", 200)
	if got := recent(); len(got) != 400 {
		t.Errorf("%d recent songs, want 400", len(got))
	}
	send("newest", 200)
	if got := recent(); len(got) != maxRecent || got[0] != "old100" {
		t.Errorf("%d recent songs from %s, want %d from old100", len(got), got[0], maxRecent)
	}
	now += 4 * day
	if got := recent(); len(got) != 400 || !strings.HasPrefix(got[0], "new") {
		t.Errorf("%d recent songs from %s, want 400 from this week", len(got), got[0])
	}
	if len(s.recent("ben", now)) != 0 {
		t.Error("listeners share recent songs")
	}
}

func TestStorageHoldsNoUserNames(t *testing.T) {
	now := int64(1_800_000_000_000)
	fake := newFakeStore(func() int64 { return now })
	s := store{get: fake.get, set: fake.set}
	s.addRecent("ana.smith", []string{"1"}, now/1000)
	s.saveSession("ana.smith", session{ArtistID: "a", Songs: []string{"1"}})
	if len(fake.values) != 2 {
		t.Fatalf("%d stored values, want 2", len(fake.values))
	}
	for key, value := range fake.values {
		if strings.Contains(key+string(value), "ana") {
			t.Errorf("%s holds a user name", key)
		}
	}
}

func TestSessionKeepsTheNewestSongs(t *testing.T) {
	now := int64(1_800_000_000_000)
	fake := newFakeStore(func() int64 { return now })
	s := store{get: fake.get, set: fake.set}
	songs := make([]string, maxSession+5)
	for i := range songs {
		songs[i] = fmt.Sprint(i)
	}
	s.saveSession("ana", session{ArtistID: "a", Songs: songs})
	if got := s.session("ana"); len(got.Songs) != maxSession || got.Songs[0] != "5" {
		t.Errorf("%d songs from %s", len(got.Songs), got.Songs[0])
	}
}

func TestExtendingASession(t *testing.T) {
	now := int64(1_800_000_000_000)
	fake := newFakeStore(func() int64 { return now })
	s := store{get: fake.get, set: fake.set}
	s.saveSession("ana", session{ArtistID: "a", Songs: []string{"1"}})
	s.extendSession("ana", "a", []string{"2"})
	s.extendSession("ana", "a", []string{"3"})
	if got := s.session("ana"); len(got.Songs) != 3 {
		t.Errorf("songs %v, want all three", got.Songs)
	}
	s.saveSession("ana", session{ArtistID: "b", Songs: []string{"4"}})
	s.extendSession("ana", "a", []string{"5"})
	if got := s.session("ana"); got.ArtistID != "b" || len(got.Songs) != 1 {
		t.Errorf("a late refill changed the new radio: %+v", got)
	}
}
