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

// #402: a forced checkout of a name that looks like a pathspec (":/c1",
// "HEAD^{/c}") but is a revision rewrites the whole tree, so it must be
// previewed and undone as the forced switch it is, not as a restore of one path
// that matches nothing. With several -C each applies to the one before it.
func TestForcedCheckoutOfARevisionThatLooksLikeAPathspecIsUndone(t *testing.T) {
	for _, line := range []string{
		"git checkout -q -f :/c1",
		"git checkout -qf :/c1",
		"git checkout -q --force :/c1",
		"git checkout -q --detach -f :/c1",
		"git checkout -q -f :/c1 --",
		"git checkout -q -f 'HEAD^{/c[1]}'",
		"git checkout -q -f 'main^{/fix: one}'",
		"git -C . -C sub -C .. checkout -q -f :/c1",
		"git -C sub -C .. checkout -q -f",
	} {
		t.Run(line, func(t *testing.T) {
			dir := revspecRepo(t)
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			before := takeTree(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "go back", func(string) bool { return true }, &out, &errOut, journal)
			if b, err := os.ReadFile(filepath.Join(dir, "kept")); err != nil || string(b) == "edited kept\n" {
				t.Fatalf("the line did not run: kept = %q, %v\n%s", b, err, errOut.String())
			}
			if strings.Contains(errOut.String(), "undo will NOT") {
				t.Fatalf("warned, want the line undone:\n%s", errOut.String())
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v", err)
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			var lost []string
			for _, p := range treesnap.Diff(before, takeTree(t, dir)) {
				if !strings.Contains(p, " .git/") && !strings.HasSuffix(p, " .git") {
					lost = append(lost, p)
				}
			}
			if len(lost) != 0 {
				t.Errorf("after undo the folder differs: %q\n%s", lost, errOut.String())
			}
		})
	}
}

// revspecRepo is a repository with two commits, "c1" and "fix: one", and an
// edit to a file in each of the top and sub that neither commit holds, and makes
// it the working directory.
func revspecRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "config", "user.email", "t@t")
	runGit(t, dir, "config", "user.name", "t")
	put(t, filepath.Join(dir, "kept"), "one\n")
	put(t, filepath.Join(dir, "sub", "a"), "a one\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "c1")
	put(t, filepath.Join(dir, "kept"), "two\n")
	put(t, filepath.Join(dir, "sub", "a"), "a two\n")
	runGit(t, dir, "commit", "-qam", "fix: one")
	put(t, filepath.Join(dir, "kept"), "edited kept\n")
	put(t, filepath.Join(dir, "sub", "a"), "edited a\n")
	t.Chdir(dir)
	t.Setenv("HOME", t.TempDir())
	return dir
}
