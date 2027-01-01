//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	radioAgents    = "artist-radio,fakeagent"
	baselineAgents = "fakeagent"
	lookupLine     = "fakeagent lookup top songs of "
	warmLimit      = 2 * time.Second
)

func TestArtistRadio(t *testing.T) {
	for _, version := range []string{"0.65.0", "0.66.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			packed, err := archive(version)
			if err != nil {
				t.Fatal(err)
			}
			binary, err := extractBinary(packed, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Run("without plugin", func(t *testing.T) {
				t.Parallel()
				testBaseline(t, newHarness(t, binary, baselineAgents, false))
			})
			t.Run("throttled agent", func(t *testing.T) {
				t.Parallel()
				testThrottled(t, newHarness(t, binary, radioAgents, true))
			})
			t.Run("plugin", func(t *testing.T) {
				t.Parallel()
				testPlugin(t, newHarness(t, binary, radioAgents, true))
			})
		})
	}
}

// testBaseline proves that the library and fake agent reproduce the problem: without the plugin,
// Navidrome fills artist radio with unrelated artists.
func testBaseline(t *testing.T, h *harness) {
	songs := h.radio(t, adminName, h.artistID(t, chosenArtist), 30)
	wantCount(t, songs, 30)
	if unrelated := countBy(songs, unrelatedArtists...); unrelated == 0 {
		t.Errorf("no unrelated artists, so the tests could not detect them:\n%s", describe(songs))
	} else {
		t.Logf("%d of %d songs by unrelated artists", unrelated, len(songs))
	}
}

func testThrottled(t *testing.T, h *harness) {
	h.configureAgent(t, true)
	songs := h.radio(t, adminName, h.artistID(t, chosenArtist), 20)
	wantCount(t, songs, 20)
	wantOnly(t, songs, chosenArtist)
	wantNoRepeats(t, songs)
	if h.logged("fakeagent throttled ") == 0 {
		t.Error("the agent was never asked, so nothing was throttled")
	}
}

