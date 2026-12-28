package main

import (
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/undo"
)

// A move is kept only where undo can reverse it without a loss (#589).
func TestKeptLayoutMoves(t *testing.T) {
	root := t.TempDir()
	wd := filepath.Join(root, "work")
	for _, d := range []string{"work/sub", "work/folder", "outside"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../outside", filepath.Join(wd, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "sub", "f"), []byte("f"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := func(n uint64) undo.Seen { return undo.Seen{ID: undo.FileID{Dev: 1, Ino: n}} }
	before := map[string]undo.Seen{"a": id(1), "b": id(2), "folder": id(3), "c": id(4), "sub/f": id(5)}
	after := map[string]undo.Seen{"a2": id(1), "b2": id(9), "folder2": id(3), "c2": id(4), "link/c": id(4), "sub/g": id(5)}
	backedUp := []string{filepath.Join(wd, "a"), filepath.Join(wd, "folder", "inner")}

	for _, c := range []struct {
		name string
		move undo.Move
		want bool
	}{
		{"a plain move", undo.Move{OldPath: "c", NewPath: "c2"}, true},
		{"a move out of a folder that is there", undo.Move{OldPath: "sub/f", NewPath: "sub/g"}, true},
		{"a file saved by content", undo.Move{OldPath: "a", NewPath: "a2"}, false},
		{"a folder holding a file saved by content", undo.Move{OldPath: "folder", NewPath: "folder2"}, false},
		{"another file at the new name", undo.Move{OldPath: "b", NewPath: "b2"}, false},
		{"into a folder that is a link", undo.Move{OldPath: "c", NewPath: "link/c"}, false},
	} {
		got := keptLayoutMoves(wd, []undo.Move{c.move}, before, after, backedUp)
		if (len(got) == 1) != c.want {
			t.Errorf("%s: kept = %v, want %v", c.name, got, c.want)
		}
	}
}
