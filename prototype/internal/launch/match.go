package launch

import (
	"strings"
	"unicode"
)

// Match returns the entries a spoken or typed app name refers to. It is
// deliberately not a fuzzy search: a guess that opens the wrong program is
// worse than asking.
//
// First, an exact (case-insensitive) match on the desktop-file ID, the last
// part of a reverse-DNS ID (org.xfce.mousepad is "mousepad"), the Name, or the
// program Exec starts. If any entry matches that way, those are the answer,
// one entry or several. Otherwise a match by words: every word of the request
// (less filler such as "the" or "app") must be a word in the entry's Name,
// GenericName or Keywords, so "open the editor" finds the text editors. Entries
// marked NoDisplay are left out of the word match, since a person was never
// meant to find them by browsing.
func Match(entries []Entry, target string) []Entry {
	want := normalise(strings.TrimSuffix(target, ".desktop"))
	if want == "" {
		return nil
	}
	var exact []Entry
	for _, e := range entries {
		if exactMatch(e, want) {
			exact = append(exact, e)
		}
	}
	if len(exact) > 0 {
		return exact
	}

	words := requestWords(target)
	if len(words) == 0 {
		return nil
	}
	var out []Entry
	for _, e := range entries {
		if e.NoDisplay {
			continue
		}
		have := wordSet(e)
		ok := true
		for _, w := range words {
			if !have[w] {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, e)
		}
	}
	return out
}

func exactMatch(e Entry, want string) bool {
	if normalise(e.ID) == want || normalise(e.Name) == want || normalise(e.execBin) == want {
		return true
	}
	// A reverse-DNS ID (two or more dots) is known by its last part. One dot is
	// not enough: python3.13 is not the app "13".
	if strings.Count(e.ID, ".") >= 2 {
		return normalise(e.ID[strings.LastIndexByte(e.ID, '.')+1:]) == want
	}
	return false
}

func normalise(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// filler are words that carry no information about which app is meant.
var filler = map[string]bool{
	"a": true, "an": true, "the": true, "my": true, "some": true, "any": true,
	"app": true, "apps": true, "application": true, "applications": true,
	"program": true, "programs": true, "please": true,
}

func requestWords(s string) []string {
	var out []string
	for _, w := range splitWords(s) {
		if !filler[w] {
			out = append(out, w)
		}
	}
	return out
}

func splitWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func wordSet(e Entry) map[string]bool {
	set := map[string]bool{}
	add := func(s string) {
		for _, w := range splitWords(s) {
			set[w] = true
		}
	}
	add(e.Name)
	add(e.GenericName)
	for _, k := range e.Keywords {
		add(k)
	}
	return set
}