// testPlugin runs the checks in order on one server. The playlist mix comes first because it
// needs the plugin's cache to be empty, and the second library last because it adds songs.
func testPlugin(t *testing.T, h *harness) {
	related := append([]string{chosenArtist}, similarArtists...)
	chosenID := func(t *testing.T) string { return h.artistID(t, chosenArtist) }
	run := func(name string, options map[string]any, check func(*testing.T)) {
		t.Run(name, func(t *testing.T) {
			h.configure(t, options)
			check(t)
		})
	}

	run("library scanned", nil, func(t *testing.T) { testScan(t, h) })

	run("playlist mix lookups", nil, func(t *testing.T) { testPlaylist(t, h) })

	// A few favourites and plays, as a real listener would have.
	for _, s := range []song{h.find(t, chosenArtist, "Sextant"), h.find(t, similarArtists[0], similarArtists[0]+" Song 3")} {
		subsonic(t, h.server, adminName, "star", url.Values{"id": {s.ID}})
		subsonic(t, h.server, adminName, "setRating", url.Values{"id": {s.ID}, "rating": {"5"}})
		subsonic(t, h.server, adminName, "scrobble", url.Values{"id": {s.ID}, "submission": {"true"}})
	}

	run("fifty songs", nil, func(t *testing.T) {
		songs := h.radio(t, adminName, chosenID(t), 50)
		wantCount(t, songs, 50)
		wantBy(t, songs, chosenArtist, 25)
		if n := countBy(songs, similarArtists...); n != 25 {
			t.Errorf("%d songs by similar artists, want 25", n)
		}
		wantOnly(t, songs, related...)
		wantNoRepeats(t, songs)
	})

	run("radios differ", nil, func(t *testing.T) {
		first := h.radio(t, adminName, chosenID(t), 30)
		second := h.radio(t, adminName, chosenID(t), 30)
		wantCount(t, first, 30)
		wantOnly(t, first, related...)
		wantOnly(t, second, related...)
		if a, b := sortedIDs(first), sortedIDs(second); slices.Equal(a, b) {
			t.Error("two radios have the same songs")
		}
	})

	run("small artist", nil, func(t *testing.T) {
		neighbourhood := append([]string{smallArtist}, smallSimilar...)
		// Twelve songs: all six of its own. Sixteen: everything within reach.
		for _, count := range []int{12, 16} {
			songs := h.radio(t, adminName, h.artistID(t, smallArtist), count)
			wantCount(t, songs, count)
			wantBy(t, songs, smallArtist, 6)
			wantOnly(t, songs, neighbourhood...)
			wantNoRepeats(t, songs)
		}
	})

	// A radio that comes up short is topped up by Navidrome, which asks the plugin for song radio on
	// songs by the same artist. That must not end the artist radio, even when none of those songs
	// was served.
	run("short radio keeps artist", nil, func(t *testing.T) {
		// None of the small artist's songs play while the radio starts, so it serves none of them.
		rate := func(rating string) {
			for _, s := range h.songs {
				if s.Artist == smallArtist {
					subsonic(t, h.server, adminName, "setRating", url.Values{"id": {s.ID}, "rating": {rating}})
				}
			}
		}
		rate("1")
		defer rate("0")

		built := "Built radio for " + smallArtist + ":"
		before := h.logged(built)
		songs := h.radio(t, adminName, h.artistID(t, smallArtist), 30)
		if n := h.logged(built) - before; n < 2 {
			t.Fatalf("the plugin built %d radios, so Navidrome did not top up with song radio", n)
		}
		i := slices.IndexFunc(songs, func(s song) bool { return slices.Contains(smallSimilar, s.Artist) })
		if i < 0 {
			t.Fatalf("no song by a similar artist:\n%s", describe(songs))
		}

		// With its songs playable again, a refill that stayed on the artist has its share of them.
		rate("0")
		next := h.radio(t, adminName, songs[i].ID, 10)
		wantCount(t, next, 10)
		wantOnly(t, next, append([]string{smallArtist}, smallSimilar...)...)
		if n := countBy(next, smallArtist); n < 5 {
			t.Errorf("%d songs by %s in the refill, want at least 5:\n%s", n, smallArtist, describe(next))
		}
	})

	run("compilation only artist", nil, func(t *testing.T) {
		songs := h.radio(t, adminName, h.artistID(t, compilationArtist), 20)
		wantCount(t, songs, 20)
		wantBy(t, songs, compilationArtist, 4)
		wantOnly(t, songs, append([]string{compilationArtist}, similarArtists[:3]...)...)
	})

	run("song radio", nil, func(t *testing.T) {
		h.endArtistRadio(t)
		start := h.find(t, chosenArtist, "Fathoms")
		songs := h.radio(t, adminName, start.ID, 30)
		wantCount(t, songs, 30)
		wantBy(t, songs, chosenArtist, 15)
		wantOnly(t, songs, related...)
		wantNoRepeats(t, songs)
		if slices.ContainsFunc(songs, func(s song) bool { return s.ID == start.ID }) {
			t.Error("song radio includes the starting song")
		}
	})

	run("album radio", nil, func(t *testing.T) {
		songs := h.radio(t, adminName, h.find(t, chosenArtist, "Fathoms").AlbumID, 30)
		wantCount(t, songs, 30)
		wantBy(t, songs, chosenArtist, 15)
		wantOnly(t, songs, related...)
		wantNoRepeats(t, songs)
	})

	run("artist share 100", map[string]any{"artist_share": 100}, func(t *testing.T) {
		songs := h.radio(t, adminName, chosenID(t), 43) // every title once
		wantCount(t, songs, 43)
		wantOnly(t, songs, chosenArtist)
		wantNoRepeats(t, songs)
	})

	run("artist share 20", map[string]any{"artist_share": 20}, func(t *testing.T) {
		songs := h.radio(t, adminName, chosenID(t), 30)
		wantCount(t, songs, 30)
		wantBy(t, songs, chosenArtist, 6)
		wantOnly(t, songs, related...)
	})

	run("songs per similar artist", map[string]any{"max_per_similar_artist": 2}, func(t *testing.T) {
		songs := h.radio(t, adminName, chosenID(t), 30)
		wantCount(t, songs, 30)
		wantBy(t, songs, chosenArtist, 15)
		wantOnly(t, songs, related...)
		for _, artist := range similarArtists {
			if n := countBy(songs, artist); n > 2 {
				t.Errorf("%d songs by %s, want at most 2", n, artist)
			}
		}
	})

	run("similar artist count", map[string]any{"similar_artists": 2}, func(t *testing.T) {
		songs := h.radio(t, adminName, chosenID(t), 16)
		wantCount(t, songs, 16)
		wantOnly(t, songs, chosenArtist, similarArtists[0], similarArtists[1])
	})

	// With no share for the chosen artist, 103 songs is three more than the similar artists have.
	for _, widen := range []bool{true, false} {
		run(fmt.Sprintf("second hop %t", widen), map[string]any{"artist_share": 0, "second_hop": widen}, func(t *testing.T) {
			songs := h.radio(t, adminName, chosenID(t), 103)
			wantCount(t, songs, 103)
			wantOnly(t, songs, append(slices.Clone(related), secondHopArtists...)...)
			second, own := countBy(songs, secondHopArtists...), countBy(songs, chosenArtist)
			if widen && (second == 0 || own != 0) {
				t.Errorf("%d second hop and %d chosen songs, want second hop before the chosen artist", second, own)
			}
			if !widen && (second != 0 || own == 0) {
				t.Errorf("%d second hop and %d chosen songs, want only the chosen artist to fill", second, own)
			}
		})
	}

	run("popular choice", map[string]any{"artist_share": 100, "song_choice": "popular", "avoid_repeats": false}, func(t *testing.T) {
		_, top := agentData()
		songs := h.radio(t, adminName, chosenID(t), len(top[chosenArtist]))
		var titles []string
		for _, s := range songs {
			titles = append(titles, s.Title)
		}
		want := slices.Sorted(slices.Values(top[chosenArtist]))
		slices.Sort(titles)
		if !slices.Equal(titles, want) {
			t.Errorf("got %q, want the top songs %q", titles, want)
		}
	})

	run("skip words", map[string]any{"artist_share": 100, "skip_words": "live"}, func(t *testing.T) {
		songs := h.radio(t, adminName, chosenID(t), 41) // every title once, less the two live ones
		wantCount(t, songs, 41)
		wantOnly(t, songs, chosenArtist)
		titles := map[string]bool{}
		for _, s := range songs {
			titles[s.Title] = true
		}
		for _, title := range liveTitles {
			if titles[title] {
				t.Errorf("%q was not skipped", title)
			}
		}
		if !titles[notLiveTitle] {
			t.Errorf("%q was skipped", notLiveTitle)
		}
	})

	run("song radio off", map[string]any{"song_radio": false}, func(t *testing.T) {
		// Refills during artist radio do not depend on song radio.
		playing := h.radio(t, adminName, chosenID(t), 10)
		wantCount(t, playing, 10)
		refill := h.radio(t, adminName, playing[0].ID, 10)
		wantCount(t, refill, 10)
		wantHalf(t, refill, chosenArtist)
		wantOnly(t, refill, related...)

		h.endArtistRadio(t)
		passed := h.radio(t, adminName, h.find(t, chosenArtist, "Sextant").ID, 30)
		if countBy(passed, unrelatedArtists...) == 0 {
			t.Errorf("song radio was not passed on to Navidrome:\n%s", describe(passed))
		}
		for what, id := range map[string]string{"artist": chosenID(t), "album": h.find(t, chosenArtist, "Fathoms").AlbumID} {
			songs := h.radio(t, adminName, id, 50)
			if len(songs) != 50 || countBy(songs, unrelatedArtists...) != 0 {
				t.Errorf("%s radio: %d songs, %d unrelated, want 50 and none", what, len(songs), countBy(songs, unrelatedArtists...))
			}
		}
	})

	// With album radio off, Navidrome builds it from song radio, so that is turned off too to see it.
	run("album radio off", map[string]any{"song_radio": false, "album_radio": false}, func(t *testing.T) {
		h.endArtistRadio(t) // Navidrome builds the mix from songs on the album
		songs := h.radio(t, adminName, h.find(t, chosenArtist, "Fathoms").AlbumID, 30)
		if countBy(songs, unrelatedArtists...) == 0 {
			t.Errorf("album radio was not passed on to Navidrome:\n%s", describe(songs))
		}
	})

	run("stay on artist", nil, func(t *testing.T) {
		songs := h.radio(t, adminName, chosenID(t), 10)
		wantCount(t, songs, 10)
		wantBy(t, songs, chosenArtist, 5)
		seen := map[string]bool{}
		var fromSimilar song
		for refill := 0; refill <= 3; refill++ {
			if refill > 0 {
				songs = h.radio(t, adminName, songs[len(songs)-1].ID, 10)
				wantCount(t, songs, 10)
				wantHalf(t, songs, chosenArtist)
				wantOnly(t, songs, related...)
			}
			for _, s := range songs {
				if seen[s.ID] {
					t.Errorf("refill %d repeats %s - %s", refill, s.Artist, s.Title)
				}
				seen[s.ID] = true
				if s.Artist != chosenArtist {
					fromSimilar = s
				}
			}
			if t.Failed() {
				return
			}
		}
		// A served song by another artist must not move the radio to that artist.
		if fromSimilar.ID == "" {
			t.Fatal("no song by a similar artist was served")
		}
		next := h.radio(t, adminName, fromSimilar.ID, 10)
		wantCount(t, next, 10)
		wantHalf(t, next, chosenArtist)

		// Once another artist's song has ended the radio, that same song starts afresh.
		h.endArtistRadio(t)
		fresh := h.radio(t, adminName, fromSimilar.ID, 10)
		wantCount(t, fresh, 10)
		wantHalf(t, fresh, fromSimilar.Artist)
		wantBy(t, fresh, chosenArtist, 0)
	})

	run("stay on artist off", map[string]any{"stay_on_artist": false}, func(t *testing.T) {
		songs := h.radio(t, adminName, chosenID(t), 10)
		i := slices.IndexFunc(songs, func(s song) bool { return slices.Contains(similarArtists, s.Artist) })
		if i < 0 {
			t.Fatalf("no song by a similar artist:\n%s", describe(songs))
		}
		seed := songs[i]
		next := h.radio(t, adminName, seed.ID, 10)
		wantCount(t, next, 10)
		wantHalf(t, next, seed.Artist)
		wantBy(t, next, chosenArtist, 0) // it is not on that artist's similar list
	})

	run("one star songs", nil, func(t *testing.T) {
		var rated []song
		for _, title := range []string{"Slack Tide", "Lamp Room", "Spindrift", "Ice Anchor", "Shallows", "Capstan"} {
			rated = append(rated, h.find(t, chosenArtist, title))
		}
		for _, artist := range similarArtists[:4] {
			rated = append(rated, h.find(t, artist, artist+" Song 2"))
		}
		rate := func(rating string) {
			for _, s := range rated {
				subsonic(t, h.server, adminName, "setRating", url.Values{"id": {s.ID}, "rating": {rating}})
			}
		}
		rate("1")
		defer rate("0")
		for range 5 {
			songs := h.radio(t, adminName, chosenID(t), 50)
			wantCount(t, songs, 50)
			wantOnly(t, songs, related...)
			for _, s := range songs {
				if slices.ContainsFunc(rated, func(r song) bool { return r.ID == s.ID }) {
					t.Errorf("1 star song played: %s - %s", s.Artist, s.Title)
				}
			}
		}
	})

	run("warm radio time", nil, func(t *testing.T) {
		ids := map[string]string{
			"artist": chosenID(t),
			"song":   h.find(t, chosenArtist, "Fathoms").ID,
			"album":  h.find(t, chosenArtist, "Fathoms").AlbumID,
		}
		for what, id := range ids {
			h.radio(t, adminName, id, 50) // fills the cache
			for range 3 {
				if _, took := h.timedRadio(t, adminName, id, 50); took > warmLimit {
					t.Errorf("warm %s radio took %v, want under %v", what, took, warmLimit)
				}
			}
		}
	})

	run("user without a library", map[string]any{"artist_share": 100}, func(t *testing.T) { testLibraryAccess(t, h) })

	logBuildTimes(t, h.server)
}

