//go:build integration

package integration

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The made-up library. Every artist and title is invented, and every song has the same genre,
// so that a genre-based fallback has unrelated artists to pick from.
const (
	genre = "Indie Rock"

	chosenArtist      = "Velvet Harbour"
	smallArtist       = "Tin Orchard"
	compilationArtist = "Odette Marrow"
	variousArtists    = "Various Artists"

	sharedTitle = "Paper Lanterns" // on two albums by the chosen artist
)

var (
	similarArtists = []string{
		"Copper Finch", "Marlow Static", "The Quiet Meridians", "Saltbush Radio", "Juniper Vale",
		"Glass Pelicans", "Northern Ferrymen", "Amber Circuit", "Hollow Comet", "Dune Choir",
	}
	secondHopArtists = []string{"Pale Ledger", "Fennel and Rust", "Cobalt Parlour"}
	unrelatedArtists = []string{
		"Brass Lagoon", "Wire Cathedral", "Mothlight Union", "Paper Tigresses", "Seventh Causeway",
		"Lemon Bastion", "Foxglove Relay", "Granite Lullaby",
	}
	smallSimilar = []string{"Moth Parade", "Cedar Wick"}

	// liveTitles are the chosen artist's titles that the skip word "live" matches.
	liveTitles = []string{"Low Water (Live)", "Signal Fire - Live"}
	// notLiveTitle holds the word "Live" where the skip word must not match it.
	notLiveTitle = "Live and Let Drift"
)

// track is one song to write.
type track struct {
	title, artist, albumArtist, album, genre string
	number                                   int
}

func album(artist, name string, titles ...string) []track {
	tracks := make([]track, len(titles))
	for i, title := range titles {
		tracks[i] = track{title: title, artist: artist, albumArtist: artist, album: name, genre: genre, number: i + 1}
	}
	return tracks
}

// albums gives artist several albums with titles that no other artist has.
func albums(artist string, count, songs int) []track {
	var tracks []track
	for a := range count {
		titles := make([]string, songs)
		for i := range titles {
			titles[i] = fmt.Sprintf("%s Song %d", artist, a*songs+i+1)
		}
		tracks = append(tracks, album(artist, fmt.Sprintf("%s Volume %d", artist, a+1), titles...)...)
	}
	return tracks
}

func library() []track {
	// 44 songs, 43 titles, because one title is on two albums.
	tracks := album(chosenArtist, "Harbour Lights", sharedTitle, "Low Water (Live)", "Signal Fire - Live",
		notLiveTitle, "Breakwater", "Slack Tide", "Ferry Bell", "Salt Glass", "Night Pilot", "Kelp Road", "Long Jetty")
	tracks = append(tracks, album(chosenArtist, "Second Anchorage", sharedTitle, "Cormorant", "Rope and Tar",
		"Morning Swell", "Lamp Room", "Driftwood Hymn", "Shallows", "Weathervane", "Blue Buoy", "Undertow", "Gull Song")...)
	tracks = append(tracks, album(chosenArtist, "Charts and Soundings", "Fathoms", "Sextant", "Dead Reckoning",
		"Landfall", "Leeward", "Windward", "Spindrift", "Capstan", "Halyard", "Bowsprit", "Mizzen")...)
	tracks = append(tracks, album(chosenArtist, "Winter Moorings", "Frost on the Pier", "Ice Anchor", "Grey Lantern",
		"Sleet Waltz", "North Quay", "Stove Light", "Harbourmaster", "Thaw", "Early Boat", "Tin Whistle", "Homeward")...)
	for _, artist := range similarArtists {
		tracks = append(tracks, albums(artist, 2, 5)...)
	}
	for _, artist := range secondHopArtists {
		tracks = append(tracks, albums(artist, 2, 4)...)
	}
	for _, artist := range unrelatedArtists {
		tracks = append(tracks, albums(artist, 2, 8)...)
	}
	tracks = append(tracks, albums(smallArtist, 1, 6)...)
	for _, artist := range smallSimilar {
		tracks = append(tracks, albums(artist, 1, 5)...)
	}
	// A compilation that holds all of one artist's songs.
	compilation := []track{}
	for i := range 4 {
		compilation = append(compilation, track{title: fmt.Sprintf("%s Song %d", compilationArtist, i+1), artist: compilationArtist})
	}
	compilation = append(compilation,
		track{title: "Sampler Interlude", artist: unrelatedArtists[0]},
		track{title: "Sampler Reprise", artist: unrelatedArtists[1]})
	for i := range compilation {
		compilation[i].albumArtist, compilation[i].album = variousArtists, "Lantern Sampler"
		compilation[i].genre, compilation[i].number = genre, i+1
	}
	return append(tracks, compilation...)
}

