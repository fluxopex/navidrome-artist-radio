package main

import (
	"strconv"
	"strings"
)

const (
	keyArtistShare      = "artist_share"
	keySimilarArtists   = "similar_artists"
	keyMaxPerSimilar    = "max_per_similar_artist"
	keySongChoice       = "song_choice"
	keySecondHop        = "second_hop"
	keySongRadio        = "song_radio"
	keyAlbumRadio       = "album_radio"
	keyStayOnArtist     = "stay_on_artist"
	keyAvoidRepeats     = "avoid_repeats"
	keyFavourCloser     = "favour_closer"
	keySkipWords        = "skip_words"
	songChoiceBalanced  = "balanced"
	songChoicePopular   = "popular"
	songChoiceRandom    = "random"
	defaultArtistShare  = 50
	defaultSimilar      = 20
	defaultMaxPerArtist = 4
)

// settings holds the plugin's options. Defaults and limits match manifest.json.
type settings struct {
	artistShare    int
	similarArtists int
	maxPerSimilar  int
	songChoice     string
	secondHop      bool
	songRadio      bool
	albumRadio     bool
	stayOnArtist   bool
	avoidRepeats   bool
	favourCloser   bool
	skipWords      []string
}

// loadSettings reads options through get, which returns a value and whether it is set.
// A missing or unusable value falls back to the default.
func loadSettings(get func(string) (string, bool)) settings {
	return settings{
		artistShare:    intSetting(get, keyArtistShare, defaultArtistShare, 0, 100),
		similarArtists: intSetting(get, keySimilarArtists, defaultSimilar, 1, 100),
		maxPerSimilar:  intSetting(get, keyMaxPerSimilar, defaultMaxPerArtist, 1, 50),
		songChoice:     songChoiceSetting(get),
		secondHop:      boolSetting(get, keySecondHop, true),
		songRadio:      boolSetting(get, keySongRadio, true),
		albumRadio:     boolSetting(get, keyAlbumRadio, true),
		stayOnArtist:   boolSetting(get, keyStayOnArtist, true),
		avoidRepeats:   boolSetting(get, keyAvoidRepeats, true),
		favourCloser:   boolSetting(get, keyFavourCloser, true),
		skipWords:      wordsSetting(get, keySkipWords),
	}
}

// split divides count songs between the chosen artist and similar artists.
func (s settings) split(count int) (chosen, similar int) {
	count = max(count, 0)
	chosen = (count*s.artistShare + 50) / 100
	return chosen, count - chosen
}

func intSetting(get func(string) (string, bool), key string, fallback, low, high int) int {
	raw, ok := get(key)
	if !ok {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return min(max(value, low), high)
}

func boolSetting(get func(string) (string, bool), key string, fallback bool) bool {
	raw, ok := get(key)
	if !ok {
		return fallback
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback
	}
	return value
}

func songChoiceSetting(get func(string) (string, bool)) string {
	switch raw, _ := get(keySongChoice); raw {
	case songChoicePopular, songChoiceRandom:
		return raw
	default:
		return songChoiceBalanced
	}
}

// wordsSetting splits a comma-separated list into words ready to compare with titles.
func wordsSetting(get func(string) (string, bool), key string) []string {
	raw, _ := get(key)
	var words []string
	for part := range strings.SplitSeq(raw, ",") {
		if word := plainWords(part); word != "" {
			words = append(words, word)
		}
	}
	return words
}
