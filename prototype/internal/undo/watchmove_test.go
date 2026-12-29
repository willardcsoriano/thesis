package undo

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeAt(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMoveWatch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		src     string
		dst     string
		run     func(t *testing.T, dir string)
		newPath string // empty: nothing is recorded
	}{
		{"into a folder through a link", "a", "link", func(t *testing.T, dir string) {
			if err := os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "real", "a")); err != nil {
				t.Fatal(err)
			}
		}, "link/a"},
		{"over a file that was there", "a", "old", func(t *testing.T, dir string) {
			if err := os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "old")); err != nil {
				t.Fatal(err)
			}
		}, "old"},
		{"removed, and another file made there", "a", "new", func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "a")); err != nil {
				t.Fatal(err)
			}
			writeAt(t, filepath.Join(dir, "new"), "something else\n")
		}, ""},
		{"removed, the destination untouched", "a", "old", func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "a")); err != nil {
				t.Fatal(err)
			}
		}, ""},
		{"not moved", "a", "real", func(*testing.T, string) {}, ""},
		{"not moved, then removed, with a second name at the destination", "a", "twin", func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "a")); err != nil {
				t.Fatal(err)
			}
		}, ""},
		// mv refuses to move a file onto another of its own names.
		{"not moved, a second name of the same file", "a", "twin", func(*testing.T, string) {}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeAt(t, filepath.Join(dir, "a"), "a\n")
			writeAt(t, filepath.Join(dir, "old"), "a much older file\n")
			if err := os.Mkdir(filepath.Join(dir, "real"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("real", filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(filepath.Join(dir, "a"), filepath.Join(dir, "twin")); err != nil {
				t.Fatal(err)
			}
			w := WatchMove(dir, "mv", filepath.Join(dir, tc.src), filepath.Join(dir, tc.dst))
			tc.run(t, dir)
			e := w.Record(nil)
			if tc.newPath == "" {
				if e != nil {
					t.Fatalf("recorded %+v, want nothing", e.Moves)
				}
				return
			}
			if e == nil || len(e.Moves) != 1 {
				t.Fatalf("recorded %+v, want one move", e)
			}
			m := e.Moves[0]
			if m.OldPath != tc.src || m.NewPath != tc.newPath || m.ID == nil {
				t.Errorf("move = %s -> %s, identity %v, want %s -> %s", m.OldPath, m.NewPath, m.ID, tc.src, tc.newPath)
			}
		})
	}
}

func TestMoveWatchReplacesWhatTheListingsMadeOfTheMove(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, filepath.Join(dir, "sub", "f"), "f\n")
	w := WatchMove(dir, "mv sub new", filepath.Join(dir, "sub"), filepath.Join(dir, "new"))
	if err := os.Rename(filepath.Join(dir, "sub"), filepath.Join(dir, "new")); err != nil {
		t.Fatal(err)
	}
	got := w.Record(&Entry{
		Dir:       dir,
		Moves:     []Move{{OldPath: "sub/f", NewPath: "new/f"}, {OldPath: "other", NewPath: "elsewhere"}},
		Created:   []string{"new", "new/f", "newer"},
		Unhandled: []string{"sub", "sub/f", "subway"},
	})
	var moves []string
	for _, m := range got.Moves {
		moves = append(moves, m.OldPath+" "+m.NewPath)
	}
	if !slices.Equal(moves, []string{"other elsewhere", "sub new"}) ||
		!slices.Equal(got.Created, []string{"newer"}) || !slices.Equal(got.Unhandled, []string{"subway"}) {
		t.Errorf("moves %v, created %v, unhandled %v", moves, got.Created, got.Unhandled)
	}
}

// Undo resets the repository after it moves files back, which would write over
// the file moved.
func TestMoveWatchRecordsNothingBesideAGitReset(t *testing.T) {
	for _, e := range []*Entry{
		{GitReset: "0123456"},
		{GitRepos: []GitRepo{{Dir: "/elsewhere", SHA: "0123456"}}},
	} {
		dir := t.TempDir()
		writeAt(t, filepath.Join(dir, "a"), "a\n")
		w := WatchMove(dir, "mv a b", filepath.Join(dir, "a"), filepath.Join(dir, "b"))
		if err := os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "b")); err != nil {
			t.Fatal(err)
		}
		if got := w.Record(e); got != e || len(got.Moves) != 0 {
			t.Errorf("recorded %+v beside a git reset", got.Moves)
		}
	}
}

// What is at the destination by the time of the undo, if it is not the moved
// file, is not the line's to remove.
func TestMoveWatchUndoLeavesALaterFileAtTheDestination(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, filepath.Join(dir, "a"), "a\n")
	w := WatchMove(dir, "mv a b", filepath.Join(dir, "a"), filepath.Join(dir, "b"))
	if err := os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "b")); err != nil {
		t.Fatal(err)
	}
	e := w.Record(nil)
	if e == nil {
		t.Fatal("recorded nothing")
	}
	writeAt(t, filepath.Join(dir, "later"), "later\n")
	if err := os.Rename(filepath.Join(dir, "later"), filepath.Join(dir, "b")); err != nil {
		t.Fatal(err)
	}
	ApplySafely(*e)
	if got, err := os.ReadFile(filepath.Join(dir, "b")); string(got) != "later\n" {
		t.Errorf("the later file after undo = %q, %v", got, err)
	}
}

func TestMoveWatchLeavesAMoveTheListingsRecorded(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, filepath.Join(dir, "f"), "f\n")
	writeAt(t, filepath.Join(dir, "d", "other"), "other\n")
	w := WatchMove(dir, "mv f d", filepath.Join(dir, "f"), filepath.Join(dir, "d"))
	if err := os.Rename(filepath.Join(dir, "f"), filepath.Join(dir, "d", "f")); err != nil {
		t.Fatal(err)
	}
	listed := &Entry{Dir: dir, Moves: []Move{{OldPath: "f", NewPath: filepath.Join("d", "f")}}}
	if got := w.Record(listed); got != listed || got.Moves[0].ID != nil {
		t.Errorf("replaced the listings' move: %+v", got.Moves)
	}
}

func TestMoveWatchOfNothing(t *testing.T) {
	dir := t.TempDir()
	if w := WatchMove(dir, "mv gone x", filepath.Join(dir, "gone"), filepath.Join(dir, "x")); w.Record(nil) != nil {
		t.Error("recorded a move of nothing")
	}
}