var builtLine = regexp.MustCompile(`Built radio for .*, (\d+) ms`)

// logBuildTimes reports how long the plugin says its radios took to build.
func logBuildTimes(t *testing.T, s *server) {
	t.Helper()
	var took []int
	for _, match := range builtLine.FindAllStringSubmatch(s.log(), -1) {
		ms, _ := strconv.Atoi(match[1])
		took = append(took, ms)
	}
	if len(took) == 0 {
		t.Log("the plugin logged no build times")
		return
	}
	slices.Sort(took)
	t.Logf("plugin build times: %d radios, median %d ms, longest %d ms", len(took), took[len(took)/2], took[len(took)-1])
}

// endArtistRadio starts radio from an unrelated artist's song, so that the next song radio is not
// taken as a refill of an earlier artist radio.
func (h *harness) endArtistRadio(t *testing.T) {
	t.Helper()
	h.radio(t, adminName, h.find(t, unrelatedArtists[0], unrelatedArtists[0]+" Song 1").ID, 1)
}

// testScan checks that Navidrome read every generated file as written.
func testScan(t *testing.T, h *harness) {
	tracks := library()
	if len(h.songs) != len(tracks) {
		t.Fatalf("Navidrome has %d songs, wrote %d", len(h.songs), len(tracks))
	}
	found := map[string]song{}
	for _, s := range h.songs {
		found[s.Album+"/"+s.Title] = s
	}
	for _, want := range tracks {
		got := found[want.album+"/"+want.title]
		if got.Artist != want.artist || got.AlbumArtist != want.albumArtist || got.Track != want.number ||
			got.Genre != want.genre || got.Duration <= 0 {
			t.Errorf("wrote %+v, Navidrome read %+v", want, got)
		}
	}
}

