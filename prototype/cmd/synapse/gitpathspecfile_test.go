package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/ollama"
)

// #413: git can read the paths it acts on from a file. The analysis cannot see
// them, so a line that does must ask, not run as if it touched nothing. Each line
// would overwrite or remove the changed file named in F.
func TestGitPathspecFromFileIsAskedNotRunSilently(t *testing.T) {
	for _, line := range []string{
		"git checkout -q --pathspec-from-file=F",
		"git restore -q --pathspec-from-file=F",
		"git checkout -q HEAD --pathspec-from-file=F",
		"git checkout -q --pathspec-from-file F",
		"git restore -q --pathspec-from-file=F --pathspec-file-nul",
		"git restore -q --pathspec-from-f=F",
		"git -C sub restore -q --pathspec-from-file=../F",
		"git stash push -q --pathspec-from-file=F",
		"git rm -q -f --pathspec-from-file=F",
	} {
		for _, mode := range []string{"strict", "capture"} {
			t.Run(mode+"/"+line, func(t *testing.T) {
				dir := wholeTreeRepo(t)
				put(t, filepath.Join(dir, "F"), "kept\n")
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				asked := false
				var out, errOut bytes.Buffer
				// Declining must leave the folder as it was.
				runLoop(context.Background(), ollama.New(server.URL), "m", "revert", func(string) bool { asked = true; return false }, &out, &errOut, journal)
				if !asked {
					t.Fatalf("the line ran without asking:\n%s", errOut.String())
				}
				if b, err := os.ReadFile(filepath.Join(dir, "kept")); err != nil || string(b) != "edited kept\n" {
					t.Errorf("declined, but kept = %q, %v", b, err)
				}
			})
		}
	}
}
