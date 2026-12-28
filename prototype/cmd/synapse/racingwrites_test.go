package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #481: stages of a pipeline run at the same time, and the first stage here waits
// before it copies, so the other stage has already changed the tree by then. A copy
// that names its sources by a glob, a copy or move that something else writes into or
// out of, and an rsync whose list file or destination another stage writes were each
// analysed from the tree as it is before the line, so what they did after the
// other stage was neither recorded nor undone.
func TestRacingStagesAskOrAreUndoneExactly(t *testing.T) {
	lines := []string{
		// A glob lists dir_a when the copy starts, after new.txt is there.
		"{ sleep 0.3; cp dir_a/* dir_b; } | touch dir_a/new.txt",
		"{ sleep 0.3; cp -r dir_a/* dir_b; } | touch dir_a/new.txt",
		"{ sleep 0.3; install dir_a/* dir_b; } | touch dir_a/new.txt",
		"{ sleep 0.3; for f in dir_a/*; do cp $f dir_b; done; } | touch dir_a/new.txt",
		"{ sleep 0.3; mv dir_a/* dir_b/; } | mv b.txt dir_a/",
		// rsync reads its list file when it starts.
		"{ sleep 0.3; rsync -a --files-from=list dir_a/ dir_c/; } | echo other > list",
		// Another stage writes where the copy writes.
		"{ sleep 0.3; rsync -a --delete dir_a/ dir_c/; } | mv b.txt dir_c/",
		"{ sleep 0.3; cp -r dir_a/. dir_c; } | mv b.txt dir_c/item.txt",
		// Controls: stages that do not touch each other.
		"{ sleep 0.3; cp dir_a/* dir_e; } | touch dir_c/new.txt",
		"{ sleep 0.3; cp dir_a/item.txt dir_e; } | touch dir_a/new.txt",
	}
	untouched := map[string]bool{lines[len(lines)-2]: true, lines[len(lines)-1]: true}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(mode+"/"+line, func(t *testing.T) {
				withAnalysis(t, mode)
				// The loop tests turn the resolver off; the copies and the rsync
				// listings are made by the resolver, so it runs here.
				t.Setenv("SYNAPSE_RESOLVE", "auto")
				dir := filepath.Join(t.TempDir(), "work")
				when := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
				for _, d := range []string{"dir_a", "dir_b", "dir_c"} {
					put(t, filepath.Join(dir, d, "item.txt"), d+"\n")
					if err := os.Chtimes(filepath.Join(dir, d, "item.txt"), time.Time{}, when); err != nil {
						t.Fatal(err)
					}
				}
				put(t, filepath.Join(dir, "dir_a/other"), "from_a\n")
				put(t, filepath.Join(dir, "dir_c/other"), "keep_in_c\n")
				put(t, filepath.Join(dir, "list"), "item.txt\n")
				put(t, filepath.Join(dir, "b.txt"), "b\n")
				if err := os.Mkdir(filepath.Join(dir, "dir_e"), 0o755); err != nil {
					t.Fatal(err)
				}
				chdir(t, dir)
				before := fileContents(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				asked := false
				runLoop(context.Background(), ollama.New(server.URL), "m", "copy the files", func(string) bool { asked = true; return true }, &out, &errOut, journal)
				if untouched[line] {
					if asked {
						t.Errorf("a line whose stages do not touch each other asked:\n%s", errOut.String())
					}
					return
				}
				if !asked {
					if entry, ok, err := undo.PeekLastJournal(journal); err != nil || !ok {
						t.Fatalf("the line ran without asking and left no journal entry (%v):\n%s", err, errOut.String())
					} else if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
					if after := fileContents(t, dir); !reflect.DeepEqual(after, before) {
						t.Errorf("the line ran without asking and undo did not restore the tree\nbefore %v\nafter  %v", before, after)
					}
					return
				}
				if strings.Contains(errOut.String(), "undo will NOT") {
					return // it said plainly that undo cannot restore it
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("asked, but no journal entry and no warning: %v\n%s", err, errOut.String())
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				if after := fileContents(t, dir); !reflect.DeepEqual(after, before) {
					t.Errorf("undo did not restore the tree\nbefore %v\nafter  %v", before, after)
				}
			})
		}
	}
}
