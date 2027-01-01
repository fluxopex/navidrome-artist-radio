package main

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// world is a fake server and store shared by several radios.
type world struct {
	*fakeServer
	store  *fakeStore
	values map[string]string // settings
	seed   uint64
}

// newWorld has a chosen artist with 60 songs, 20 similar artists with 8 songs each, 5 artists similar
// to those, and unrelated artists that nothing should ever pick.
func newWorld() *world {
	server := newFakeServer()
	w := &world{fakeServer: server, store: newFakeStore(func() int64 { return server.now }), values: map[string]string{}}
	w.addArtist("chosen", 6, 10)
	for i := range 20 {
		id := fmt.Sprintf("near%d", i)
		w.addArtist(id, 2, 4)
		w.similar["chosen"] = append(w.similar["chosen"], id)
	}
	for i := range 5 {
		id := fmt.Sprintf("wide%d", i)
		w.addArtist(id, 2, 4)
		w.similar["near0"] = append(w.similar["near0"], id)
		w.addArtist(fmt.Sprintf("unrelated%d", i), 2, 4)
	}
	return w
}

// as returns a radio for a listener, as if Navidrome had just made a new call.
func (w *world) as(user string) *radio {
	w.seed++
	w.calls = map[string]int{}
	return &radio{
		library: library{user: user, call: w.call},
		store:   store{get: w.store.get, set: w.store.set},
		set:     loadSettings(from(w.values)),
		rng:     seeded(w.seed),
		clock:   func() int64 { return w.now },
		log:     func(string) {},
		started: w.now,
	}
}

// kinds counts songs by the kind of artist: chosen, near, wide or unrelated.
func kinds(songs []song) map[string]int {
	counts := map[string]int{}
	for _, s := range songs {
		counts[strings.TrimRight(s.ArtistID, "0123456789")]++
	}
	return counts
}

func overlap(a, b []song) int {
	n := 0
	for _, id := range ids(a) {
		if slices.Contains(ids(b), id) {
			n++
		}
	}
	return n
}

func check(t *testing.T, got []song, want map[string]int) {
	t.Helper()
	if counts := kinds(got); !maps.Equal(counts, want) {
		t.Errorf("got %v, want %v", counts, want)
	}
	seen := map[string]bool{}
	for _, id := range ids(got) {
		if seen[id] {
			t.Errorf("%s plays twice", id)
		}
		seen[id] = true
	}
}

func TestArtistRadio(t *testing.T) {
	w := newWorld()
	first := w.as("ana").byArtist("chosen", 50)
	check(t, first, map[string]int{"chosen": 25, "near": 25})
	if w.lastUser != "ana" {
		t.Errorf("read the library as %q", w.lastUser)
	}
	second := w.as("ana").byArtist("chosen", 50)
	check(t, second, map[string]int{"chosen": 25, "near": 25})
	if same := overlap(first, second); same > 15 {
		t.Errorf("%d of 50 songs played in both radios", same)
	}
}

func TestShareDecidesWhatIsRead(t *testing.T) {
	w := newWorld()
	w.values[keyArtistShare] = "100"
	check(t, w.as("ana").byArtist("chosen", 20), map[string]int{"chosen": 20})
	if w.calls["getArtistInfo2"] != 0 {
		t.Error("looked up similar artists it had no use for")
	}
	w.values[keyArtistShare] = "0"
	check(t, w.as("ana").byArtist("chosen", 20), map[string]int{"near": 20})
}

func TestSimilarArtistsSetting(t *testing.T) {
	w := newWorld()
	w.values[keySimilarArtists] = "3"
	for _, s := range w.as("ana").byArtist("chosen", 40) {
		if !slices.Contains([]string{"chosen", "near0", "near1", "near2"}, s.ArtistID) {
			t.Errorf("used %s", s.ArtistID)
		}
	}
}

func TestShortLibraryWidens(t *testing.T) {
	w := newWorld()
	w.similar["chosen"] = []string{"near0"}
	check(t, w.as("ana").byArtist("chosen", 50), map[string]int{"chosen": 25, "near": 8, "wide": 17})
	w = newWorld()
	w.similar["chosen"] = []string{"near0"}
	w.values[keySecondHop] = "false"
	check(t, w.as("ana").byArtist("chosen", 50), map[string]int{"chosen": 42, "near": 8})
}

