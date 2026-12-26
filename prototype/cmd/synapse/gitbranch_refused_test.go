package main

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// refListing is every ref with what it points at, and where HEAD is.
func refListing(t *testing.T, dir string) string {
	t.Helper()
	var all string
	for _, args := range [][]string{{"for-each-ref", "--format=%(refname) %(objectname)"}, {"symbolic-ref", "-q", "HEAD"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, _ := cmd.Output() // a detached HEAD has no symbolic ref
		all += string(out)
	}
	return all
}

// #409: a branch create that git refuses changes nothing, and its undo used to run
// `git branch -D` on the branch that was already there, which held a commit nothing
// else had. Each line runs through the loop; afterwards, and after undo, every ref
// and HEAD must be where they were.
func TestARefusedBranchCreateIsNotUndoneIntoALostBranch(t *testing.T) {
	for _, line := range []string{
		"git checkout -b other",
		"git checkout -q -b other",
		"git switch -c other",
		"git switch -c nb --track HEAD~1",
		"git checkout -b nb --track HEAD~1",
		"git switch -c other HEAD~1",
	} {
		t.Run(line, func(t *testing.T) {
			dir, _ := cleanRepo(t)
			// A second commit, so HEAD~1 is a real commit that is not a branch: git
			// refuses `--track HEAD~1` for that reason and not for a missing ref.
			put(t, filepath.Join(dir, "second"), "second commit")
			runGit(t, dir, "add", "second")
			runGit(t, dir, "commit", "-q", "-m", "second")
			runGit(t, dir, "checkout", "-q", "-b", "other")
			put(t, filepath.Join(dir, "only-on-other"), "a commit only this branch has")
			runGit(t, dir, "add", "only-on-other")
			runGit(t, dir, "commit", "-q", "-m", "only on other")
			runGit(t, dir, "checkout", "-q", "-")
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			before := refListing(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			// A state change asks first; the owner says yes, git refuses the create,
			// and the undo that follows must not touch the branch that was there.
			confirm := func(string) bool { return true }
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", confirm, &out, &errOut, journal)
			if got := refListing(t, dir); got != before {
				t.Fatalf("git refused the create, yet the refs changed:\n%s\nbefore:\n%s\n%s", got, before, errOut.String())
			}
			if entry, ok, err := undo.PeekLastJournal(journal); err != nil {
				t.Fatal(err)
			} else if ok {
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo of a line that created nothing reported errors: %v\n%s", errs, errOut.String())
				}
			}
			if got := refListing(t, dir); got != before {
				t.Errorf("after undo the refs differ:\n%s\nbefore:\n%s\n%s", got, before, errOut.String())
			}
			if !strings.Contains(refListing(t, dir), "refs/heads/other ") {
				t.Errorf("the branch that was already there is gone")
			}
		})
	}
}
