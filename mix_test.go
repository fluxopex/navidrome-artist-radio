package main

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

func seeded(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, seed))
}

func songsBy(artistID string, count int) []song {
	songs := make([]song, count)
	for i := range songs {
		songs[i] = song{ID: fmt.Sprintf("%s-%d", artistID, i), Title: fmt.Sprintf("%s song %d", artistID, i), ArtistID: artistID}
	}
	return songs
}

func plainPool(artistID string, count int, set settings, rng *rand.Rand) *pool {
	return newPool(artistID, 1, songsBy(artistID, count), nil, history{}, set, rng)
}

func countByArtist(songs []song) map[string]int {
	counts := map[string]int{}
	for _, s := range songs {
		counts[s.ArtistID]++
	}
	return counts
}

func noMore() []*pool { return nil }

// firstShare returns how often the song with this ID is picked first.
func firstShare(t *testing.T, id string, build func(rng *rand.Rand) *pool) float64 {
	t.Helper()
	const rounds = 4000
	hits := 0
	for seed := range uint64(rounds) {
		if build(seeded(seed)).fresh[0].song.ID == id {
			hits++
		}
	}
	return float64(hits) / rounds
}

func near(got, want float64) bool {
	return got > want*0.85 && got < want*1.15
}

func TestMixKeepsTheShare(t *testing.T) {
	for _, share := range []int{0, 20, 50, 100} {
		set := loadSettings(from(nil))
		set.artistShare = share
		rng := seeded(1)
		var similar []*pool
		for i := range 20 {
			similar = append(similar, plainPool(fmt.Sprint("s", i), 10, set, rng))
		}
		songs := buildMix(50, set, plainPool("chosen", 80, set, rng), similar, noMore, rng)
		counts := countByArtist(songs)
		if len(songs) != 50 || counts["chosen"] != share/2 {
			t.Errorf("share %d: %d songs, %d by the chosen artist", share, len(songs), counts["chosen"])
		}
		for id, n := range counts {
			if id != "chosen" && n > set.maxPerSimilar {
				t.Errorf("share %d: %d songs by %s", share, n, id)
			}
		}
	}
}

func TestMixFillsInOrder(t *testing.T) {
	set := loadSettings(from(nil))
	tests := []struct {
		name                           string
		chosen, similar, wider         int
		secondHop                      bool
		wantChosen, wantNear, wantWide int
	}{
		{"similar artists go over their limit first", 50, 30, 30, true, 10, 10, 0},
		{"then wider artists", 50, 6, 30, true, 10, 6, 4},
		{"then the chosen artist", 50, 6, 2, true, 12, 6, 2},
		{"no wider artists when off", 50, 6, 30, false, 14, 6, 0},
		{"similar artists cover a short chosen artist", 3, 30, 0, true, 3, 17, 0},
		{"everything there is", 3, 4, 5, true, 3, 4, 5},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			set.secondHop = test.secondHop
			rng := seeded(2)
			wider := func() []*pool { return []*pool{plainPool("wide", test.wider, set, rng)} }
			counts := countByArtist(buildMix(20, set, plainPool("chosen", test.chosen, set, rng),
				[]*pool{plainPool("near", test.similar, set, rng)}, wider, rng))
			if counts["chosen"] != test.wantChosen || counts["near"] != test.wantNear || counts["wide"] != test.wantWide {
				t.Errorf("got %v", counts)
			}
		})
	}
}

func TestWiderArtistsAreOnlyReadWhenShort(t *testing.T) {
	set := loadSettings(from(nil))
	rng := seeded(3)
	buildMix(10, set, plainPool("chosen", 20, set, rng), []*pool{plainPool("near", 20, set, rng)}, func() []*pool {
		t.Error("read wider artists for a full radio")
		return nil
	}, rng)
}