func TestFailedLookupsStillGiveARadio(t *testing.T) {
	for _, endpoint := range []string{"getArtistInfo2", "getTopSongs", "search3"} {
		t.Run(endpoint, func(t *testing.T) {
			w := newWorld()
			w.broken[endpoint] = true
			songs := w.as("ana").byArtist("chosen", 20)
			if len(songs) != 20 || kinds(songs)["unrelated"] != 0 {
				t.Errorf("got %v", kinds(songs))
			}
		})
	}
	w := newWorld()
	w.store.broken = true
	check(t, w.as("ana").byArtist("chosen", 20), map[string]int{"chosen": 10, "near": 10})
	w.broken["getArtist"] = true
	if songs := w.as("ana").byArtist("chosen", 20); songs != nil {
		t.Errorf("got %d songs without a library", len(songs))
	}
}

func TestArtistOnlyOnCompilations(t *testing.T) {
	w := newWorld()
	w.addArtist("guest", 0, 0)
	w.names["various"] = "Various Artists"
	w.owners["mix"] = "various"
	for i := range 3 {
		s := w.newSong(fmt.Sprintf("guest-mix-%d", i), "mix", "guest")
		s.AlbumOwner = []artist{{ID: "various", Name: "Various Artists"}}
		w.songs["mix"] = append(w.songs["mix"], s)
	}
	w.similar["guest"] = []string{"near0", "near1"}
	check(t, w.as("ana").byArtist("guest", 10), map[string]int{"guest": 3, "near": 7})

	if songs := w.as("ana").byAlbum("mix", 10); songs != nil {
		t.Error("answered for an album with no one artist")
	}
}

func TestSharedSongsBelongToTheChosenArtist(t *testing.T) {
	w := newWorld()
	for i := range w.songs["near0-0"] {
		w.songs["near0-0"][i].Artists = append(w.songs["near0-0"][i].Artists, artist{ID: "chosen", Name: "The chosen"})
	}
	w.similar["chosen"] = []string{"near0"}
	w.values[keySecondHop] = "false"
	for _, s := range w.as("ana").byArtist("chosen", 64) {
		if s.AlbumID == "near0-0" {
			t.Errorf("%s counts as a similar artist's song", s.ID)
		}
	}
}

func TestListenersOnlyGetWhatTheyCanSee(t *testing.T) {
	w := newWorld()
	w.top["near1"] = []string{"near1-0-0"}
	w.as("ana").byArtist("chosen", 50)
	w.hidden["near1"] = true
	for range 5 {
		for _, s := range w.as("ben").byArtist("chosen", 50) {
			if s.ArtistID == "near1" {
				t.Fatalf("ben got %s", s.ID)
			}
		}
	}
}

func TestSongRadio(t *testing.T) {
	w := newWorld()
	start := "chosen-0-0"
	for range 5 {
		songs := w.as("ana").bySong(start, 20)
		check(t, songs, map[string]int{"chosen": 10, "near": 10})
		if slices.Contains(ids(songs), start) {
			t.Error("played the starting song")
		}
	}
	w.values[keySongRadio] = "false"
	if songs := w.as("ana").bySong(start, 20); songs != nil {
		t.Error("answered with song radio off")
	}
	w.values[keySongRadio] = "true"
	if songs := w.as("ana").bySong("missing", 20); songs != nil {
		t.Error("answered for a missing song")
	}
}

func TestAlbumRadio(t *testing.T) {
	w := newWorld()
	check(t, w.as("ana").byAlbum("chosen-0", 20), map[string]int{"chosen": 10, "near": 10})
	if current := w.as("ana").store.session("ana"); current.ArtistID != "" {
		t.Errorf("album radio started an artist radio for %s", current.ArtistID)
	}
	w.values[keyAlbumRadio] = "false"
	if songs := w.as("ana").byAlbum("chosen-0", 20); songs != nil {
		t.Error("answered with album radio off")
	}
}

func lastSimilar(songs []song) string {
	for _, s := range slices.Backward(songs) {
		if s.ArtistID != "chosen" {
			return s.ID
		}
	}
	return ""
}