// annexLibrary is a second music library, which one user is not allowed to see.
func annexLibrary() []track {
	var tracks []track
	for _, artist := range []string{chosenArtist, similarArtists[0], similarArtists[1]} {
		titles := make([]string, 8)
		for i := range titles {
			titles[i] = fmt.Sprintf("Annex %s %d", artist, i+1)
		}
		tracks = append(tracks, album(artist, "Annex "+artist, titles...)...)
	}
	return tracks
}

// agentData is what the fake agent knows. Only the chosen artist has several top songs, and most
// similar artists have one, as when a popular-songs list mostly names songs the library lacks.
func agentData() (similar, top map[string][]string) {
	similar = map[string][]string{
		chosenArtist:      similarArtists,
		smallArtist:       smallSimilar,
		compilationArtist: similarArtists[:3],
		// These two don't list the small artist back, so radio moved to them would lose its songs.
		smallSimilar[0]: {smallSimilar[1]},
		smallSimilar[1]: {smallSimilar[0]},
	}
	top = map[string][]string{
		chosenArtist: {"Breakwater", "Landfall", "Thaw", "Cormorant", "Ferry Bell"},
	}
	for i, artist := range similarArtists {
		for step := 1; step <= 4; step++ {
			similar[artist] = append(similar[artist], similarArtists[(i+step)%len(similarArtists)])
		}
		similar[artist] = append(similar[artist], secondHopArtists[i%len(secondHopArtists)])
	}
	for _, artist := range append(append([]string{smallArtist, compilationArtist}, similarArtists...), smallSimilar...) {
		top[artist] = []string{artist + " Song 1"}
	}
	return similar, top
}

// writeLibrary writes each track as a short silent MP3 under dir.
func writeLibrary(t *testing.T, dir string, tracks []track) {
	t.Helper()
	clean := strings.NewReplacer("/", "_", ":", "_").Replace
	for _, tr := range tracks {
		folder := filepath.Join(dir, clean(tr.albumArtist), clean(tr.album))
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("%02d %s.mp3", tr.number, clean(tr.title))
		if err := os.WriteFile(filepath.Join(folder, name), mp3(tr), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// mp3 builds an ID3v2.4 tag followed by about two seconds of silence.
func mp3(tr track) []byte {
	var frames bytes.Buffer
	text := func(id, value string) {
		frames.WriteString(id)
		frames.Write(synchsafe(len(value) + 1))
		frames.Write([]byte{0, 0, 3}) // no flags; 3 marks UTF-8 text
		frames.WriteString(value)
	}
	text("TIT2", tr.title)
	text("TPE1", tr.artist)
	text("TPE2", tr.albumArtist)
	text("TALB", tr.album)
	text("TRCK", fmt.Sprint(tr.number))
	text("TCON", tr.genre)
	if tr.albumArtist == variousArtists {
		text("TCMP", "1")
	}

	var file bytes.Buffer
	file.WriteString("ID3\x04\x00\x00")
	file.Write(synchsafe(frames.Len()))
	file.Write(frames.Bytes())
	// An MPEG-1 Layer III frame at 32 kbit/s, 44.1 kHz, mono, with all audio data zero.
	frame := make([]byte, 104)
	binary.BigEndian.PutUint32(frame, 0xFFFB10C4)
	for range 80 {
		file.Write(frame)
	}
	return file.Bytes()
}

// synchsafe encodes a size as ID3v2.4 does, seven bits to the byte.
func synchsafe(n int) []byte {
	return []byte{byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
}