func TestSongWeights(t *testing.T) {
	set := loadSettings(from(nil))
	tests := []struct {
		name   string
		change func(s *song)
		top    []topSong
		recent bool
		weight float64
	}{
		{"plain", func(*song) {}, nil, false, 1},
		{"top 10", func(*song) {}, []topSong{{ID: "a-0"}}, false, 3},
		{"top 50", func(*song) {}, append(make([]topSong, 10), topSong{ID: "a-0"}), false, 2},
		{"favourite", func(s *song) { s.Starred = "2026-01-01T00:00:00Z" }, nil, false, 2},
		{"5 stars", func(s *song) { s.Rating = 5 }, nil, false, 2},
		{"4 stars", func(s *song) { s.Rating = 4 }, nil, false, 1.5},
		{"3 stars", func(s *song) { s.Rating = 3 }, nil, false, 1},
		{"most played", func(s *song) { s.PlayCount = 9 }, nil, false, 1.5},
		{"recent", func(*song) {}, nil, true, 0.1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			songs := songsBy("a", 5)
			test.change(&songs[0])
			past := history{recent: map[string]bool{"a-0": test.recent}}
			got := firstShare(t, "a-0", func(rng *rand.Rand) *pool { return newPool("a", 1, songs, test.top, past, set, rng) })
			if want := test.weight / (test.weight + 4); !near(got, want) {
				t.Errorf("picked first %.3f of the time, want about %.3f", got, want)
			}
		})
	}
}

func TestSongChoice(t *testing.T) {
	songs := songsBy("a", 5)
	songs[0].Starred, songs[0].Rating = "2026-01-01T00:00:00Z", 5
	top := []topSong{{ID: "a-3"}, {ID: "a-1"}}

	random := loadSettings(from(map[string]string{keySongChoice: songChoiceRandom}))
	if got := firstShare(t, "a-0", func(rng *rand.Rand) *pool { return newPool("a", 1, songs, top, history{}, random, rng) }); !near(got, 0.2) {
		t.Errorf("random picked a favourite first %.3f of the time, want about 0.2", got)
	}

	popular := loadSettings(from(map[string]string{keySongChoice: songChoicePopular}))
	p := newPool("a", 1, songs, top, history{}, popular, seeded(4))
	if p.fresh[0].song.ID != "a-3" || p.fresh[1].song.ID != "a-1" {
		t.Errorf("popular started with %s and %s", p.fresh[0].song.ID, p.fresh[1].song.ID)
	}
	heard := history{recent: map[string]bool{"a-3": true}}
	if p := newPool("a", 1, songs, top, heard, popular, seeded(4)); p.fresh[0].song.ID != "a-1" {
		t.Errorf("popular started with the recent song's place held by %s", p.fresh[0].song.ID)
	}
}

func TestPoolDropsSongsThatMustNotPlay(t *testing.T) {
	for _, choice := range []string{songChoiceBalanced, songChoicePopular, songChoiceRandom} {
		set := loadSettings(from(map[string]string{keySongChoice: choice, keySkipWords: "live"}))
		songs := songsBy("a", 5)
		songs[0].Rating = 1
		songs[1].Title = "Something (Live)"
		songs[2].Title = "The Start (2011 Remaster)"
		past := history{start: song{ID: "elsewhere", Title: "The Start", ArtistID: "a"}}
		p := newPool("a", 1, songs, nil, past, set, seeded(5))
		if len(p.fresh) != 2 || len(p.served) != 0 {
			t.Errorf("%s: %d fresh and %d served songs, want 2 and 0", choice, len(p.fresh), len(p.served))
		}
	}
}