func TestRefillsStayOnTheArtist(t *testing.T) {
	w := newWorld()
	w.values[keySongRadio] = "false" // refills belong to the artist radio, so they work without it
	all := w.as("ana").byArtist("chosen", 20)
	from := lastSimilar(all)
	for range 3 {
		refill := w.as("ana").bySong(from, 20)
		check(t, refill, map[string]int{"chosen": 10, "near": 10})
		if n := overlap(all, refill); n != 0 {
			t.Errorf("a refill repeated %d songs", n)
		}
		all = append(all, refill...)
		from = lastSimilar(refill)
	}
}

func TestRefillsKeepToOneVersionOfASong(t *testing.T) {
	w := newWorld()
	w.albums["chosen"] = append(w.albums["chosen"], "chosen-live")
	w.owners["chosen-live"] = "chosen"
	for album := range 6 {
		for n := range 10 {
			studio := fmt.Sprintf("chosen-%d-%d", album, n)
			live := w.newSong(studio+"-live", "chosen-live", "chosen")
			live.Title = "Song " + studio + " (Live)"
			w.songs["chosen-live"] = append(w.songs["chosen-live"], live)
		}
	}
	all := w.as("ana").byArtist("chosen", 50)
	for range 3 {
		refill := w.as("ana").bySong(all[len(all)-1].ID, 20)
		check(t, refill, map[string]int{"chosen": 10, "near": 10})
		all = append(all, refill...)
	}
	if n := repeatedTitles(all); n != 0 {
		t.Errorf("%d songs played in a second version", n)
	}
}

func TestRefillRepeatsOnlyWhenNothingIsLeft(t *testing.T) {
	w := newWorld()
	w.similar["chosen"] = nil
	first := w.as("ana").byArtist("chosen", 50)
	refill := w.as("ana").bySong(first[49].ID, 20)
	if len(refill) != 20 || overlap(first, refill) != 10 {
		t.Errorf("%d songs with %d repeats, want 20 with 10", len(refill), overlap(first, refill))
	}
	if slices.Contains(ids(refill), first[49].ID) {
		t.Error("repeated the song that's playing")
	}
}

func TestWhenARadioEnds(t *testing.T) {
	w := newWorld()
	w.similar["near3"] = []string{"near4", "near5", "near6"}
	start := func() string {
		w.values[keySimilarArtists] = "4"
		defer delete(w.values, keySimilarArtists)
		for {
			for _, s := range w.as("ana").byArtist("chosen", 20) {
				if s.ArtistID == "near3" {
					return s.ID
				}
			}
		}
	}
	usesChosen := func(songID, user string) bool { return kinds(w.as(user).bySong(songID, 10))["chosen"] > 0 }

	if !usesChosen(start(), "ana") {
		t.Error("left the artist during the radio")
	}
	if usesChosen(start(), "ben") {
		t.Error("another listener joined the radio")
	}
	songID := start()
	w.now += (sessionTTL + 1) * 1000
	if usesChosen(songID, "ana") {
		t.Error("the radio outlived its time")
	}
	songID = start()
	w.as("ana").bySong("wide0-0-0", 10)
	if usesChosen(songID, "ana") {
		t.Error("radio from another song didn't end the artist radio")
	}
	songID = start()
	w.songs["chosen-0"] = append(w.songs["chosen-0"], w.newSong("chosen-new", "chosen-0", "chosen"))
	w.as("ana").bySong("chosen-new", 10)
	if !usesChosen(songID, "ana") {
		t.Error("another song by the chosen artist ended the radio")
	}
	songID = start()
	w.values[keyStayOnArtist] = "false"
	if usesChosen(songID, "ana") {
		t.Error("stayed on the artist with the setting off")
	}
}

func TestAvoidRepeats(t *testing.T) {
	requests := map[string]func(*radio) []song{
		"artist": func(r *radio) []song { return r.byArtist("chosen", 20) },
		"album":  func(r *radio) []song { return r.byAlbum("chosen-0", 20) },
	}
	for name, request := range requests {
		repeats := func(setting string) int {
			w := newWorld()
			w.values[keyAvoidRepeats] = setting
			total := 0
			for range 20 {
				w.store.values = map[string][]byte{}
				total += overlap(request(w.as("ana")), request(w.as("ana")))
			}
			return total
		}
		if on, off := repeats("true"), repeats("false"); on*2 > off {
			t.Errorf("%s radio: %d repeats with the setting on, %d with it off", name, on, off)
		}
	}
}

