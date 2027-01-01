package main

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
)

func from(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestDefaultsMatchManifest(t *testing.T) {
	raw, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Config struct {
			Schema struct {
				Properties map[string]struct {
					Default any `json:"default"`
				} `json:"properties"`
			} `json:"schema"`
		} `json:"config"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for key, property := range manifest.Config.Schema.Properties {
		values[key] = fmt.Sprint(property.Default)
	}
	if len(values) != 11 {
		t.Fatalf("manifest has %d settings, want 11", len(values))
	}
	if got, want := loadSettings(from(values)), loadSettings(from(nil)); !reflect.DeepEqual(got, want) {
		t.Errorf("manifest defaults %+v, code defaults %+v", got, want)
	}
}

func TestUnusableValuesFallBack(t *testing.T) {
	got := loadSettings(from(map[string]string{
		keyArtistShare: "half", keySimilarArtists: "0", keyMaxPerSimilar: "900", keySongChoice: "loud", keySecondHop: "maybe",
	}))
	want := settings{
		artistShare: 50, similarArtists: 1, maxPerSimilar: 50, songChoice: songChoiceBalanced, secondHop: true, songRadio: true,
		albumRadio: true, stayOnArtist: true, avoidRepeats: true, favourCloser: true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSettingsAreRead(t *testing.T) {
	got := loadSettings(from(map[string]string{
		keyArtistShare: "30", keySimilarArtists: "7", keyMaxPerSimilar: "2", keySongChoice: "popular", keySecondHop: "false",
		keySongRadio: "false", keyAlbumRadio: "false", keyStayOnArtist: "false", keyAvoidRepeats: "false",
		keyFavourCloser: "false", keySkipWords: " Live, radio  edit ,,-",
	}))
	want := settings{
		artistShare: 30, similarArtists: 7, maxPerSimilar: 2, songChoice: songChoicePopular,
		skipWords: []string{"live", "radio edit"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSplit(t *testing.T) {
	tests := []struct{ share, count, chosen, similar int }{
		{50, 50, 25, 25},
		{50, 25, 13, 12},
		{30, 50, 15, 35},
		{0, 50, 0, 50},
		{100, 50, 50, 0},
		{50, 1, 1, 0},
		{50, -1, 0, 0},
	}
	for _, test := range tests {
		chosen, similar := settings{artistShare: test.share}.split(test.count)
		if chosen != test.chosen || similar != test.similar {
			t.Errorf("%d%% of %d: got %d and %d, want %d and %d", test.share, test.count, chosen, similar, test.chosen, test.similar)
		}
	}
}