func TestCopiesCountOnce(t *testing.T) {
	set := loadSettings(from(nil))
	songs := songsBy("a", 3)
	songs[1].Title = songs[0].Title + " (Remastered)"
	p := newPool("a", 1, songs, []topSong{{ID: "a-1"}}, history{}, set, seeded(6))
	if len(p.fresh) != 2 {
		t.Fatalf("%d songs, want 2", len(p.fresh))
	}
	for _, c := range p.fresh {
		if c.song.ID == "a-0" {
			t.Error("used another copy instead of the top song")
		}
	}

	shared := songsBy("b", 1)
	rng := seeded(7)
	first, second := newPool("x", 1, shared, nil, history{}, set, rng), newPool("y", 1, shared, nil, history{}, set, rng)
	if got := buildMix(10, set, first, []*pool{second}, noMore, rng); len(got) != 1 {
		t.Errorf("a song two artists share was used %d times", len(got))
	}
}

// withVersions returns an artist's songs, with a live version of each of the first few.
func withVersions(artistID string, count, live int) []song {
	songs := songsBy(artistID, count)
	for i := range live {
		s := songs[i]
		s.ID, s.Title = s.ID+"-live", s.Title+" (Live at the Harbour)"
		songs = append(songs, s)
	}
	return songs
}

// repeatedTitles counts the songs that are in the list in a second version.
func repeatedTitles(songs []song) int {
	titles := map[string]bool{}
	for _, s := range songs {
		titles[songTitle(s.Title)] = true
	}
	return len(songs) - len(titles)
}

func TestOneVersionOfASong(t *testing.T) {
	set := loadSettings(from(nil))
	tests := []struct {
		name                    string
		count, similar          int // songs wanted, and songs the similar artist has
		past                    history
		songs, repeated, chosen int
		absent                  string // title that must not play in any version
	}{
		{name: "enough songs", count: 20, similar: 20, songs: 20, chosen: 10},
		{name: "similar artist fills in", count: 30, similar: 20, songs: 30, chosen: 10},
		{name: "runs short", count: 30, similar: 15, songs: 30, chosen: 15, repeated: 5},
		{name: "one version already sent", count: 16, similar: 7, songs: 16, chosen: 9, absent: "a song 0",
			past: history{served: map[string]bool{"a-0": true}}},
		{name: "started from one version", count: 16, similar: 7, songs: 16, chosen: 9, absent: "a song 0",
			past: history{start: song{ID: "a-0", Title: "a song 0", ArtistID: "a"}}},
		{name: "started from a version on a compilation", count: 16, similar: 7, songs: 16, chosen: 9, absent: "a song 0",
			past: history{start: song{ID: "elsewhere", Title: "a song 0 (Demo)", ArtistID: "a"}}},
	}
	for _, test := range tests {
		for seed := range uint64(50) {
			rng := seeded(seed)
			chosen := newPool("a", 1, withVersions("a", 10, 10), nil, test.past, set, rng)
			similar := []*pool{plainPool("b", test.similar, set, rng)}
			got := buildMix(test.count, set, chosen, similar, noMore, rng)
			if len(got) != test.songs || repeatedTitles(got) != test.repeated || countByArtist(got)["a"] != test.chosen {
				t.Fatalf("%s: %d songs, %d in a second version, %d by the chosen artist, want %d, %d and %d", test.name,
					len(got), repeatedTitles(got), countByArtist(got)["a"], test.songs, test.repeated, test.chosen)
			}
			for _, s := range got {
				if songTitle(s.Title) == test.absent {
					t.Fatalf("%s: played %q", test.name, s.Title)
				}
			}
		}
	}
}

