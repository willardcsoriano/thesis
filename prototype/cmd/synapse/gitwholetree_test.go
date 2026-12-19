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

// #328: a forced checkout, a discarding switch and a stash overwrite the whole
// working tree, so run from a subfolder they must still be undone byte for byte.
func TestWholeTreeGitFromASubfolderIsUndone(t *testing.T) {
	for _, line := range []string{
		"cd sub && git checkout -q -f",
		"git -C sub checkout -q -f",
		"cd sub && git checkout -q -f --",
		"cd sub && git checkout -q -f main",
		"cd sub && git switch -q --discard-changes main",
		"git -C sub switch -q -f main",
		"cd sub && git stash -q",
		"git -C sub stash push -q",
		"cd sub && git reset -q --hard",
		// Paths that reach above the folder the command runs in.
		"cd sub && git checkout -q -f -- :/",
		"cd sub && git restore ../kept a",
	} {
		t.Run(line, func(t *testing.T) {
			dir := wholeTreeRepo(t)
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			before := takeTree(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
			if b, err := os.ReadFile(filepath.Join(dir, "kept")); err != nil || string(b) != "kept\n" {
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

// wholeTreeRepo is a repository with a changed file at its top and one in sub, and
// makes it the working directory.
func wholeTreeRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "config", "user.email", "t@t")
	runGit(t, dir, "config", "user.name", "t")
	put(t, filepath.Join(dir, "kept"), "kept\n")
	put(t, filepath.Join(dir, "sub", "a"), "a\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "i")
	put(t, filepath.Join(dir, "kept"), "edited kept\n")
	put(t, filepath.Join(dir, "sub", "a"), "edited a\n")
	t.Chdir(dir)
	t.Setenv("HOME", t.TempDir())
	return dir
}
