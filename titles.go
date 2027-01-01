package main

import (
	"slices"
	"strings"
	"unicode"
)

// releaseWords describe a release of a recording, not a different recording.
var releaseWords = []string{"remaster", "remastered", "digital", "digitally", "original", "album", "explicit", "version"}

// guestWords introduce a guest artist.
var guestWords = []string{"feat", "ft", "featuring"}

// partWords number the parts of a longer work, which are songs of their own.
var partWords = []string{"part", "parts", "pt", "pts"}

// plainWords reduces text to lower-case words separated by single spaces.
func plainWords(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	}), " ")
}

// splitTitle separates a title into its name and its version parts, which are the text in brackets
// and after a dash: "Song (Live) - Remastered" gives "Song", "Live" and "Remastered".
func splitTitle(title string) (name string, versions []string) {
	var outside, inside strings.Builder
	depth := 0
	for _, r := range title {
		switch r {
		case '(', '[':
			if depth++; depth == 1 {
				continue
			}
		case ')', ']':
			if depth == 0 {
				break
			}
			if depth--; depth == 0 {
				versions = append(versions, strings.TrimSpace(inside.String()))
				inside.Reset()
				outside.WriteByte(' ')
				continue
			}
		}
		if depth > 0 {
			inside.WriteRune(r)
		} else {
			outside.WriteRune(r)
		}
	}
	if depth > 0 {
		versions = append(versions, strings.TrimSpace(inside.String()))
	}
	parts := strings.Split(strings.ReplaceAll(outside.String(), " – ", " - "), " - ")
	for _, part := range parts[1:] {
		versions = append(versions, strings.TrimSpace(part))
	}
	return strings.TrimSpace(parts[0]), versions
}

// hasWords reports whether plain text contains a whole word or phrase.
func hasWords(plain, phrase string) bool {
	return strings.Contains(" "+plain+" ", " "+phrase+" ")
}

// isSkipped reports whether a title's version parts contain one of the words, or the whole title is one.
func isSkipped(title string, words []string) bool {
	if len(words) == 0 {
		return false
	}
	if slices.Contains(words, plainWords(title)) {
		return true
	}
	_, versions := splitTitle(title)
	return slices.ContainsFunc(versions, func(version string) bool {
		plain := plainWords(version)
		return slices.ContainsFunc(words, func(word string) bool { return hasWords(plain, word) })
	})
}

// titleKey is equal for titles that name the same recording on different releases.
func titleKey(title string) string {
	name, versions := splitTitle(title)
	parts := []string{withoutGuests(plainWords(name))}
	for _, version := range versions {
		if plain := withoutRelease(withoutGuests(plainWords(version))); plain != "" {
			parts = append(parts, plain)
		}
	}
	if key := strings.Join(parts, "|"); key != "" {
		return key
	}
	return strings.ToLower(strings.TrimSpace(title))
}

// songTitle is equal for titles that name the same song in any version, as with "Song" and "Song (Live)".
func songTitle(title string) string {
	name, versions := splitTitle(title)
	key := withoutGuests(plainWords(name))
	if key == "" {
		return titleKey(title)
	}
	for _, version := range versions {
		plain := plainWords(version)
		if slices.ContainsFunc(partWords, func(word string) bool { return hasWords(plain, word) }) {
			key += "|" + plain
		}
	}
	return key
}

// withoutGuests drops the guest credit at the end of plain text, as in "song feat someone".
func withoutGuests(plain string) string {
	words := strings.Fields(plain)
	if i := slices.IndexFunc(words, func(word string) bool { return slices.Contains(guestWords, word) }); i >= 0 {
		words = words[:i]
	}
	return strings.Join(words, " ")
}

// withoutRelease drops release words from plain text, and the year next to a remaster.
func withoutRelease(plain string) string {
	remaster := hasWords(plain, "remaster") || hasWords(plain, "remastered")
	words := slices.DeleteFunc(strings.Fields(plain), func(word string) bool {
		return slices.Contains(releaseWords, word) || remaster && strings.Trim(word, "0123456789") == ""
	})
	return strings.Join(words, " ")
}
