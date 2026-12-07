package launch

import (
	"strings"
	"unicode"
)

// Match returns the entries a spoken or typed app name refers to. It is
// deliberately not a fuzzy search: a guess that opens the wrong program is
// worse than asking.
//
// Matching goes by tiers, and the first tier with a hit is the answer, one
// entry or several:
//
//  1. the desktop-file ID, or the last part of a reverse-DNS ID
//     (org.xfce.mousepad is "mousepad");
//  2. the Name;
//  3. the program Exec starts, when Exec is that program and nothing but field
//     codes. A settings entry that runs "mousepad --preferences" is not the
//     program "mousepad".
//
// Otherwise a match by words: every word of the request (less filler such as
// "the" or "app") must be a word in the entry's Name, GenericName or Keywords,
// so "open the editor" finds the text editors. Entries marked NoDisplay are left
// out of the word match, since a person was never meant to find them by
// browsing. Among word matches, entries that start their program plainly win
// over ones that start it with extra arguments (the settings dialog of an app
// is not the app), and of entries starting the same program the one with the
// fewest Name words beyond the request wins. Different programs that still tie
// are all returned.
func Match(entries []Entry, target string) []Entry {
	hits, _ := matchTier(entries, target)
	return hits
}

// matchTier is Match, and says whether the answer came from an exact tier (ID,
// Name or plain Exec program) rather than from words. Only an exact match is
// strong enough to beat a file of the same name.
func matchTier(entries []Entry, target string) (hits []Entry, exact bool) {
	want := normalise(strings.TrimSuffix(target, ".desktop"))
	if want == "" {
		return nil, false
	}
	for _, tier := range []func(Entry, string) bool{idMatch, nameMatch, execMatch} {
		var hit []Entry
		for _, e := range entries {
			if tier(e, want) {
				hit = append(hit, e)
			}
		}
		if len(hit) > 0 {
			return hit, true
		}
	}

	words := requestWords(target)
	if len(words) == 0 {
		return nil, false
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
	return preferMain(out, words), false
}

// preferMain narrows word matches that are several doors to one app. Matches
// are grouped by the program they really start (through env, flatpak and snap
// wrappers); within a group an entry that starts it plainly beats one with
// extra arguments (the settings dialog of an app is not the app), and of those
// the one with the fewest Name words beyond the request wins. Groups are never
// ranked against each other: more than one program left means the request does
// not decide, and all of them are returned.
func preferMain(in []Entry, words []string) []Entry {
	if len(in) < 2 {
		return in
	}
	asked := map[string]bool{}
	for _, w := range words {
		asked[w] = true
	}
	extra := func(e Entry) int {
		n := 0
		for _, w := range splitWords(e.Name) {
			if !asked[w] {
				n++
			}
		}
		return n
	}
	key := func(e Entry) string {
		if e.execReal != "" {
			return e.execReal
		}
		return "id:" + e.ID // no program to group by: its own group
	}
	hasPlain := map[string]bool{}
	for _, e := range in {
		if e.realPlain {
			hasPlain[key(e)] = true
		}
	}
	best := map[string]int{}
	for _, e := range in {
		if hasPlain[key(e)] && !e.realPlain {
			continue
		}
		if b, ok := best[key(e)]; !ok || extra(e) < b {
			best[key(e)] = extra(e)
		}
	}
	var out []Entry
	for _, e := range in {
		if hasPlain[key(e)] && !e.realPlain {
			continue
		}
		if extra(e) == best[key(e)] {
			out = append(out, e)
		}
	}
	return out
}

func idMatch(e Entry, want string) bool {
	if normalise(e.ID) == want {
		return true
	}
	// A reverse-DNS ID (two or more dots) is known by its last part. One dot is
	// not enough: python3.13 is not the app "13".
	if strings.Count(e.ID, ".") >= 2 {
		return normalise(e.ID[strings.LastIndexByte(e.ID, '.')+1:]) == want
	}
	return false
}

func nameMatch(e Entry, want string) bool { return normalise(e.Name) == want }

func execMatch(e Entry, want string) bool { return e.execPlain && normalise(e.execBin) == want }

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
