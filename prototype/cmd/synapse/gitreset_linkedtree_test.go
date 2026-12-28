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

// #402's last review: a git reset --hard that names another repository (here a
// second working tree of the session's own repository, reached through a link)
// recorded that repository's commit, and undo ran `git reset --hard <that
// commit>` in the session folder, so it discarded the session folder's own
// uncommitted work and could move its branch. Undo must leave the session
// folder alone, and the line must either be restored in the folder it changed
// or say that undo cannot do it.
var gitLinkedTreeLines = []string{
	"git -C L/.. reset -q --hard",
	"git -C L reset -q --hard",
	"git -C other reset -q --hard",
}

func TestResetInALinkedWorkingTreeNeverTouchesTheSessionsOwn(t *testing.T) {
	for _, line := range gitLinkedTreeLines {
		for _, ahead := range []bool{false, true} {
			name := line
			if ahead {
				name += " (other one commit ahead)"
			}
			t.Run(name, func(t *testing.T) {
				if _, err := exec.LookPath("git"); err != nil {
					t.Skip("git not available in this environment")
				}
				t.Setenv("HOME", t.TempDir())
				dir := t.TempDir()
				runGit(t, dir, "init", "-q", "-b", "main")
				put(t, filepath.Join(dir, "kept"), "k")
				runGit(t, dir, "add", "kept")
				runGit(t, dir, "commit", "-q", "-m", "c1")
				runGit(t, dir, "worktree", "add", "-q", "-b", "side", "other")
				if ahead {
					put(t, filepath.Join(dir, "other", "extra"), "x")
					runGit(t, filepath.Join(dir, "other"), "add", "extra")
					runGit(t, filepath.Join(dir, "other"), "commit", "-q", "-m", "c2")
				}
				if err := os.MkdirAll(filepath.Join(dir, "other", "sub"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join("other", "sub"), filepath.Join(dir, "L")); err != nil {
					t.Fatal(err)
				}
				// Uncommitted work in the session's own repository, and in the other one.
				put(t, filepath.Join(dir, "kept"), "mine")
				put(t, filepath.Join(dir, "other", "keep2"), "other mine")
				runGit(t, filepath.Join(dir, "other"), "add", "keep2")
				t.Chdir(dir)

				t.Setenv("SYNAPSE_ANALYSIS", "strict")
				before := takeTree(t, dir)
				mainHead := linkedTreeGitOut(t, dir, "rev-parse", "main")
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
				if got := string(linkedTreeRead(t, filepath.Join(dir, "kept"))); got != "mine" {
					t.Fatalf("the line itself changed the session folder's file to %q", got)
				}
				warned := strings.Contains(errOut.String(), "undo will NOT")
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil {
					t.Fatal(err)
				}
				if ok {
					undo.Apply(entry)
				}
				if got := string(linkedTreeRead(t, filepath.Join(dir, "kept"))); got != "mine" {
					t.Errorf("undo changed the session folder's own uncommitted file to %q", got)
				}
				if got := linkedTreeGitOut(t, dir, "rev-parse", "main"); got != mainHead {
					t.Errorf("undo moved the session folder's branch: %s, was %s", got, mainHead)
				}
				if !warned {
					var lost []string
					for _, p := range treesnap.Diff(before, takeTree(t, dir)) {
						if !strings.Contains(p, ".git/") && !strings.HasSuffix(p, ".git") {
							lost = append(lost, p)
						}
					}
					if len(lost) != 0 {
						t.Errorf("not warned, and after undo the folder differs: %q\n%s", lost, errOut.String())
					}
				}
			})
		}
	}
}

func linkedTreeGitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func linkedTreeRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
