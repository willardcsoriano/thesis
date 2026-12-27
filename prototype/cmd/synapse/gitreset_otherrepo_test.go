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

// #329: a git reset --hard in a repository other than the folder the line runs
// in (git -C, or several repositories in one line) was recorded as one commit
// id and reset in the working folder, so undo failed or restored nothing.
// These run the lines from a folder holding two repositories, outside both,
// and compare each repository's commit and the folder's files afterwards.
//
// A line with two git commands that change files is not here: the analysis does
// not trust such a line (#318), so it asks and says undo will not bring it back.
// What the journal keeps when a plan does capture two repositories is tested in
// internal/gate (TestCaptureTwoRepositoriesResetsEachInItsOwn).
var resetOtherRepoLines = []string{
	"git -C r1 reset --hard HEAD~1",
	"git -C r1 reset -q --hard HEAD~1",
	"cd r1 && git reset --hard HEAD~1",
}

// twoRepos makes r1 and r2 under one folder, each with two commits and an
// uncommitted edit of a tracked file, and returns the folder.
func twoRepos(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in this environment")
	}
	t.Setenv("HOME", t.TempDir())
	parent := t.TempDir()
	for _, r := range []string{"r1", "r2"} {
		dir := filepath.Join(parent, r)
		put(t, filepath.Join(dir, "f.txt"), "one\n")
		put(t, filepath.Join(dir, "g.txt"), "g\n")
		runGit(t, dir, "init", "-q")
		runGit(t, dir, "add", ".")
		runGit(t, dir, "commit", "-qm", "chore: one")
		put(t, filepath.Join(dir, "f.txt"), "two\n")
		runGit(t, dir, "commit", "-qam", "chore: two")
		// Let git write the files, so their modes are the ones a reset gives
		// them whatever the umask is, then make the uncommitted edit.
		for _, f := range []string{"f.txt", "g.txt"} {
			if err := os.Remove(filepath.Join(dir, f)); err != nil {
				t.Fatal(err)
			}
		}
		runGit(t, dir, "checkout", "--", "f.txt", "g.txt")
		put(t, filepath.Join(dir, "g.txt"), "an uncommitted edit in "+r+"\n")
	}
	return parent
}

func headOf(t *testing.T, dir string) string {
	t.Helper()
	c := exec.Command("git", "rev-parse", "HEAD")
	c.Dir = dir
	b, err := c.Output()
	if err != nil {
		t.Fatalf("rev-parse in %s: %v", dir, err)
	}
	return strings.TrimSpace(string(b))
}

func notInGit(paths []string) []string {
	var out []string
	for _, p := range paths {
		if !strings.Contains("/"+p+"/", "/.git/") {
			out = append(out, p)
		}
	}
	return out
}

// Through the loop, undone by undo.Apply as the recovery check does.
func TestResetInAnotherRepositoryIsUndone(t *testing.T) {
	for _, line := range resetOtherRepoLines {
		t.Run(line, func(t *testing.T) {
			parent := twoRepos(t)
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			chdir(t, parent)
			before := takeTree(t, parent)
			h1, h2 := headOf(t, filepath.Join(parent, "r1")), headOf(t, filepath.Join(parent, "r2"))
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "go back", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				t.Fatalf("warned that undo cannot bring it back, and the analysis called it recoverable:\n%s", errOut.String())
			}
			if headOf(t, filepath.Join(parent, "r1")) == h1 {
				t.Fatalf("the line did not move r1; the test proves nothing:\n%s", errOut.String())
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: ok=%v err=%v", ok, err)
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			if got := headOf(t, filepath.Join(parent, "r1")); got != h1 {
				t.Errorf("r1 is at %s after undo, want %s", got, h1)
			}
			if got := headOf(t, filepath.Join(parent, "r2")); got != h2 {
				t.Errorf("r2 is at %s after undo, want %s", got, h2)
			}
			if lost := notInGit(treesnap.Diff(before, takeTree(t, parent))); len(lost) != 0 {
				t.Errorf("after undo the files differ: %q", lost)
			}
		})
	}
}

// Through the command line, undone by synapse undo, which is ApplySafely.
func TestUndoCommandResetsAnotherRepository(t *testing.T) {
	for _, line := range resetOtherRepoLines {
		t.Run(line, func(t *testing.T) {
			parent := twoRepos(t)
			home := t.TempDir()
			before := takeTree(t, parent)
			h1, h2 := headOf(t, filepath.Join(parent, "r1")), headOf(t, filepath.Join(parent, "r2"))
			m := newFakeModel(t, runStep(line))
			if r := execSynapse(t, synapseRun{args: []string{"run", "go back"}, env: m.env(), dir: parent, home: home, stdin: "y\n"}); r.code != exitOK {
				t.Fatalf("setup: %d %s", r.code, r.stderr)
			}
			if headOf(t, filepath.Join(parent, "r1")) == h1 {
				t.Fatal("the line did not move r1; the test proves nothing")
			}
			r := undoYes(t, parent, home)
			if r.code != exitOK || strings.Contains(r.stdout+r.stderr, "nothing was undone") {
				t.Errorf("undo: exit %d\n%s%s", r.code, r.stdout, r.stderr)
			}
			if got := headOf(t, filepath.Join(parent, "r1")); got != h1 {
				t.Errorf("r1 is at %s after undo, want %s", got, h1)
			}
			if got := headOf(t, filepath.Join(parent, "r2")); got != h2 {
				t.Errorf("r2 is at %s after undo, want %s", got, h2)
			}
			if lost := notInGit(treesnap.Diff(before, takeTree(t, parent))); len(lost) != 0 {
				t.Errorf("after undo the files differ: %q\n%s", lost, r.stdout)
			}
		})
	}
}
