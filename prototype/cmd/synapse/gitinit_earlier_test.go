package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// repoOnMaster makes dir a repository on master with two commits, the shape the
// review of #417 reproduced the loss on.
func repoOnMaster(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-q", "-b", "master")
	put(t, filepath.Join(dir, "a"), "one\n")
	runGit(t, dir, "add", "a")
	runGit(t, dir, "commit", "-qm", "one")
	put(t, filepath.Join(dir, "a"), "two\n")
	runGit(t, dir, "commit", "-qam", "two")
}

func gitLog(t *testing.T, dir string) string {
	t.Helper()
	c := exec.Command("git", "log", "--oneline", "--all")
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		return "ERR " + err.Error()
	}
	return string(out)
}

// #417 review: a line that takes the folder's repository away and then runs git init
// must not leave an undo that deletes the repository it brings back. The safe
// outcomes are a warning that undo will not cover the line, or an undo that puts
// the folder back exactly, history included. Losing history silently is the failure.
func TestGitInitAfterTheRepositoryWasTakenAwayDoesNotLoseItOnUndo(t *testing.T) {
	for _, tc := range []struct{ name, line string }{
		{"rm then init with another branch", "rm -rf .git && git init -b main"},
		{"relative spellings", "cd . && rm -rf ./.git && git init"},
		{"find delete", "find .git -delete && git init -b main"},
		{"mv aside", "mv .git old.git && git init"},
		{"staged blob in the new one", "rm -rf .git && git init -b main && echo x > staged && git add staged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			dir := t.TempDir()
			repoOnMaster(t, dir)
			t.Chdir(dir)
			before := takeTree(t, dir)
			logBefore := gitLog(t, dir)

			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{tc.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "remake the repository", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				return // told the person the undo does not cover this line: safe
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry and no warning: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Logf("undo errors: %v", errs)
			}
			if got := gitLog(t, dir); got != logBefore {
				t.Errorf("history after undo = %q, want %q", got, logBefore)
			}
			if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
				t.Errorf("after undo the folder differs from before: %q", d)
			}
		})
	}
}

// A link the line makes to a folder that already holds a repository: the init is a
// re-init, and undoing the line removes the link and leaves the repository alone.
func TestGitInitThroughALinkToARepositoryLeavesItOnUndo(t *testing.T) {
	for _, line := range []string{"ln -s dir_c C && git init C", "ln -s dir_c C && git -C C init"} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			dir := t.TempDir()
			repoOnMaster(t, filepath.Join(dir, "dir_c"))
			t.Chdir(dir)
			before := takeTree(t, dir)
			logBefore := gitLog(t, filepath.Join(dir, "dir_c"))

			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "link the repository", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				t.Fatalf("warned, want the line undone:\n%s", errOut.String())
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			if got := gitLog(t, filepath.Join(dir, "dir_c")); got != logBefore {
				t.Errorf("history after undo = %q, want %q", got, logBefore)
			}
			if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
				t.Errorf("after undo the folder differs from before: %q", d)
			}
		})
	}
}
