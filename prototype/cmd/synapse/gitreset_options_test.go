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

// #315: a git reset --hard is asked about however git's options are written.
// With options the HEAD of this folder may be the wrong one to go back to, so
// the line is warned about and no HEAD is recorded; without them it is undone.
func TestGitResetOptionsAreAskedAndUndoneOrSaidNotToBe(t *testing.T) {
	for _, c := range []struct {
		line  string
		plain bool
	}{
		{"git reset -q --hard HEAD~1", true},
		{"git -C sub reset -q --hard HEAD~1", false},
		{"git -c core.quotePath=false reset -q --hard HEAD~1", false},
		{"git --git-dir=.git reset -q --hard HEAD~1", false},
	} {
		for _, mode := range []string{"strict", "off"} {
			// The analysis path records the HEAD of another repository itself
			// (#329), so only the list path is held to the warning here.
			if mode == "strict" && !c.plain {
				continue
			}
			t.Run(mode+"/"+c.line, func(t *testing.T) {
				dir, _ := cleanRepo(t)
				put(t, filepath.Join(dir, "kept"), "second")
				runGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qam", "second")
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{c.line, "DONE"})
				defer server.Close()
				asked := false
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "reset", func(string) bool { asked = true; return true }, &out, &errOut, journal)
				if !asked {
					t.Fatalf("not asked:\n%s", errOut.String())
				}
				warned := strings.Contains(errOut.String(), "undo will NOT")
				if warned == c.plain {
					t.Errorf("warned = %v:\n%s", warned, errOut.String())
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil {
					t.Fatal(err)
				}
				if !c.plain {
					if ok && len(entry.GitResets()) > 0 {
						t.Errorf("recorded a HEAD that may be of the wrong repository: %+v", entry)
					}
					return
				}
				if !ok || len(entry.GitResets()) == 0 {
					t.Fatalf("no HEAD recorded: %+v", entry)
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Fatalf("undo errors: %v", errs)
				}
				if got := readFile(t, filepath.Join(dir, "kept")); got != "second" {
					t.Errorf("kept = %q after undo", got)
				}
			})
		}
	}
}
