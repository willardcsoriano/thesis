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
	"synapseos/internal/undo"
)

// #466: `git checkout -t -b nb HEAD~1` rewrites the index and the work tree to the
// older commit and only then fails ("starting point is not a branch"). The line
// exits nonzero but the journal entry is written all the same, so undo must put the
// files and the index back, or the question must say it cannot.
func TestGitCreateBranchAtAnOlderCommitIsUndoneOrWarned(t *testing.T) {
	for _, line := range []string{
		"git checkout -t -b nb HEAD~1",
		"git checkout --track -b nb HEAD~1",
		"git checkout --track=direct -b nb HEAD~1",
		"git switch --track -c nb HEAD~1",
		"git switch -t -c nb HEAD~1",
		// The same line without --track succeeds and must still be undone.
		"git checkout -b nb HEAD~1",
		"git switch -c nb HEAD~1",
		// A start point that is a branch: tracking works, the tree moves with it.
		"git checkout -t -b nb older",
		"git switch --track -c nb older",
		"git checkout -b nb",
	} {
		t.Run(strings.ReplaceAll(line, " ", "_"), func(t *testing.T) {
			dir := t.TempDir()
			runGit(t, dir, "init", "-q", "-b", "main")
			runGit(t, dir, "config", "user.email", "t@t")
			runGit(t, dir, "config", "user.name", "t")
			put(t, filepath.Join(dir, "f"), "one\n")
			put(t, filepath.Join(dir, "g"), "same\n")
			runGit(t, dir, "add", "-A")
			runGit(t, dir, "commit", "-qm", "first")
			runGit(t, dir, "branch", "older")
			put(t, filepath.Join(dir, "f"), "two\n")
			runGit(t, dir, "commit", "-qam", "second")
			t.Chdir(dir)
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "strict")

			state := func() string {
				var b strings.Builder
				for _, args := range [][]string{
					{"symbolic-ref", "-q", "HEAD"}, {"for-each-ref", "--format=%(refname) %(objectname)"},
					{"ls-files", "-s"}, {"status", "--porcelain=v1", "-uall"},
				} {
					out, _ := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
					b.WriteString(strings.Join(args, " ") + ":\n" + string(out))
				}
				for _, f := range []string{"f", "g"} {
					out, _ := os.ReadFile(filepath.Join(dir, f))
					b.WriteString(f + "=" + string(out))
				}
				return b.String()
			}
			before := state()
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := 0
			runLoop(context.Background(), ollama.New(server.URL), "m", "branch off", func(string) bool { asked++; return true }, &out, &errOut, journal)
			if state() == before {
				t.Fatalf("the line changed nothing, so the test proves nothing:\n%s", errOut.String())
			}
			if strings.Contains(errOut.String(), "undo will NOT") {
				if asked == 0 {
					t.Errorf("the loss was only reported after the line ran\n%s", errOut.String())
				}
				return
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			if after := state(); after != before {
				t.Errorf("after undo the repository differs\nbefore:\n%s\nafter:\n%s\n%s", before, after, errOut.String())
			}
		})
	}
}
