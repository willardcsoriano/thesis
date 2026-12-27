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
	// The write is made by a shell the line starts (review of #431).
	"mv x.cfg notes.md && bash -c 'echo x > notes.md'",
	"mv x.cfg notes.md && sh -c 'echo x > notes.md'",
	"mv x.cfg notes.md && env sh -c 'echo x > notes.md'",
	"mv x.cfg notes.md && eval 'echo x > notes.md'",
	// A removal of the new name sits between the move and the write and may not run.
	"mv x.cfg notes.md && false && rm notes.md; echo x > notes.md",
	"mv x.cfg notes.md || rm notes.md; echo x > notes.md",
	"mv x.cfg notes.md && if false; then rm notes.md; fi; echo x > notes.md",
	"mv x.cfg notes.md && true || rm notes.md; echo x > notes.md",
	"mv x.cfg notes.md && while false; do rm notes.md; done; echo x > notes.md",
	"mv x.cfg notes.md && rm -i notes.md </dev/null; echo x > notes.md",
	"mv x.cfg tmp.md && mv tmp.md notes.md && false && rm notes.md; echo x > notes.md",
	// A removal that does run, as the control.
	"mv x.cfg notes.md && rm notes.md && echo x > notes.md",
}

func TestMovedThenWrittenIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, line := range movedThenWrittenLines {
		t.Run(line, func(t *testing.T) { runMovedThenWritten(t, line, true) })
	}
}

// The file is moved into a folder, the folder is moved, and the file is written under
// its new name (review of #431). Only that the file's bytes come back is asked here:
// undoing a move into a folder that is then moved also leaves the moved copy behind
// (the line with no write does too), a stray file and no loss, which has its own issue.
var movedThenWrittenUnderAMovedFolder = []string{
	"mv x.cfg logs/ && mv logs moved && echo x > moved/x.cfg",
	"mv x.cfg logs/ && mv logs moved && mv moved again && echo x > again/x.cfg",
	"mv x.cfg logs/ && mv logs moved && echo x > moved/new.txt",
}

func TestMovedThenWrittenUnderAMovedFolderKeepsTheBytes(t *testing.T) {
	for _, line := range movedThenWrittenUnderAMovedFolder {
		t.Run(line, func(t *testing.T) { runMovedThenWritten(t, line, false) })
	}
}

func runMovedThenWritten(t *testing.T, line string, exact bool) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SYNAPSE_ANALYSIS", "strict")
	dir := filepath.Join(t.TempDir(), "work")
	put(t, filepath.Join(dir, "x.cfg"), strings.Repeat("a line of the source\n", 3000))
	put(t, filepath.Join(dir, "notes.md"), "old notes\n")
	put(t, filepath.Join(dir, "small"), "small\n")
	put(t, filepath.Join(dir, "logs", "old.txt"), "old log\n")
	t.Chdir(dir)
	before := fileContents(t, dir)
	journal := filepath.Join(t.TempDir(), "undo.log")
	server := scriptedOllamaServer(t, []string{line, "DONE"})
	defer server.Close()
	var out, errOut bytes.Buffer
	runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

	if _, err := os.Lstat("x.cfg"); !os.IsNotExist(err) {
		t.Fatalf("the line did not move x.cfg: %v\n%s", err, errOut.String())
	}
	if strings.Contains(errOut.String(), "undo will NOT") {
		return // asked about, with the warning: nothing is promised
	}
	entry, ok, err := undo.PeekLastJournal(journal)
	if err != nil || !ok {
		t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
	}
	if errs := undo.Apply(entry); len(errs) != 0 && exact {
		t.Errorf("undo errors: %v", errs)
	}
	after := fileContents(t, dir)
	for name, want := range before {
		if got, ok := after[name]; !ok || got != want {
			t.Errorf("%s after undo: %d bytes (there: %v), want %d bytes", name, len(got), ok, len(want))
		}
	}
	if !exact {
		return
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			t.Errorf("%s is left over after undo", name)
		}
	}
}
