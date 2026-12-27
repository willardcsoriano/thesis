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

// A folder the line made by moving or copying things in holds what it brought, and
// rmdir on it fails at run time, so a later write into it overwrites what was moved
// (the review of #442). Each line either asks, or undo gives back every file and
// folder the line moved or overwrote. The file that matters is full/f.
var rmdirMovedLines = []string{
	"mv full x; rmdir x; cp o x/f",
	"mv full x; rmdir x; cp -f o x/f",
	"mv full x || true; rmdir x; cp o x/f",
	"mkdir -p x && mv full/f x/; rmdir x; cp o x/f",
	"mv full x; mv x y; rmdir y; cp o y/f",
	"mv full x; rmdir x; echo new > x/f",
	"mv full x; rmdir x; truncate -s0 x/f",
	"mv full x; rmdir x; cat o > x/f",
	"mv full x; rmdir x; cat o | tee x/f",
	"mv full x; rmdir x; mv o x",
	"mv full x && rmdir x",
}

func TestRmdirOfAFolderFilledByAMoveIsAskedOrUndone(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range rmdirMovedLines {
			t.Run(mode+"/"+line, func(t *testing.T) {
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "full", "f"), "keep")
				put(t, filepath.Join(dir, "o"), "other")
				t.Chdir(dir)
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
				if told := errOut.String(); strings.Contains(told, "undo will NOT") || strings.Contains(told, "Undo cannot take this back") {
					return
				}
				if entry, ok, err := undo.PeekLastJournal(journal); err != nil {
					t.Fatal(err)
				} else if ok {
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
				}
				got, err := os.ReadFile(filepath.Join(dir, "full", "f"))
				if err != nil || string(got) != "keep" {
					t.Errorf("not warned, and after undo full/f is %q, %v\n%s", got, err, errOut.String())
				}
			})
		}
	}
}
