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

// #392: git checkout -f, reset --hard, switch -f, checkout REV -- . and restore
// --source=REV . write the files of another commit over the working tree. A
// file git does not track, but that the other commit does, is overwritten with
// no refusal and no copy. The preview listed only what differs from HEAD, so
// such a file was never saved. Each row runs the loop, then undoes it, and
// the folder must be as it was, or the person must have been asked or told.
// The fixture has a branch "other" that tracks four files whose names the
// working tree holds as untracked or ignored files with other content.
func untrackedInTheWay(t *testing.T) (dir, parent string) {
	t.Helper()
	dir, parent = cleanRepo(t)
	runGit(t, dir, "checkout", "-q", "-b", "other")
	for _, f := range []string{"gone.txt", "deep/x", "ignored.log"} {
		put(t, filepath.Join(dir, f), "from other "+f)
	}
	runGit(t, dir, "add", "-f", "gone.txt", "deep/x", "ignored.log")
	runGit(t, dir, "commit", "-q", "-m", "other")
	runGit(t, dir, "checkout", "-q", "-")
	// Git removed the files when it went back; they are now in the way.
	for _, f := range []string{"gone.txt", "deep/x", "ignored.log"} {
		put(t, filepath.Join(dir, f), "mine "+f)
	}
	return dir, parent
}

var untrackedLines = []string{
	"git checkout -q -f other",
	"git reset -q --hard other",
	"git switch -q -f other",
	"git switch -q --discard-changes other",
	"git checkout -q other -- .",
	"git checkout -q other -- gone.txt",
	"git restore -q --source=other .",
	"git restore -q --source other --worktree .",
	"git restore -q -s other deep",
	"git checkout -q -f other~0",
	"git reset -q --hard refs/heads/other",
	"git checkout -q -f $(git rev-parse other)",
}

// untrackedRow runs the loop on line over the repository setup builds, in each
// analysis mode, undoes the last journal entry, and requires the folder to be as it
// was unless the person was told undo will not bring it back.
func untrackedRow(t *testing.T, line string, setup func(t *testing.T) (dir, parent string)) {
	t.Helper()
	for _, mode := range []string{"strict", "capture"} {
		t.Run(mode+"/"+line, func(t *testing.T) {
			_, parent := setup(t)
			t.Setenv("SYNAPSE_ANALYSIS", mode)
			before := takeTree(t, parent)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { asked = true; return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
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
				t.Errorf("asked=%v, not warned, and after undo the folder differs: %q\n%s", asked, lost, errOut.String())
			}
		})
	}
}

func TestUntrackedFileInTheWayIsSavedOrAskedAbout(t *testing.T) {
	for _, line := range untrackedLines {
		untrackedRow(t, line, untrackedInTheWay)
	}
}

// A branch named like a file or a folder is still the branch. The check took any
// first operand that exists as a path, so a branch "docs" beside docs/ ran with no
// copy of what it overwrote.
func TestBranchNamedLikeAFileOrFolderIsStillTheCommit(t *testing.T) {
	lines := []string{
		"git checkout -q -f other",
		"git checkout -q -f other --",
		"git checkout -q other -- .",
		"git checkout -q other -- gone.txt",
		"git checkout -q other -- deep",
		"git switch -q -f other",
		"git switch -q -f other --",
	}
	for _, mk := range []func(dir string){
		func(dir string) { put(t, filepath.Join(dir, "other", "f"), "n") }, // a folder named other
		func(dir string) { put(t, filepath.Join(dir, "other"), "n") },      // a file named other
	} {
		for _, line := range lines {
			untrackedRow(t, line, func(t *testing.T) (string, string) {
				dir, parent := untrackedInTheWay(t)
				mk(dir)
				return dir, parent
			})
		}
	}
}

// An untracked file where the commit has a folder: git replaces it with the folder.
// Undo cannot write a file where that folder now is, so the line is not resolved
// and the person is told undo will not bring the file back.
func TestFileWhereTheCommitHasAFolderIsNotPromisedBack(t *testing.T) {
	for _, line := range []string{
		"git checkout -q -f other",
		"git switch -q -f other",
		"git checkout -q other -- .",
		"git checkout -q other -- deep",
		"git restore -q -s other .",
		"git restore -q -s other deep",
		"git checkout -q -f --detach other",
		"git restore -q -SW -s other .",
	} {
		untrackedRow(t, line, func(t *testing.T) (string, string) {
			dir, parent := untrackedInTheWay(t)
			// the fixture's folder deep/ is gone, and a file stands in its place
			if err := os.RemoveAll(filepath.Join(dir, "deep")); err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(dir, "deep"), "precious")
			return dir, parent
		})
	}
}

// #467: git checkout and git switch without a force still overwrite an ignored
// file that the other branch tracks. Git refuses only for an untracked file that
// is not ignored. The fixture is #392's with the files git would refuse over
// taken away, so each line runs, and only ignored.log is in its way.
func ignoredInTheWay(t *testing.T) (dir, parent string) {
	t.Helper()
	dir, parent = untrackedInTheWay(t)
	for _, f := range []string{"gone.txt", "deep"} {
		if err := os.RemoveAll(filepath.Join(dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	return dir, parent
}

// ignoredRow runs the loop on line over ignoredInTheWay in each analysis mode and
// undoes the last journal entry. Moving between branches is not undone by undo, so
// the whole folder is not compared; the ignored file the other branch overwrites
// must hold what it held, unless the person was told undo will not bring it back.
func ignoredRow(t *testing.T, line string) {
	t.Helper()
	for _, mode := range []string{"strict", "capture"} {
		t.Run(mode+"/"+line, func(t *testing.T) {
			dir, _ := ignoredInTheWay(t)
			t.Setenv("SYNAPSE_ANALYSIS", mode)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { asked = true; return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				return
			}
			if got, err := os.ReadFile(filepath.Join(dir, "ignored.log")); err != nil || string(got) != "from other ignored.log" {
				t.Fatalf("the line did not overwrite ignored.log as the test needs: %q %v\n%s", got, err, errOut.String())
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
			got, err := os.ReadFile(filepath.Join(dir, "ignored.log"))
			if err != nil || string(got) != "mine ignored.log" {
				t.Errorf("asked=%v, not warned, and after undo ignored.log is %q (%v)\n%s", asked, got, err, errOut.String())
			}
		})
	}
}

func TestIgnoredFileInTheWayOfAnUnforcedSwitchIsSavedOrAskedAbout(t *testing.T) {
	for _, line := range []string{
		"git checkout -q other",
		"git switch -q other",
		"git switch -q -c nb other",
		"git checkout -q -b nb other",
		"git switch -q --detach other",
		"git checkout -q --detach other",
		"git checkout -q other~0",
		"git checkout -q $(git rev-parse other)",
		"git switch -q --create nb other",
		"git checkout -q -B nb other",
	} {
		ignoredRow(t, line)
	}
}
