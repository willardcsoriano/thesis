package effects

import (
	"path/filepath"
	"strings"
	"testing"
)

// #478: a change inside a folder the line moved is a change to the data the move
// carried off, so it must be captured at the folder's old name (where undo puts the
// data back), and a name the line remade in its place must not take the blame.

func capturedAt(a *Analysis, path string, m Mechanism) bool {
	for _, c := range a.Plan().Captures {
		if c.Path == path && c.Mechanism == m {
			return true
		}
	}
	return false
}

// A line that moves a folder, makes a new one at its old name and writes inside the
// moved one: the write is to src/main.go as it was, and the folder made afresh is
// removed by undo, not mistaken for the original.
func TestWriteInAMovedFolderWithTheOldNameRemade(t *testing.T) {
	for _, line := range []string{
		"mv src moved && mkdir src && echo x > src/main.go && echo y > moved/main.go",
		"mv src moved && mkdir src && echo y > moved/main.go",
	} {
		t.Run(line, func(t *testing.T) {
			wd := fixture(t)
			a := analyze(t, wd, line, true)
			if !capturedAt(a, filepath.Join(wd, "src", "main.go"), Content) {
				t.Errorf("src/main.go is not captured as content: %+v", a.Plan().Captures)
			}
		})
	}
}

// cd into a folder the line moved: what follows is read inside the moved folder, not
// in a folder of that name that is not on disk.
func TestCdIntoAMovedOrMadeFolderFollowsIt(t *testing.T) {
	wd := fixture(t)
	a := analyze(t, wd, "mv src moved && cd moved && echo x > main.go", true)
	if !capturedAt(a, filepath.Join(wd, "src", "main.go"), Content) {
		t.Errorf("a write after cd into the moved folder is not captured at the old name: %+v", a.Plan().Captures)
	}

	// a folder the line itself made: the create lands inside it
	wd = fixture(t)
	a = analyze(t, wd, "mkdir fresh && cd fresh && echo x > f", true)
	for _, e := range a.Effects {
		if e.Kind == Create && e.Path == filepath.Join(wd, "f") {
			t.Errorf("the file was placed beside the new folder, not inside it: %+v", e)
		}
	}
	found := false
	for _, e := range a.Effects {
		if e.Kind == Create && e.Path == filepath.Join(wd, "fresh", "f") {
			found = true
		}
	}
	if !found {
		t.Errorf("no create for fresh/f: %+v", a.Effects)
	}
}

// chmod inside, or on, a folder the line moved is a mode change to what the move
// carried off, recorded at the old name so undo restores it.
func TestChmodInsideAMovedFolderIsCapturedAtTheOldName(t *testing.T) {
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"mv src moved && chmod 600 moved/main.go", []string{"src/main.go"}},
		{"mv src moved && chmod u+x moved", []string{"src"}},
		{"mv src moved && chmod -R go-rwx moved", []string{"src", "src/main.go"}},
	} {
		t.Run(tc.line, func(t *testing.T) {
			wd := fixture(t)
			a := analyze(t, wd, tc.line, true)
			for _, rel := range tc.want {
				if !capturedAt(a, filepath.Join(wd, filepath.FromSlash(rel)), Metadata) {
					t.Errorf("%s has no metadata capture: %+v", rel, a.Plan().Captures)
				}
			}
			for _, c := range a.Plan().Captures {
				if rel, _ := filepath.Rel(wd, c.Path); strings.HasPrefix(rel, "moved") {
					t.Errorf("a capture at the moved name, which undo does not know: %+v", c)
				}
			}
		})
	}
}

// A recursive chmod of a moved folder must not record the entries the line removed
// from it before the chmod ran.
func TestRecursiveChmodOfAMovedFolderSkipsWhatTheLineRemoved(t *testing.T) {
	wd := fixture(t)
	a := analyze(t, wd, "mv src moved && rm moved/main.go && chmod -R go-rwx moved", true)
	if capturedAt(a, filepath.Join(wd, "src", "main.go"), Metadata) {
		t.Errorf("main.go was removed before the chmod, but its mode is captured: %+v", a.Plan().Captures)
	}
}
