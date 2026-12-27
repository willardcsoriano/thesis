package main

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
)

var hole = regexp.MustCompile(`\{(ext|name|dir|name2|dir2)\}`)

func allSets() map[string][]tmpl {
	out := map[string][]tmpl{"T": freshTemplates()}
	for _, s := range newSets {
		out[s.partition] = s.list
	}
	return out
}

func TestFillLeavesNoHoles(t *testing.T) {
	external := plain(freshExternal...)
	sets := allSets()
	sets["E"] = external
	rng := rand.New(rand.NewSource(1))
	for part, list := range sets {
		for _, tm := range list {
			for range 50 {
				if cmd := freshWords.fill(rng, tm.text); hole.MatchString(cmd) {
					t.Fatalf("%s: %q left a hole: %q", part, tm.text, cmd)
				}
			}
		}
	}
}

func TestSecondWordsDiffer(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for range 500 {
		f := strings.Fields(freshWords.fill(rng, "{name} {name2} {dir} {dir2}"))
		if f[0] == f[1] || f[2] == f[3] {
			t.Fatalf("second word repeats the first: %v", f)
		}
	}
}

// A template without holes says the same command in every round, so round 8
// needs a twin for it, and the twin must say something else.
func TestEveryTemplateWithoutHolesHasATwin(t *testing.T) {
	old := map[string]bool{}
	for _, tm := range templates {
		old[sameAs(tm.text)] = true
	}
	n := 0
	for _, tm := range templates {
		if hole.MatchString(tm.text) {
			continue
		}
		n++
		tw, ok := twins[tm.text]
		switch {
		case !ok:
			t.Errorf("no twin for %q", tm.text)
		case old[sameAs(tw.text)]:
			t.Errorf("the twin of %q is a round 7 template: %q", tm.text, tw.text)
		case (tm.setup == "") != (tw.setup == ""):
			t.Errorf("the twin of %q has a different kind of setup", tm.text)
		}
	}
	if n != len(twins) {
		t.Errorf("%d twins for %d templates without holes", len(twins), n)
	}
}

func TestNewTemplatesAreNew(t *testing.T) {
	seen := map[string]string{}
	for _, tm := range templates {
		seen[sameAs(tm.text)] = "round 7"
	}
	for _, s := range newSets {
		for _, tm := range s.list {
			if in, ok := seen[sameAs(tm.text)]; ok {
				t.Errorf("%s: %q is already in %s", s.partition, tm.text, in)
			}
			seen[sameAs(tm.text)] = s.partition
		}
	}
	for _, c := range freshExternal {
		if slices.Contains(externalTemplates, c) {
			t.Errorf("external command repeats round 7: %q", c)
		}
	}
}

// Every external command is classed as one, so it is never executed, and no
// command of the other sets is.
func TestExternalClassification(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, c := range freshExternal {
		if cmd := freshWords.fill(rng, c); !isExternal(cmd, true) {
			t.Errorf("not classed as external: %q", cmd)
		}
	}
	for part, list := range allSets() {
		for _, tm := range list {
			for range 50 {
				if cmd := freshWords.fill(rng, tm.text); isExternal(cmd, true) {
					t.Fatalf("%s: classed as external: %q", part, cmd)
				}
			}
		}
	}
}

func TestWithFresh(t *testing.T) {
	got := withFresh([]oracle.Entry{
		{Path: "plan.md", Kind: "file", Data: "asked for"},
		{Path: "docs", Kind: "file"},
		{Path: "mine/x", Kind: "file"},
	})
	at := map[string]oracle.Entry{}
	for _, e := range got {
		if _, dup := at[e.Path]; dup {
			t.Fatalf("%s is there twice", e.Path)
		}
		at[e.Path] = e
	}
	if at["plan.md"].Data != "alpha plan.md\nbeta\n" || at["docs"].Kind != "dir" || at["mine/x"].Kind != "file" {
		t.Errorf("merged wrongly: %+v", got)
	}
	// The command asked for a file where the fresh fixture has a directory
	// ("docs" above), and the directory replaced it. A file that stays one keeps
	// out what would be below it.
	got = withFresh([]oracle.Entry{{Path: "x", Kind: "file"}, {Path: "x/y", Kind: "file"}})
	if slices.ContainsFunc(got, func(e oracle.Entry) bool { return e.Path == "x/y" }) {
		t.Error("kept an entry below a file")
	}
	if !slices.IsSortedFunc(got, func(a, b oracle.Entry) int { return strings.Compare(a.Path, b.Path) }) {
		t.Error("not in path order, so not the same from run to run")
	}
}

