package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #318: what git reset --hard, checkout -f, restore and stash put back is read
// from git before the line runs, so a part ahead of them that changes the index
// made them take files that were never saved. These run the loop with analysis
// strict and look at the folder after undo. undone says the line must be restored
// without a warning; the others may be either restored or warned about.
var resetAfterLines = []struct {
	line   string
	undone bool
}{
	// The issue's lines: a file the line itself stages is not in the preview.
	{line: "git add important; git reset -q --hard"},
	{line: "git add -A && git reset -q --hard"},
	{line: "git add -f ignored.log; git reset -q --hard"},
	{line: "git add important; git checkout -q -f HEAD"},
	// The same through the other readers and other ways to stage.
	{line: "git add important; git checkout -q -f"},
	{line: "git add important; git restore -q --source=HEAD --staged --worktree ."},
	{line: "git add important; git stash -q"},
	{line: "git update-index --add important; git reset -q --hard"},
	{line: "sh -c 'git add important'; git reset -q --hard"},
	{line: "echo important | xargs git add; git reset -q --hard"},
	{line: "export GIT_INDEX_FILE=.git/other; git reset -q --hard"},
	{line: "rm .git/index; git reset -q --hard"},
	// At the same time, or in a later pass of a loop.
	{line: "git add important | git reset -q --hard"},
	{line: "git add important & git reset -q --hard"},
	{line: "for i in 1 2; do git reset -q --hard; git add important; done"},
	{line: "git reset -q --hard; git add important; git reset -q --hard"},
	// The change comes before the pipeline: the stages run together, but after it.
	{line: "git add important; git reset -q --hard | cat"},
	{line: "git add important; git stash -q | cat"},
	{line: "echo > .gitignore; git clean -fdq | cat"},
	// Not trusted, since the line holds more than one git command that lists
	// beforehand, or something other than cd and read-only commands (#318: the
	// same line rule as git clean, which the owner chose over tracking each change).
	{line: "rm kept; git reset -q --hard"},
	{line: "rm important; git reset -q --hard"},
	{line: "git reset -q --hard | cat"},
	{line: "git clean -fdq; git reset -q --hard"},
	{line: "git add important; git stash -q; git stash pop -q"},
	// The three shapes the tracking missed.
	{line: "while git add important; do git reset -q --hard; break; done"},
	{line: "cat <(git add important) >/dev/null; git reset -q --hard"},
	{line: "coproc git add important; git reset -q --hard"},
	// Nothing before them changes what git reads, so the preview holds.
	{line: "git reset -q --hard", undone: true},
	{line: "git checkout -q -f", undone: true},
	{line: "git checkout -q -- kept", undone: true},
	{line: "git status; git reset -q --hard", undone: true},
	{line: "git diff --stat; git checkout -q -f HEAD", undone: true},
	{line: "git reset -q --hard > /dev/null 2>&1", undone: true},
}

func TestGitResetAfterAChangeIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, c := range resetAfterLines {
		t.Run(c.line, func(t *testing.T) {
			dir, parent := cleanRepo(t)
			// Tracked files with changes, so that every reader has work to save.
			put(t, filepath.Join(dir, "kept"), "changed kept")
			put(t, filepath.Join(dir, "sub", "a"), "changed a")
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			before := takeTree(t, parent)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{c.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				if c.undone {
					t.Errorf("warned, want the line undone:\n%s", errOut.String())
				}
				return
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
			}
			var lost []string
			for _, p := range treesnap.Diff(before, takeTree(t, parent)) {
				if !strings.Contains(p, "work/.git/") && !strings.HasSuffix(p, "work/.git") {
					lost = append(lost, p)
				}
			}
			if len(lost) != 0 {
				t.Errorf("not warned, and after undo the folder differs: %q\n%s", lost, errOut.String())
			}
		})
	}
}
