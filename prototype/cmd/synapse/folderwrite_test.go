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

// A line that removes a folder and puts something back under the same name, behind a
// move, is read as writing to the folder it removed. A copy of a written path is a
// copy of a file's bytes, so for a folder nothing was saved (#621).
func TestAFolderRemovedAndWrittenAgainIsRestored(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range []string{
			"mv d e && rm -r e/in && mkdir e/in",
			"rm d/in/f; mv d e; echo x > e/in/f",
			"rm -r d/in; mv d e; mkdir e/in",
			"rm -r d/in && mv d e && mkdir e/in",
			"mv d e && rm -r e/in && mkdir -p e/in/new",
			"mv d e && rm -r e/in && mv src e/in",
			"mv d e && rm -r e/in && cp -r src e/in",
			"mv d e && rm -r e/in && touch e/in",
			"rm -r d/in && cp -r src d/in",
			"rm -r d/in && mv src d/in",
		} {
			t.Run(mode+"/"+line, func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				for _, d := range []string{"d/in/deep", "src"} {
					if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				put(t, filepath.Join(dir, "d", "in", "f"), "precious\n")
				put(t, filepath.Join(dir, "d", "in", "deep", "g"), "also\n")
				put(t, filepath.Join(dir, "src", "f"), "other\n")
				t.Chdir(dir)
				before := takeTree(t, dir)

				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy",
					func(string) bool { return true }, &out, &errOut, journal)
				if len(treesnap.Diff(before, takeTree(t, dir))) == 0 {
					t.Fatalf("the line did not run:\n%s", errOut.String())
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: ok=%v err=%v\n%s", ok, err, errOut.String())
				}
				if res := undo.ApplySafely(entry); len(res.Errs) != 0 || res.Aborted {
					t.Errorf("undo errors: %v (aborted %v)", res.Errs, res.Aborted)
				}
				if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
					t.Errorf("after undo the folder differs: %q\n%s",
						d, strings.TrimSpace(errOut.String()))
				}
			})
		}
	}
}
