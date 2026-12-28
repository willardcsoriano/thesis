package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #604: a move onto a name whose mkdir is behind a condition that did not hold takes
// that name, and undo removed the moved data. A real shell runs each line.
func TestMoveOntoFolderNeverMadeIsUndoneOrSaidNotToBe(t *testing.T) {
	lines := []string{
		"false && mkdir new; mv e new",
		"test -e nope && mkdir new; mv e new",
		"false && mkdir new; mv e/keep new",
		"true || mkdir new; mv e new",
		"if false; then mkdir new; fi; mv e new",
		"while false; do mkdir new; done; mv e new",
		"case x in y) mkdir new;; esac; mv e new",
		"false && mkdir new; ln e/keep new",
		"mkdir -q new; mv e/keep new",
		"mkdir -m zzz new; mv e/keep new",
		"mkdir --help new; mv e new",
		"mkdir a/new; mkdir a; mv e a/new",
		"mkdir -m 755 new; mv e/keep new",
		"false && touch new; mv e new",
		"mkdir new && mv e new",
		"false && mkdir new; mkdir -p new && mv e new",
		"[ -d out ] || mkdir out; mv e/keep out/",
	}
	for _, policy := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(policy+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "e", "keep"), "MINE\n")
				t.Chdir(dir)
				before := treeShape(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

				if strings.Contains(errOut.String(), "undo will NOT") {
					return // asked about, with the warning: nothing is promised
				}
				changed := strings.Join(treeShape(t, dir), "\n") != strings.Join(before, "\n")
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || (!ok && changed) {
					t.Fatalf("the line changed the tree and left no journal entry: %v\n%s", err, errOut.String())
				}
				if ok {
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
				}
				if got, want := strings.Join(treeShape(t, dir), "\n"), strings.Join(before, "\n"); got != want {
					t.Errorf("tree after undo differs\nwant:\n%s\ngot:\n%s", want, got)
				}
			})
		}
	}
}