// testPlaylist checks that a playlist mix, which Navidrome builds from several song radios at
// once, keeps within ten top-song lookups while the cache is empty.
func testPlaylist(t *testing.T, h *harness) {
	params := url.Values{"name": {"Integration mix"}}
	params.Add("songId", h.find(t, chosenArtist, "Breakwater").ID)
	for _, artist := range similarArtists[:6] {
		params.Add("songId", h.find(t, artist, artist+" Song 1").ID)
	}
	playlist := subsonic(t, h.server, adminName, "createPlaylist", params).Playlist.ID

	before := h.logged(lookupLine)
	songs := h.radio(t, adminName, playlist, 30)
	lookups := h.logged(lookupLine) - before
	t.Logf("%d top song lookups", lookups)
	wantCount(t, songs, 30)
	if n := countBy(songs, unrelatedArtists...); n != 0 {
		t.Errorf("%d songs by unrelated artists", n)
	}
	// None at all would mean the plugin did not build the mix.
	if lookups < 1 || lookups > 10 {
		t.Errorf("%d top song lookups, want 1 to 10", lookups)
	}
}

// testLibraryAccess adds a second library and a user who may not see it.
func testLibraryAccess(t *testing.T, h *harness) {
	const listener = "listener"
	var user struct {
		ID string `json:"id"`
	}
	api(t, h.server, h.token, http.MethodPost, "/api/user", map[string]any{
		"userName": listener, "name": listener, "password": password, "isAdmin": false,
	}, &user)

	annex := annexLibrary()
	folder := filepath.Join(filepath.Dir(h.music), "annex")
	writeLibrary(t, folder, annex)
	api(t, h.server, h.token, http.MethodPost, "/api/library", map[string]any{"name": "Annex", "path": folder}, nil)
	h.waitForScan(t, len(h.songs)+len(annex))

	inAnnex := func(s song) bool { return strings.HasPrefix(s.Album, "Annex ") }
	if slices.ContainsFunc(h.allSongs(t, listener), inAnnex) {
		t.Fatal("the new user can see the second library")
	}

	// The admin's radio reaches the second library, so its absence below means something.
	all := 43 + 8
	admin := h.radio(t, adminName, h.artistID(t, chosenArtist), all)
	wantCount(t, admin, all)
	if !slices.ContainsFunc(admin, inAnnex) {
		t.Error("the admin's radio has nothing from the second library")
	}
	for range 3 {
		songs := h.radio(t, listener, h.artistID(t, chosenArtist), 43)
		wantCount(t, songs, 43)
		wantOnly(t, songs, chosenArtist)
		if slices.ContainsFunc(songs, inAnnex) {
			t.Errorf("the listener was given songs from a library they cannot see:\n%s", describe(songs))
		}
	}
}