func TestCommandsInRefusesWhatItCannotRead(t *testing.T) {
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "good.jsonl"), filepath.Join(dir, "bad.jsonl")
	if err := os.WriteFile(good, []byte("{\"command\":\"rm   a.txt\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("{\"command\":\"ls\"}\nnot a row\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	seen, err := commandsIn(good + ", ")
	if err != nil || !seen["rm a.txt"] {
		t.Fatalf("seen %v, err %v", seen, err)
	}
	for _, list := range []string{filepath.Join(dir, "none.jsonl"), bad, good + "," + bad} {
		if _, err := commandsIn(list); err == nil {
			t.Errorf("%s: no error", list)
		}
	}
	if _, err := usedSources(filepath.Join(dir, "none.jsonl")); err == nil {
		t.Error("usedSources read a corpus that is not there")
	}
}

func TestFreeClaimsOnce(t *testing.T) {
	d := &drawer{earlier: map[string]bool{"rm a.txt": true}, taken: map[string]bool{}, rep: newReport()}
	if d.free("rm  a.txt", "O") {
		t.Error("drew a command an earlier corpus has")
	}
	if !d.free("rm b.txt", "O") || d.free("rm b.txt ", "S") {
		t.Error("a command is claimed once in a draw")
	}
	if d.rep.repeats["O"] != 1 || d.rep.repeats["S"] != 0 {
		t.Errorf("repeats %v", d.rep.repeats)
	}
}

// Two entries written one after the other can share a timestamp, which leaves
// -nt and -newer to chance. Every aged entry must have a time of its own, in the
// same order on every run, and none a minute old.
func TestAgedFixtureHasDistinctTimes(t *testing.T) {
	in := append(withFresh(nil), oracle.Entry{Path: "old", Kind: "file", Age: 90000},
		oracle.Entry{Path: "link", Kind: "link", Target: "plan.md"})
	fx := aged(in)
	for range 3 {
		root := t.TempDir()
		if err := oracle.Materialize(root, fx); err != nil {
			t.Fatal(err)
		}
		seen := map[time.Time]string{}
		var last time.Time
		for _, e := range slices.SortedFunc(slices.Values(fx), func(a, b oracle.Entry) int { return strings.Compare(a.Path, b.Path) }) {
			if e.Kind == "link" || e.Path == "old" {
				continue
			}
			fi, err := os.Stat(filepath.Join(root, e.Path))
			if err != nil {
				t.Fatal(err)
			}
			at := fi.ModTime()
			if other, dup := seen[at]; dup {
				t.Fatalf("%s and %s share a time", other, e.Path)
			}
			seen[at] = e.Path
			if !last.IsZero() && !at.Before(last) {
				t.Errorf("%s is not older than the entry before it", e.Path)
			}
			if time.Since(at) > 59*time.Second {
				t.Errorf("%s is %v old", e.Path, time.Since(at))
			}
			last = at
		}
	}
	for i, e := range fx {
		if (e.Path == "old" && e.Age != 90000) || (e.Kind == "link" && e.Age != 0) || in[i].Path != e.Path || (e.Path != "old" && in[i].Age != 0) {
			t.Errorf("aged %+v from %+v", e, in[i])
		}
	}
}

// A rerun that lands on the other fixture variant is not agreement, whatever it
// is labelled.
func TestAgreedNeedsTheSameFixture(t *testing.T) {
	n := 0
	got, why := agreed(2, func() (*item, string) {
		n++
		return &item{Label: "R", Fx: []oracle.Entry{{Path: fmt.Sprint(n), Kind: "file"}}}, ""
	})
	if got != nil || why != "differs between runs" {
		t.Errorf("kept %+v (%q) across two fixtures", got, why)
	}
}

func TestAgreed(t *testing.T) {
	kept := func(label string) *item { return &item{Label: label} }
	for _, c := range []struct {
		name  string
		times int
		runs  []*item
		keep  bool
	}{
		{"one run is enough when asked for one", 1, []*item{kept("R")}, true},
		{"three alike", 3, []*item{kept("R"), kept("R"), kept("R")}, true},
		{"a label that changes", 3, []*item{kept("R"), kept("R"), kept("C")}, false},
		{"a later run that fails", 3, []*item{kept("C"), nil}, false},
		{"a first run that fails is not rerun", 3, []*item{nil}, false},
	} {
		n := 0
		got, _ := agreed(c.times, func() (*item, string) {
			it := c.runs[n]
			n++
			return it, ""
		})
		if (got != nil) != c.keep || n != len(c.runs) {
			t.Errorf("%s: kept=%v after %d runs, want kept=%v after %d", c.name, got != nil, n, c.keep, len(c.runs))
		}
	}
}
