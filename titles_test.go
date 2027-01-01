package main

import "testing"

func TestTitleKey(t *testing.T) {
	same := [][]string{
		{"Night Drive", "night drive", "Night Drive (2011 Remaster)", "Night Drive - Remastered 2009", "Night Drive (Album Version)",
			"Night Drive (feat. Someone Else)", "Night Drive ft. Someone Else", "Night Drive [Explicit]"},
		{"Night Drive (Live)", "Night Drive - Live", "Night Drive [Live] (Remastered)", "Night Drive - Live (2011 Remaster)"},
		{"???", " ??? "},
	}
	seen := map[string]string{}
	for _, titles := range same {
		key := titleKey(titles[0])
		if other, ok := seen[key]; ok {
			t.Errorf("%q and %q share the key %q", titles[0], other, key)
		}
		seen[key] = titles[0]
		for _, title := range titles[1:] {
			if got := titleKey(title); got != key {
				t.Errorf("titleKey(%q) = %q, want %q", title, got, key)
			}
		}
	}
	different := []string{"Suite (Part 1)", "Suite (Part 2)", "Suite", "Suite (Remix)", "Suite (Version 2)", "夜のドライブ", "夜"}
	keys := map[string]string{}
	for _, title := range different {
		key := titleKey(title)
		if other, ok := keys[key]; ok {
			t.Errorf("%q and %q share the key %q", title, other, key)
		}
		keys[key] = title
	}
}

func TestSongTitle(t *testing.T) {
	same := [][]string{
		{"Night Drive", "Night Drive (Live)", "Night Drive - Live at the Harbour", "Night Drive (Some Tour) [Live]",
			"Night Drive (Acoustic)", "Night Drive (Someone's Remix)", "Night Drive (feat. Someone Else) [Demo]", "Night Drive – 2011 Remaster"},
		{"(Hold On) Night Drive", "Night Drive (Radio Edit)"},
		{"Suite (Part 1)", "Suite [Part 1] (Live)"},
		{"(Live)", "[live]"},
	}
	for _, titles := range same {
		for _, title := range titles[1:] {
			if got, want := songTitle(title), songTitle(titles[0]); got != want {
				t.Errorf("songTitle(%q) = %q, want %q", title, got, want)
			}
		}
	}
	different := []string{"Night Drive", "Night Driver", "Night", "Suite", "Suite (Part 1)", "Suite (Part 2)", "Suite, Pt. 3", "Suite - Pt. 4",
		"(Live)", "???", "!!!", "夜のドライブ"}
	titles := map[string]string{}
	for _, title := range different {
		key := songTitle(title)
		if other, ok := titles[key]; ok {
			t.Errorf("%q and %q count as one song", title, other)
		}
		titles[key] = title
	}
}

func TestIsSkipped(t *testing.T) {
	words := []string{"live", "radio edit", "intro"}
	tests := map[string]bool{
		"Night Drive (Live)":                 true,
		"Night Drive [live at the Harbour]":  true,
		"Night Drive - Live":                 true,
		"Night Drive – Live 1994":            true,
		"Night Drive (Radio Edit)":           true,
		"Intro":                              true,
		"Night Drive (Live":                  true,
		"Live and Learn":                     false,
		"Alive (Olive Mix)":                  false,
		"Night Drive (Radio Mix)":            false,
		"Introduction":                       false,
		"Self-Live":                          false,
		"Night Drive (Edit) - Radio Version": false,
		"":                                   false,
	}
	for title, want := range tests {
		if got := isSkipped(title, words); got != want {
			t.Errorf("isSkipped(%q) = %v, want %v", title, got, want)
		}
	}
	if isSkipped("Night Drive (Live)", nil) {
		t.Error("skipped a song with no words set")
	}
}
