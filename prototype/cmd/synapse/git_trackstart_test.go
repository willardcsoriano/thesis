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
		// A start point spelled as a revision expression names a commit, not a
		// branch: git refuses tracking there after it has moved the tree, and an
		// uncommitted edit to a tracked file goes with it (review of #523).
		"git checkout -t -b nb side~1",
		"git switch -c nb -t side~1",
		"git checkout -t -b nb HEAD~1^{commit}",
		"git switch -c nb -t HEAD~1^{commit}",
		"git checkout -t -b nb origin/rside~1",
		"git switch -c nb -t origin/rside~1",
		// The same refusal with the options spelled the way git also accepts them.
		"git checkout -t -bnb HEAD~1",
		"git checkout -bnb -t HEAD~1",
		"git switch --create=nb --track HEAD~1",
		"git switch --create nb --track HEAD~1",
		"git checkout HEAD~1 -t -b nb",
		// Start points git does take as branches.
		"git checkout -t -b nb side",
		"git checkout -t -b nb origin/rside",
		"git checkout -t -b nb refs/heads/side",
		"git checkout -t -b nb heads/side",
		"git checkout -t -b nb HEAD",
		"git checkout -t -bnb side",
	} {
		t.Run(strings.ReplaceAll(line, " ", "_"), func(t *testing.T) {
			dir := t.TempDir()
			runGit(t, dir, "init", "-q", "-b", "main")
			runGit(t, dir, "config", "user.email", "t@t")
			runGit(t, dir, "config", "user.name", "t")
			put(t, filepath.Join(dir, "f"), "one\n")
			put(t, filepath.Join(dir, "g"), "same\n")
			put(t, filepath.Join(dir, "other"), "o1\n")
			runGit(t, dir, "add", "-A")
			runGit(t, dir, "commit", "-qm", "first")
			runGit(t, dir, "branch", "older")
			put(t, filepath.Join(dir, "f"), "two\n")
			put(t, filepath.Join(dir, "other"), "o2\n")
			runGit(t, dir, "commit", "-qam", "second")
			// side and origin/rside sit on the second commit, so side~1 is the first.
			runGit(t, dir, "branch", "side")
			runGit(t, dir, "remote", "add", "origin", filepath.Join(dir, "no-such-remote"))
			runGit(t, dir, "update-ref", "refs/remotes/origin/rside", "HEAD")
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
				for _, f := range []string{"f", "g", "other"} {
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