// TestJointCreditsAreVersions has two versions of one song that are credited differently, and checks that
// only one of them plays.
func TestJointCreditsAreVersions(t *testing.T) {
	set := loadSettings(from(nil))
	a, b, c := artist{ID: "a", Name: "A"}, artist{ID: "b", Name: "B"}, artist{ID: "c", Name: "C"}
	joint, various := artist{ID: "a-b", Name: "A & B"}, artist{ID: "various", Name: "Various Artists"}
	by := func(id string, owner artist, credits ...artist) song {
		return song{ID: id, Title: "Shared (" + id + ")", Artist: credits[0].Name, ArtistID: credits[0].ID, Artists: credits, AlbumOwner: []artist{owner}}
	}
	tests := []struct {
		name     string
		chosen   []song
		similarB []song
		similarC []song
		past     history
		want     int // times the song plays
	}{
		{name: "joint name on the artist's album", chosen: []song{by("one", a, a), by("two", a, joint)}, want: 1},
		{name: "guest credited first", chosen: []song{by("one", a, a), by("two", a, b, a)}, want: 1},
		{name: "two similar artists together", similarB: []song{by("one", b, b, c)}, similarC: []song{by("two", c, c, b)}, want: 1},
		{name: "joint name already sent", chosen: []song{by("one", a, a), by("two", a, joint)},
			past: history{served: map[string]bool{"two": true}}},
		{name: "started from the joint name", chosen: []song{by("one", a, a)}, past: history{start: by("two", a, joint)}},
		{name: "refill from the joint name", chosen: []song{by("one", a, a), by("two", a, joint)}, past: history{start: song{ID: "two"}}},
		{name: "different artists on compilations", similarB: []song{by("one", various, b)}, similarC: []song{by("two", various, c)}, want: 2},
	}
	for _, test := range tests {
		for seed := range uint64(50) {
			rng := seeded(seed)
			build := func(id string, extra []song) *pool {
				return newPool(id, 1, append(songsBy(id, 4), extra...), nil, test.past, set, rng)
			}
			// There's room for every song, so the song is missing only when it's held back.
			m := newMixer(100, rng)
			pools := []*pool{build("a", test.chosen), build("b", test.similarB), build("c", test.similarC)}
			m.noteHeard(pools...)
			m.fillAcross(pools, 10)
			played := 0
			for _, p := range m.picks {
				if songTitle(p.song.Title) == "shared" {
					played++
				}
			}
			if played != test.want {
				t.Fatalf("%s: the song played %d times, want %d", test.name, played, test.want)
			}
		}
	}
}

func TestVersionsHeardFromOtherArtists(t *testing.T) {
	set := loadSettings(from(nil))
	past := history{served: map[string]bool{"b-0": true}}
	for _, widened := range []bool{false, true} {
		for seed := range uint64(50) {
			rng := seeded(seed)
			chosen := plainPool("a", 10, set, rng)
			others := []*pool{newPool("b", 1, withVersions("b", 5, 5), nil, past, set, rng)}
			similar, widen := others, noMore
			if widened {
				similar, widen = nil, func() []*pool { return others }
			}
			// 10 by the chosen artist and the 4 that weren't sent yet.
			got := buildMix(14, set, chosen, similar, widen, rng)
			if len(got) != 14 || repeatedTitles(got) != 0 {
				t.Fatalf("widened %v: %d songs, %d in a second version", widened, len(got), repeatedTitles(got))
			}
			for _, s := range got {
				if songTitle(s.Title) == "b song 0" {
					t.Fatalf("widened %v: played %q after another version of it", widened, s.Title)
				}
			}
		}
	}
}

func TestVersionsComeBeforeRepeats(t *testing.T) {
	set := loadSettings(from(nil))
	past := history{served: map[string]bool{"a-0": true, "a-1": true}}
	for seed := range uint64(50) {
		rng := seeded(seed)
		// 8 songs that weren't sent yet, and a live version of all 10.
		got := buildMix(18, set, newPool("a", 1, withVersions("a", 10, 10), nil, past, set, rng), nil, noMore, rng)
		if len(got) != 18 {
			t.Fatalf("%d songs, want 18", len(got))
		}
		for _, s := range got {
			if past.served[s.ID] {
				t.Fatalf("repeated %q while versions were left", s.Title)
			}
		}
	}
}

