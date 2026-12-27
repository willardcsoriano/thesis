package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// The dry run of a git clean is built from the parsed words, and it must read
// each as the line does. An empty word dropped from it turned `-e ""` into a
// bare -e, which took the next word as its pattern (so `--no-dry-run` turned the
// dry run into a real clean), and a negated bracket pattern, a ~ after = that
// bash expands, or a ^ must keep their meaning (#361, review). Every file the
// line removes must be there after the line and undo; a line the dry run did
// not delete anything for removes nothing.
func TestGitCleanDryRunReadsEveryWordAsTheLineDoes(t *testing.T) {
	untracked := []string{"keep", "u", "important", "build/out", "aaa", "bbb", "log0", "log1", "a.c", "a.o", ".env", "~", "a=~"}
	for _, line := range []string{
		`false && x=$(git clean -fd -e "" -- --no-dry-run)`,
		`echo "$(git clean -fd -e """" -- --no-dry-run)"`,
		`git clean -fd -e "" -- --no-dry-run`,
		`git clean -fd -e "" -e keep`,
		`git clean -fdx -e "" -e .env`,
		`git clean -fd -- [!a]*`,
		`git clean -f -- log[!0]`,
		`git clean -f -- log[^0]`,
		`git clean -f -- a.[!c]`,
		`git clean -f -- [!"a"]*`,
		// An empty "" before a ~ is a word piece, not nothing: dropped, the ~ is
		// the home directory, git lists nothing and nothing is saved.
		`git clean -f -- u ""~`,
		`git clean -f -- important ""~`,
		`git clean -fd -- . ""~`,
		`git clean -f -- ""~`,
		`git clean -f -- a=""~`,
		`git clean -f -- a=~""`,
		`git clean -f -- a""=~`,
		`git clean -fd -e zzz -- u a""=~`,
	} {
		for _, mode := range []string{"off", "strict"} {
			t.Run(mode+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := filepath.Join(t.TempDir(), "work")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				runGit(t, dir, "init", "-q")
				put(t, filepath.Join(dir, "tracked"), "t\n")
				runGit(t, dir, "add", "tracked")
				runGit(t, dir, "commit", "-q", "-m", "x")
				for _, n := range untracked {
					put(t, filepath.Join(dir, n), n+"\n")
				}
				t.Chdir(dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
				if entry, ok, err := undo.PeekLastJournal(journal); err == nil && ok {
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
				}
				got := fileContents(t, dir)
				for _, n := range untracked {
					if got[n] != n+"\n" {
						t.Errorf("%s = %q after the line and undo, want it kept\n%s", n, got[n], errOut.String())
					}
				}
			})
		}
	}
}
