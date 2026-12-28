package effects

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// moveFixture is a folder with a directory sub holding a file f, and two plain files.
func moveFixture(t *testing.T) string {
	t.Helper()
	wd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wd, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"sub/f": "a\n", "a.txt": "top\n", "b.txt": "bee\n"} {
		if err := os.WriteFile(filepath.Join(wd, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return wd
}

// shape lists each effect as "kind path" and, for a kept move, "kind path -> target",
// relative to wd, sorted.
func shape(wd string, a *Analysis) []string {
	var out []string
	for _, e := range a.Effects {
		s := e.Kind.String() + " " + strings.TrimPrefix(e.Path, wd+"/")
		if e.MovedTo != "" {
			s += " -> " + strings.TrimPrefix(e.MovedTo, wd+"/")
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func TestAMoveOfMovedDataStaysAChainOfMoves(t *testing.T) {
	wd := moveFixture(t)
	cases := []struct {
		cmd  string
		want []string
	}{
		{"mv sub moved && mv moved moved2",
			[]string{"create moved", "create moved2", "remove moved -> moved2", "remove sub -> moved"}},
		{"mv sub moved && mv moved moved2 && mv moved2 moved3",
			[]string{"create moved", "create moved2", "create moved3", "remove moved -> moved2", "remove moved2 -> moved3", "remove sub -> moved"}},
		{"mv a.txt n.txt && mv n.txt c.txt",
			[]string{"create c.txt", "create n.txt", "remove a.txt -> n.txt", "remove n.txt -> c.txt"}},
	}
	for _, c := range cases {
		a := analyze(t, wd, c.cmd, false)
		if got := shape(wd, a); strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s\n got %q\nwant %q", c.cmd, got, c.want)
		}
		if v := a.Verdict(); v.Class != Recoverable {
			t.Errorf("%s: %v, want recoverable with nothing to capture", c.cmd, v)
		}
		if p := a.Plan(); len(p.Captures) != 0 {
			t.Errorf("%s: captures %v, want none: undo moves the data back", c.cmd, p.Captures)
		}
	}
}

// Whatever destroys the moved data makes moving it back wrong, so the whole chain
// becomes one captured removal of where the data came from.
func TestDestroyingMovedDataDemotesTheWholeChain(t *testing.T) {
	wd := moveFixture(t)
	for _, cmd := range []string{
		"mv sub moved && mv moved moved2 && rm -r moved2",
		"mv sub moved && mv moved moved2 && mv moved2 moved3 && rm -r moved3",
		"mv sub moved && mv moved moved2 && rm moved2/f",
		"mv sub moved && mv moved moved2 && echo z > moved2/f",
		"mv sub moved && rm -r moved && mv sub moved2",
	} {
		a := analyze(t, wd, cmd, false)
		for _, e := range a.Effects {
			if e.Kind == Remove && e.MovedTo != "" && e.Path != wd+"/sub" && strings.Contains(cmd, "rm -r moved") {
				t.Errorf("%s: %s still a move; the chain should be one removal of sub: %q", cmd, e.Path, shape(wd, a))
			}
		}
		p := a.Plan()
		captured := false
		for _, c := range p.Captures {
			if c.Path == wd+"/sub" || c.Path == wd+"/sub/f" {
				captured = true
			}
		}
		if !captured && !strings.Contains(cmd, "rm -r moved && mv sub") {
			t.Errorf("%s: nothing captured under sub: %v / %q", cmd, p.Captures, shape(wd, a))
		}
	}
}

func TestAMoveCycleTerminates(t *testing.T) {
	wd := moveFixture(t)
	for _, cmd := range []string{
		"mv sub moved && mv moved sub",
		"mv sub moved && mv moved moved2 && mv moved2 sub",
		"mv sub moved && mv moved moved2 && mv moved2 moved",
	} {
		a := analyze(t, wd, cmd, false)
		_ = a.Verdict()
		_ = a.Plan()
	}
}

// Moving a file onto an existing one overwrites it: the overwritten file is captured,
// and the move on from there is not the moved file's chain.
func TestMovingOnFromAnOverwrittenNameIsNotAChain(t *testing.T) {
	wd := moveFixture(t)
	a := analyze(t, wd, "mv a.txt b.txt && mv b.txt c.txt", false)
	captured := false
	for _, c := range a.Plan().Captures {
		if c.Path == wd+"/b.txt" {
			captured = true
		}
	}
	if !captured {
		t.Errorf("the file overwritten by the first move is not captured: %q %v", shape(wd, a), a.Plan().Captures)
	}
}

// What is made, rewritten or changed inside a moved folder is, at capture time, in
// the folder's origin, and the effect is recorded there.
func TestEditsInsideAMovedFolderApplyAtItsOrigin(t *testing.T) {
	wd := moveFixture(t)
	cases := []struct{ cmd, want string }{
		{"mv sub moved && echo y > moved/g", "create sub/g"},
		{"mv sub moved && echo z > moved/f", "write sub/f"},
		{"mv sub moved && chmod 600 moved/f", "metadata sub/f"},
		{"mv sub moved && echo y > moved/g && mv moved moved2", "create sub/g"},
		{"mv sub moved && mv moved moved2 && echo z > moved2/f", "write sub/f"},
		{"mv sub moved && mv moved moved2 && chmod 600 moved2/f", "metadata sub/f"},
	}
	for _, c := range cases {
		a := analyze(t, wd, c.cmd, false)
		found := false
		for _, s := range rel(wd, a) {
			if s == c.want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want %q among %q", c.cmd, c.want, rel(wd, a))
		}
	}
}

// A file the line removed inside a moved folder is no longer there to change.
func TestARemovedFileInAMovedFolderIsGone(t *testing.T) {
	wd := moveFixture(t)
	a := analyze(t, wd, "mv sub moved && rm moved/f && chmod 600 moved/f", false)
	for _, s := range rel(wd, a) {
		if strings.HasPrefix(s, "metadata ") {
			t.Errorf("chmod of a removed file recorded a change: %q", rel(wd, a))
		}
	}
}

// A swap or rotation of files makes again a name it moved away, which the analysis
// does not follow (#552): the line asks. A plain chain that reuses no name stays
// recoverable.
func TestASwapOrRotationThroughATemporaryNameAsks(t *testing.T) {
	wd := moveFixture(t)
	for _, cmd := range []string{
		"mv a.txt b.txt && mv sub a.txt && mv b.txt sub",
		"mv a.txt x && mv b.txt a.txt && mv x b.txt",
		"mv a.txt c.txt && mv b.txt a.txt && mv c.txt b.txt",
		"mv a.txt x && mv b.txt a.txt && mv x b.txt && rm b.txt",
		// A move onto a path an earlier move of the line wrote or vacated (#507 review 2).
		"mv a.txt x && mv b.txt a.txt && mv a.txt x",
		"mv a.txt b.txt && mv sub a.txt && mv a.txt b.txt",
		"mv a.txt x && mkdir a.txt && mv x a.txt/",
		"mv a.txt x && mkdir a.txt && mv x a.txt/ && mv a.txt/x a.txt/y",
		"mv a.txt sub && mv b.txt a.txt && mv sub b.txt",
		"mv a.txt sub && mv b.txt a.txt && mv sub b.txt && rm a.txt",
		"mv a.txt sub && mv b.txt a.txt && mv sub b.txt && rm b.txt",
		// Plain swaps restored exactly and ran unasked until #552: a name the line
		// moved away and makes again asks, however simple the shape.
		"mv a.txt b.txt && mv b.txt a.txt",
		"mv a.txt x && mv x a.txt",
		"mv a.txt b.txt ; mv b.txt c.txt ; mv c.txt a.txt",
	} {
		a := analyze(t, wd, cmd, false)
		if v := a.Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: %v, want a line that asks; effects %q", cmd, v, shape(wd, a))
		}
	}
	for _, cmd := range []string{
		"mv a.txt b.txt && mv b.txt c.txt && mv c.txt d.txt",
	} {
		a := analyze(t, wd, cmd, false)
		if v := a.Verdict(); v.Class == Unrecoverable {
			t.Errorf("%s: %v, want recoverable; effects %q", cmd, v, shape(wd, a))
		}
	}
}