func TestVersionsShareTheirChance(t *testing.T) {
	random := loadSettings(from(map[string]string{keySongChoice: songChoiceRandom}))
	songs := withVersions("a", 5, 1)
	build := func(rng *rand.Rand) *pool { return newPool("a", 1, songs, nil, history{}, random, rng) }
	studio, live := firstShare(t, "a-0", build), firstShare(t, "a-0-live", build)
	if !near(studio, 0.1) || !near(live, 0.1) {
		t.Errorf("the versions came first %.3f and %.3f of the time, want 0.1 each", studio, live)
	}

	balanced := loadSettings(from(nil))
	top := []topSong{{ID: "a-0"}}
	build = func(rng *rand.Rand) *pool { return newPool("a", 1, songs, top, history{}, balanced, rng) }
	studio, live = firstShare(t, "a-0", build), firstShare(t, "a-0-live", build)
	// The top song weighs 3 and its live version 1, so together they get 3 of 7, split 3 to 1.
	if !near(studio, 9.0/28) || !near(live, 3.0/28) {
		t.Errorf("the top song came first %.3f of the time and its live version %.3f, want %.3f and %.3f", studio, live, 9.0/28, 3.0/28)
	}
}

func TestServedSongsComeLast(t *testing.T) {
	set := loadSettings(from(nil))
	rng := seeded(8)
	past := history{served: map[string]bool{"a-0": true, "a-1": true}}
	build := func(count int) map[string]bool {
		used := map[string]bool{}
		for _, s := range buildMix(count, set, newPool("a", 1, songsBy("a", 6), nil, past, set, rng), nil, noMore, rng) {
			used[s.ID] = true
		}
		return used
	}
	if used := build(4); len(used) != 4 || used["a-0"] || used["a-1"] {
		t.Errorf("repeated a song while others were left: %v", used)
	}
	if used := build(6); len(used) != 6 {
		t.Errorf("%d songs, want all 6", len(used))
	}
}

func TestCloserArtistsPlayMore(t *testing.T) {
	set := loadSettings(from(nil))
	if a, b := closeness(0, 20, set), closeness(19, 20, set); a != 3 || b != 1 {
		t.Errorf("weights %v to %v, want 3 to 1", a, b)
	}
	if closeness(0, 1, set) != 1 {
		t.Error("a single artist needs no extra weight")
	}
	set.favourCloser = false
	if closeness(0, 20, set) != 1 {
		t.Error("weighed artists with the setting off")
	}

	near, far := 0, 0
	for seed := range uint64(4000) {
		rng := seeded(seed)
		pools := []*pool{plainPool("near", 2, set, rng), plainPool("far", 2, set, rng)}
		pools[0].weight = 3
		m := newMixer(1, rng)
		m.fillAcross(pools, 4)
		if m.picks[0].artistID == "near" {
			near++
		} else {
			far++
		}
	}
	if ratio := float64(near) / float64(far); ratio < 2.6 || ratio > 3.4 {
		t.Errorf("the closer artist came first %.2f times as often, want about 3", ratio)
	}
}

func TestSpreadKeepsArtistsApart(t *testing.T) {
	for seed := range uint64(200) {
		var picks []pick
		for _, s := range songsBy("chosen", 25) {
			picks = append(picks, pick{s, "chosen"})
		}
		for i := range 7 {
			id := fmt.Sprint("s", i)
			for _, s := range songsBy(id, 4)[:min(4, 25-4*i)] {
				picks = append(picks, pick{s, id})
			}
		}
		songs := spread(picks, seeded(seed))
		if len(songs) != 50 {
			t.Fatalf("%d songs, want 50", len(songs))
		}
		for i := 1; i < len(songs); i++ {
			if songs[i].ArtistID == songs[i-1].ArtistID {
				t.Fatalf("seed %d: %s plays twice in a row at %d", seed, songs[i].ArtistID, i)
			}
		}
	}
	if songs := spread(nil, seeded(1)); len(songs) != 0 {
		t.Error("made songs out of nothing")
	}
}