func TestOutsideLookupsAreLimited(t *testing.T) {
	w := newWorld()
	w.similar["chosen"] = w.similar["chosen"][:5]
	for i := range 5 {
		w.similar[fmt.Sprintf("near%d", i)] = []string{fmt.Sprintf("wide%d", i)}
	}
	w.as("ana").byArtist("chosen", 200)
	if w.calls["getTopSongs"] != 5 || w.calls["getArtistInfo2"] != 1+3 {
		t.Errorf("artist radio made %d top song and %d similar artist lookups, want 5 and 4", w.calls["getTopSongs"], w.calls["getArtistInfo2"])
	}
	w.store.values = map[string][]byte{}
	w.as("ana").bySong("chosen-0-0", 200)
	if w.calls["getTopSongs"] != 2 || w.calls["getArtistInfo2"] != 1+1 {
		t.Errorf("song radio made %d top song and %d similar artist lookups, want 2 and 2", w.calls["getTopSongs"], w.calls["getArtistInfo2"])
	}
	for range 3 {
		w.as("ana").byArtist("chosen", 20)
	}
	if w.calls["getTopSongs"] != 0 {
		t.Error("looked up top songs it had stored")
	}
}

func TestSlowSourcesAreCutShort(t *testing.T) {
	w := newWorld()
	w.slow["getTopSongs"] = 3_000
	started := w.now
	check(t, w.as("ana").byArtist("chosen", 50), map[string]int{"chosen": 25, "near": 25})
	if w.calls["getTopSongs"] != 2 {
		t.Errorf("%d slow lookups, want 2", w.calls["getTopSongs"])
	}
	if spent := w.now - started; spent > 7_000 {
		t.Errorf("took %d ms", spent)
	}

	w = newWorld()
	w.addArtist("chosen", 40, 1)
	w.slow["getAlbum"] = 900
	started = w.now
	if songs := w.as("ana").byArtist("chosen", 20); len(songs) == 0 {
		t.Error("no radio from a slow library")
	}
	if spent := w.now - started; spent > 13_000 {
		t.Errorf("took %d ms", spent)
	}
}

func TestRandomChoiceNeedsNoTopSongs(t *testing.T) {
	w := newWorld()
	w.values[keySongChoice] = songChoiceRandom
	w.as("ana").byArtist("chosen", 20)
	if w.calls["getTopSongs"] != 0 {
		t.Error("looked up top songs for random radio")
	}
}

func TestChooseAlbums(t *testing.T) {
	w := newWorld()
	albums := []string{"a", "b", "c", "d", "e", "f"}
	top := []topSong{{ID: "1", AlbumID: "a"}, {ID: "2", AlbumID: "b"}}
	seen := map[string]bool{}
	for range 200 {
		got := w.as("ana").chooseAlbums(albums, top, 3)
		if len(got) != 3 || !slices.Contains(got, "a") && !slices.Contains(got, "b") {
			t.Fatalf("chose %v", got)
		}
		for _, id := range got {
			seen[id] = true
		}
	}
	if len(seen) != len(albums) {
		t.Errorf("only ever chose %v", seen)
	}
	if !reflect.DeepEqual(albums, []string{"a", "b", "c", "d", "e", "f"}) {
		t.Error("changed the list it was given")
	}
}

func TestRefillsAtTheSameTimeAreAllRemembered(t *testing.T) {
	w := newWorld()
	first := w.as("ana").byArtist("chosen", 10)
	slow, quick := w.as("ana"), w.as("ana")
	var inner []song
	call := slow.library.call
	slow.library.call = func(uri string) (string, error) {
		if inner == nil {
			inner = quick.bySong(first[0].ID, 10)
		}
		return call(uri)
	}
	outer := slow.bySong(first[1].ID, 10)
	remembered := w.as("ana").store.session("ana").Songs
	for _, id := range slices.Concat(ids(first), ids(inner), ids(outer)) {
		if !slices.Contains(remembered, id) {
			t.Errorf("forgot %s", id)
		}
	}
}
