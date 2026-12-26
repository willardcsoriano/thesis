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
	// A forced branch creation writes the start point's files like a forced switch.
	"git checkout -q -f -b nb other",
	"git switch -q -f -c nb other",
	"git checkout -q -fb nb other",
	"git checkout -q -f -B nb other",
	"git switch -q -f -C nb other",
	"git switch -q --force --create nb other",
	"git switch -q -f --create=nb other",
	"git checkout -q -f -bnb other",
}

func TestUntrackedFileInTheWayIsSavedOrAskedAbout(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range untrackedLines {
			t.Run(mode+"/"+line, func(t *testing.T) {
				dir, parent := untrackedInTheWay(t)
				_ = dir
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
}
