package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// A folder an earlier part of the line made is not on disk yet, so rmdir cannot
// read it. Whether it is empty is known from what the line put there, so none of
// these asks (#437); before, each said "cannot tell whether d is empty".
func TestRmdirOfAFolderTheLineMadeDoesNotAsk(t *testing.T) {
	wd := t.TempDir()
	for _, cmd := range []string{
		"mkdir d && rmdir d",
		"mkdir d && touch d/f && rmdir d",
		"mkdir d && touch d/f && rm d/f && rmdir d",
		"mkdir -p d/e && rmdir d",
		"mkdir -p d/e && rmdir d/e && rmdir d",
		"git init d && rmdir d",
	} {
		t.Run(cmd, func(t *testing.T) {
			if a := analyze(t, wd, cmd, false); len(a.Issues) != 0 {
				t.Fatalf("issues: %+v", a.Issues)
			}
		})
	}
}

// A folder the line made by moving or copying things in holds what it brought, which
// nothing records as an entry made in it. rmdir there fails at run time, so the
// line keeps what it moved and the next command can overwrite it: such a folder is
// not known to be empty, and the line asks, as it did before #437 (the review of
// #442).
func TestRmdirOfAFolderTheLineMovedThingsIntoStillAsks(t *testing.T) {
	wd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wd, "full"), 0o755); err != nil {
		t.Fatal(err)
	}
	for p, body := range map[string]string{"full/f": "keep", "o": "other"} {
		if err := os.WriteFile(filepath.Join(wd, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, cmd := range []string{
		"mv full x; rmdir x; cp o x/f",
		"mv full x; rmdir x; cp -f o x/f",
		"mv full x; rmdir --ignore-fail-on-non-empty x; cp o x/f",
		"mv full x || true; rmdir x; cp o x/f",
		"mkdir -p x && mv full/f x/; rmdir x; cp o x/f",
		"mv full x; mv x y; rmdir y; cp o y/f",
		"mv full x; rmdir x; echo new > x/f",
		"mv full x; rmdir x; truncate -s0 x/f",
		"mv full x; rmdir x; cat o > x/f",
		"mv full x; rmdir x; cat o | tee x/f",
		"mv full x && rmdir x",
		"mv full x; rmdir x; mv o x",
		"cp -r full x; rmdir x; cp o x/f",
	} {
		t.Run(cmd, func(t *testing.T) {
			if a := analyze(t, wd, cmd, false); len(a.Issues) == 0 {
				t.Fatalf("no issue; effects: %v", rel(wd, a))
			}
		})
	}
}
