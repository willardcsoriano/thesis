package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// onlyKept is kept, and nothing the line made is left behind (#619).
func onlyKept(t *testing.T, line string, before, after map[string]string, errText string) {
	t.Helper()
	kept(t, line, before, after, errText)
	for name := range after {
		if _, ok := before[name]; !ok && !strings.HasPrefix(name, ".git/") {
			t.Errorf("%q: %q is left after undo\n%s", line, name, errText)
		}
	}
}

// A move that reaches deeper than the folder listings, or out of the folder, is
// undone all the same: the file moved is followed by its identity (#619).
func TestOffMoveOutsideTheListingsIsUndone(t *testing.T) {
	for _, line := range []string{
		"mv a sub/deep",
		"mv a sub/deep/",
		"mv -f a sub/deep",
		"command mv a sub/deep",
		"mv a sub/deep/new",
		"mv a sub/deep/x",
		"mv sub/a sub/deep",
		"mv a sub",
		"mv dst sub/deep",
		"mv sub/deep/x sub/deep/y",
		"mv sub/deep/x .",
		"mv sub/deep/x y",
		"mv sub/deep/x dst",
		"mv sub/deep newdir",
		"mv sub dst",
		"mv a ..",
		"mv a ../gone",
		"mkdir d && mv sub/deep/x d",
		"mkdir -p n1/n2 && mv a n1/n2",
		"mkdir -p d/e && mv sub d/e/f",
		// A line that fails after the move has still moved the file.
		"mv a sub/deep && false",
		"mv a sub/deep; false",
		// A move that does not run moves nothing back.
		"false && mv a sub/deep",
		"mv missing sub/deep",
	} {
		asked, warned, before, after, errText := runOff(t, line)
		if asked && warned {
			continue // the person was told undo may not restore it
		}
		onlyKept(t, line, before, after, errText)
	}
}

func TestOffMoveFromOutsideTheFolderIsUndone(t *testing.T) {
	for _, dst := range []string{".", "a2", "sub/deep", "sub/deep/o2"} {
		o := filepath.Join(t.TempDir(), "o")
		put(t, o, "OUTSIDE-O\n")
		line := "mv " + o + " " + dst
		asked, warned, before, after, errText := runOff(t, line)
		if asked && warned {
			continue
		}
		onlyKept(t, line, before, after, errText)
		if got := fileContents(t, filepath.Dir(o))["o"]; got != "OUTSIDE-O\n" {
			t.Errorf("%q: the outside file after undo = %q\n%s", line, got, errText)
		}
	}
}