func countBy(songs []song, artists ...string) int {
	n := 0
	for _, s := range songs {
		if slices.Contains(artists, s.Artist) {
			n++
		}
	}
	return n
}

func wantCount(t *testing.T, songs []song, want int) {
	t.Helper()
	if len(songs) != want {
		t.Errorf("%d songs, want %d:\n%s", len(songs), want, describe(songs))
	}
}

func wantBy(t *testing.T, songs []song, artist string, want int) {
	t.Helper()
	if got := countBy(songs, artist); got != want {
		t.Errorf("%d songs by %s, want %d:\n%s", got, artist, want, describe(songs))
	}
}

// wantHalf allows one song either side of half, for refills.
func wantHalf(t *testing.T, songs []song, artist string) {
	t.Helper()
	if got, half := countBy(songs, artist), len(songs)/2; got < half-1 || got > half+1 {
		t.Errorf("%d of %d songs by %s, want about half:\n%s", got, len(songs), artist, describe(songs))
	}
}

func wantOnly(t *testing.T, songs []song, artists ...string) {
	t.Helper()
	if countBy(songs, artists...) != len(songs) {
		t.Errorf("songs by artists outside %q:\n%s", artists, describe(songs))
	}
}

// wantNoRepeats rejects a song served twice, and one artist's title served twice.
func wantNoRepeats(t *testing.T, songs []song) {
	t.Helper()
	ids, titles := map[string]bool{}, map[string]bool{}
	for _, s := range songs {
		key := s.Artist + " - " + s.Title
		if ids[s.ID] {
			t.Errorf("same song twice: %s", key)
		} else if titles[key] {
			t.Errorf("same title twice: %s", key)
		}
		ids[s.ID], titles[key] = true, true
	}
}

// describe summarises a radio as songs per artist.
func describe(songs []song) string {
	counts := map[string]int{}
	for _, s := range songs {
		counts[s.Artist]++
	}
	return fmt.Sprintf("    by artist: %v", counts)
}

func sortedIDs(songs []song) []string {
	ids := make([]string, len(songs))
	for i, s := range songs {
		ids[i] = s.ID
	}
	slices.Sort(ids)
	return ids
}
