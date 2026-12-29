package main

import (
	"path/filepath"
	"testing"
)

// TestInPlaceSedThatWritesElsewhereAsks: -i changes where sed's output goes, not what
// its script may do. A script with w or W writes another file and one with e runs a
// command, so such a line asks; an ordinary in-place edit runs and is undone.
func TestInPlaceSedThatWritesElsewhereAsks(t *testing.T) {
	folder := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "README"), "raw r\n")
		put(t, filepath.Join(dir, "notes.md"), "MINE\n")
	}
	runRareRows(t, folder, []rareRow{
		{"sed -i 'w notes.md' README", true},
		{"sed -i -e 'w notes.md' README", true},
		{"sed -i.bak 'w notes.md' README", true},
		{"sed --in-place 'w notes.md' README", true},
		{"sed -ni 'w notes.md' README", true},
		{"sed -i 'W notes.md' README", true},
		{"sed -i '/r/w notes.md' README", true},
		{"sed -i '$!d;w notes.md' README", true},
		{"sed -i -e p -e 'w notes.md' README", true},
		{"sed -i 's/r/x/w notes.md' README", true},
		{"sed -i '1e rm notes.md' README", true},
		{"sed -i 's/.*/rm notes.md/e' README", true},
		{"sed -i 'w notes.md' README; echo done", true},

		{"sed -i 's/r/x/' README", false},
		{"sed -i '1d' README notes.md", false},
		{"sed -i 's/w/e/' README", false},
		{"sed -i 's/a w b/c/;s/r/x/' README", false},
		{"sed -i '/where/d;s/r/x/' README", false},
		{"sed -i 'y/re/ab/' README", false},
		{"sed -i 'r notes.md' README", false},
		{"sed -i.bak 's/r/x/' README", false},
	})
}
