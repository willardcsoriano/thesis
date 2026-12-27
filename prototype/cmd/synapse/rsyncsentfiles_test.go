package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #479: --remove-sent-files is the old spelling of --remove-source-files, and
// rsync deletes each file it sent under either one. The analysis checked only
// the new spelling, so the line ran without asking and undo did not bring the
// source back. rsync accepts no abbreviation of its options, so only the exact
// old spelling needs a test.
func TestRsyncOldSpellingOfRemoveSourceAsks(t *testing.T) {
	lines := []string{
		"rsync -a --remove-sent-files dir_a/item.txt dir_c/",
		"rsync -a --remove-sent-files dir_a/ dir_c/",
		"rsync --remove-sent-files -a dir_a/item.txt dir_c/",
		// The new spelling is the control: it already asked.
		"rsync -a --remove-source-files dir_a/item.txt dir_c/",
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(mode+"/"+line, func(t *testing.T) {
				withAnalysis(t, mode)
				// The loop tests turn the resolver off; this bug lives in the
				// dry run that finds what rsync would copy, so it runs here.
				t.Setenv("SYNAPSE_RESOLVE", "auto")
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "dir_a/item.txt"), "source\n")
				put(t, filepath.Join(dir, "dir_c/item.txt"), "old\n")
				if err := os.Chtimes(filepath.Join(dir, "dir_a/item.txt"), time.Time{}, time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(filepath.Join(dir, "dir_c/item.txt"), time.Time{}, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
					t.Fatal(err)
				}
				chdir(t, dir)
				before := fileContents(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				asked := false
				runLoop(context.Background(), ollama.New(server.URL), "m", "move the file", func(string) bool { asked = true; return true }, &out, &errOut, journal)
				if !asked {
					t.Fatalf("the line ran without asking:\n%s", errOut.String())
				}
				if strings.Contains(errOut.String(), "undo will NOT") {
					return // it said plainly that undo cannot bring the file back
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry and no warning: %v\n%s", err, errOut.String())
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				after := fileContents(t, dir)
				for name, want := range before {
					if got, ok := after[name]; !ok || got != want {
						t.Errorf("%s after undo = %q (there: %v), want %q", name, got, ok, want)
					}
				}
			})
		}
	}
}
