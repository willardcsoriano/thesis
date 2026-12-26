package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #458: undo of `find ... -empty -type d -delete` brought the folder back with the
// wrong mode (drwxr-x--- for a drwxrwx--- folder), so the tree was not restored exactly.
// Each folder gets a mode that a plain mkdir under the usual umask would not give it.
var findEmptyDirLines = []string{
	"find . -empty -type d -delete",
	"find . -type d -empty -delete",
	"find dir_x -empty -delete",
	"find . -mindepth 1 -type d -empty -delete",
	"rmdir dir_x/inner dir_x dir_y",
	"find dir_x -depth -empty -type d -exec rmdir {} \\;",
	"find . -name 'dir_*' -type d -exec rmdir {} +",
}

func findEmptyDirTree(t *testing.T) (parent string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	parent = t.TempDir()
	dir := filepath.Join(parent, "work")
	for name, mode := range map[string]os.FileMode{"dir_x": 0o770, "dir_y": 0o700, "dir_z": 0o2750} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	// dir_x holds only an empty folder, so removing that empties dir_x too, which a
	// find that visits contents first removes in the same walk.
	if err := os.MkdirAll(filepath.Join(dir, "dir_x", "inner"), 0o750); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "dir_z", "keep.txt"), "kept\n")
	t.Chdir(dir)
	return parent
}

func TestUndoOfRemovingEmptyFoldersRestoresTheirMode(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for i, line := range findEmptyDirLines {
			t.Run(fmt.Sprintf("%s/%d", mode, i), func(t *testing.T) {
				parent := findEmptyDirTree(t)
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				before := takeTree(t, parent)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
				if strings.Contains(out.String(), "not run:") {
					t.Fatalf("the line did not run (%s):\n%s", line, out.String())
				}
				if told := errOut.String(); strings.Contains(told, "undo will NOT") || strings.Contains(told, "Undo cannot take this back") {
					return // said so, which is also a safe answer
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil {
					t.Fatal(err)
				}
				if !ok {
					t.Fatalf("%s: nothing was journaled\n%s", line, errOut.String())
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				if diff := treesnap.Diff(before, takeTree(t, parent)); len(diff) != 0 {
					t.Errorf("%s: after undo the folder differs: %q", line, diff)
				}
			})
		}
	}
}
