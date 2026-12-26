package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #403: a file moved and then written at its new name. The source's trash
// entry is a hardlink to the inode the write goes through, so a plan that
// keeps only the hardlink gives the source back empty.

var movedThenWrittenLines = []string{
	"mv x.cfg notes.md && echo x > notes.md",
	"mv x.cfg notes.md; echo x > notes.md",
	"mv x.cfg notes.md && echo more >> notes.md",
	"mv x.cfg notes.md && : > notes.md",
	"mv x.cfg fresh.md && echo x > fresh.md",
	"mv x.cfg notes.md && sed -i s/a/b/ notes.md",
	"mv x.cfg notes.md && echo x | tee notes.md",
	"mv x.cfg notes.md && truncate -s 0 notes.md",
	"mv x.cfg notes.md && cp small notes.md",
	"mv x.cfg tmp.md && mv tmp.md notes.md && echo x > notes.md",
	"mv x.cfg tmp.md && mv tmp.md final.md && echo x > final.md",
}

func TestMovedThenWrittenIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, line := range movedThenWrittenLines {
		t.Run(line, func(t *testing.T) {
			runMovedThenWritten(t, line, "x.cfg", func(dir string) {
				put(t, filepath.Join(dir, "x.cfg"), strings.Repeat("a line of the source\n", 3000))
				put(t, filepath.Join(dir, "notes.md"), "old notes\n")
				put(t, filepath.Join(dir, "small"), "small\n")
			})
		})
	}
}

// #430: a folder moved and then a file in it written at its new name. The
// file is 36,000 bytes, as in the issue.
var movedFolderThenWrittenLines = []string{
	"mv sub moved && echo x > moved/f",
	"mv sub moved && mv moved/f g && echo x > g",
	"mv sub moved && echo more >> moved/f",
	"mv sub moved && : > moved/f",
	"mv sub moved && sed -i s/a/b/ moved/f",
	"mv sub moved && mv moved/f moved/h && echo x > moved/h",
	"mv sub moved; echo x > moved/f",
	"mv sub moved && rm moved/f && echo x > moved/f",
	"mv sub moved && rm moved/keep && touch moved/keep",
	"mv sub moved && echo x > moved/new",
	"mv sub moved && cp other moved/new",
}

func TestMovedFolderThenWrittenIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, line := range movedFolderThenWrittenLines {
		t.Run(line, func(t *testing.T) {
			runMovedThenWritten(t, line, "sub", func(dir string) {
				put(t, filepath.Join(dir, "sub", "f"), strings.Repeat("a line of the source\n", 1800))
				put(t, filepath.Join(dir, "sub", "keep"), "kept\n")
				put(t, filepath.Join(dir, "other"), "other\n")
			})
		})
	}
}

// runMovedThenWritten runs one line through the loop with the analysis strict,
// then undoes it and compares every file's content, unless the line was asked about.
func runMovedThenWritten(t *testing.T, line, moved string, setup func(dir string)) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SYNAPSE_ANALYSIS", "strict")
	dir := filepath.Join(t.TempDir(), "work")
	setup(dir)
	t.Chdir(dir)
	before := fileContents(t, dir)
	journal := filepath.Join(t.TempDir(), "undo.log")
	server := scriptedOllamaServer(t, []string{line, "DONE"})
	defer server.Close()
	var out, errOut bytes.Buffer
	runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

	if _, err := os.Lstat(moved); !os.IsNotExist(err) {
		t.Fatalf("the line did not move %s: %v\n%s", moved, err, errOut.String())
	}
	if strings.Contains(errOut.String(), "undo will NOT") {
		return // asked about, with the warning: nothing is promised
	}
	entry, ok, err := undo.PeekLastJournal(journal)
	if err != nil || !ok {
		t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
	}
	if errs := undo.Apply(entry); len(errs) != 0 {
		t.Errorf("undo errors: %v", errs)
	}
	after := fileContents(t, dir)
	for name, want := range before {
		if got, ok := after[name]; !ok || got != want {
			t.Errorf("%s after undo: %d bytes (there: %v), want %d bytes", name, len(got), ok, len(want))
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			t.Errorf("%s is left over after undo", name)
		}
	}
}
