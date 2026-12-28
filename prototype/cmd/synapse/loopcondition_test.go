package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #569: a loop's condition runs again after the body, in what the body left behind, so
// a write that was harmless the first time may land on a file the second time.
func TestALoopConditionIsReadAgainAfterTheBody(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "s"), "source\n")
		put(t, filepath.Join(dir, "o", "f"), "the user's\n")
	}
	lines := []string{
		"until cp s n/f; do ln -s o n; done",
		"while ! cp s n/f; do ln -s o n; done",
		"until echo x > n/f; do ln -s o n; done",
		"until tee n/f < s; do ln -s o n; done",
		"until mv s n/f; do ln -s o n; done",
		"until cp s n/f; do mv o n; done",
		"d=n; until cp s $d/f; do d=o; done",
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(mode+"/"+strings.NewReplacer(" ", "_", "/", "~").Replace(line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never")
				setup(t, dir)
				t.Chdir(dir)
				before := takeTree(t, dir)

				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				asked := false
				confirm := func(string) bool { asked = true; return false }
				runLoop(context.Background(), ollama.New(server.URL), "m", "go", confirm, &out, &errOut, journal)
				t.Logf("asked=%v changed=%v", asked, treesnap.Diff(before, takeTree(t, dir)))
				if !asked {
					if entry, ok, err := undo.PeekLastJournal(journal); err != nil || !ok {
						t.Fatalf("no journal entry: ok=%v err=%v", ok, err)
					} else if res := undo.ApplySafely(entry); len(res.Errs) != 0 || res.Aborted {
						t.Errorf("undo errors: %v (aborted %v)", res.Errs, res.Aborted)
					}
				}
				if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
					t.Errorf("left after asking or undo: %v\n%s", d, errOut.String())
				}
			})
		}
	}
}

// In a session folder reached through a symlink, the two readings of a condition
// name a file two ways, and undo must still put it back once.
func TestALoopConditionKeepsOneCopyOfAFileInALinkedFolder(t *testing.T) {
	lines := []string{
		"until mv keep bak && touch keep; do sleep 1; done",
		"until mv keep bak && echo x > keep; do sleep 1; done",
		"until mv keep bak && cat s > keep; do sleep 1; done",
		"until mv keep bak && tee keep < s; do sleep 1; done",
		"until mv keep bak && cp s keep; do sleep 1; done",
		"until mv keep bak && cp -n s keep; do sleep 1; done",
		"while ! { mv keep bak && cp s keep; }; do break; done",
		"until test -e keep && mv keep bak && cp s keep; do sleep 1; done",
		"mv keep bak && cp s keep || { mv keep bak && cp s keep; }",
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(mode+"/"+strings.NewReplacer(" ", "_", "/", "~").Replace(line), func(t *testing.T) {
				base := t.TempDir()
				dir, link := filepath.Join(base, "real"), filepath.Join(base, "link")
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never")
				put(t, filepath.Join(dir, "s"), "source\n")
				put(t, filepath.Join(dir, "keep"), "the user's\n")
				if err := os.Symlink(dir, link); err != nil {
					t.Fatal(err)
				}
				t.Chdir(link)
				before := takeTree(t, dir)

				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				// Asked or not, the line runs: the user says yes, and can still undo.
				asked := false
				confirm := func(string) bool { asked = true; return true }
				runLoop(context.Background(), ollama.New(server.URL), "m", "go", confirm, &out, &errOut, journal)
				t.Logf("asked=%v changed=%v", asked, treesnap.Diff(before, takeTree(t, dir)))
				if entry, ok, err := undo.PeekLastJournal(journal); err != nil || !ok {
					t.Fatalf("no journal entry: ok=%v err=%v", ok, err)
				} else if res := undo.ApplySafely(entry); len(res.Errs) != 0 || res.Aborted {
					t.Errorf("undo errors: %v (aborted %v)", res.Errs, res.Aborted)
				}
				if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
					t.Errorf("left after undo: %v\n%s", d, errOut.String())
				}
			})
		}
	}
}
