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

// #464: shapes of git reset, checkout and restore that #404 left losing something
// after undo. Each case sets up its own state on top of rewindRepo, runs the line
// through the loop with analysis strict, undoes it, and compares the branch, git
// status, the files and the state files git keeps for a merge in progress. A line
// passes if it is restored exactly or asked about with the "undo will NOT" warning.
type gitShape struct {
	name  string
	setup func(t *testing.T, dir string)
	lines []string
}

// commitFile commits one file with a message.
func commitFile(t *testing.T, dir, name, body, msg string) {
	t.Helper()
	put(t, filepath.Join(dir, name), body)
	runGit(t, dir, "add", name)
	runGit(t, dir, "commit", "-q", "-m", msg)
}

var gitShapes = []gitShape{
	{
		// 1. -S is --staged, and --staged with --worktree rewrites the index too.
		name:  "staged short options",
		setup: func(t *testing.T, dir string) {},
		lines: []string{
			"git restore -S second.txt",
			"git restore -S .",
			"git restore -SW second.txt",
			"git restore --staged --worktree second.txt",
		},
	},
	{
		// 2. A file renamed away from a path: rename detection hides the new file at the old name.
		name: "renamed away and recreated",
		setup: func(t *testing.T, dir string) {
			runGit(t, dir, "checkout", "--", "gone.txt")
			runGit(t, dir, "mv", "gone.txt", "moved.txt")
			put(t, filepath.Join(dir, "gone.txt"), "precious\n")
		},
		lines: []string{
			"git checkout HEAD~1 -- .",
			"git checkout HEAD -- .",
			"git restore --source=HEAD~1 .",
		},
	},
	{
		// 3. Revisions that git resolves but the name^{type} check does not.
		name: "revisions by message, a tree path, and -",
		setup: func(t *testing.T, dir string) {
			// A branch that changes only clean.txt, so leaving it does not touch the dirty files.
			runGit(t, dir, "checkout", "-q", "-b", "other")
			commitFile(t, dir, "clean.txt", "other\n", "other")
			runGit(t, dir, "checkout", "-q", "-")
			commitFile(t, dir, "d/in.txt", "four\n", "four")
			commitFile(t, dir, "d/in.txt", "five\n", "five")
			put(t, filepath.Join(dir, "in.txt"), "mine\n")
		},
		lines: []string{
			"git reset --soft :/two",
			"git reset :/two",
			"git checkout HEAD~1:d -- in.txt",
			"git checkout :/two -- clean.txt",
			"git restore --source=:/two clean.txt",
			"git checkout - -- clean.txt",
		},
	},
	{
		// 4. git reset ends a merge in progress and removes the files that record it.
		name: "reset during a merge",
		setup: func(t *testing.T, dir string) {
			runGit(t, dir, "reset", "-q")
			runGit(t, dir, "checkout", "-q", "--", ".")
			runGit(t, dir, "checkout", "-q", "-b", "side", "HEAD~2")
			commitFile(t, dir, "side.txt", "side\n", "side")
			runGit(t, dir, "checkout", "-q", "-")
			runGit(t, dir, "merge", "--no-commit", "--no-ff", "-q", "side")
		},
		lines: []string{
			"git reset",
			"git reset --mixed HEAD",
			"git reset --hard",
			"git reset HEAD~1",
		},
	},
	{
		// 5. A path that is now a folder, or whose parent is now a file.
		name: "a file and a folder swap places",
		setup: func(t *testing.T, dir string) {
			commitFile(t, dir, "d/in.txt", "four\n", "four")
			if err := os.RemoveAll(filepath.Join(dir, "d")); err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(dir, "d"), "now a file\n")
			if err := os.Remove(filepath.Join(dir, "clean.txt")); err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(dir, "clean.txt", "inner.txt"), "untracked\n")
		},
		lines: []string{
			"git checkout HEAD~1 -- clean.txt",
			"git checkout HEAD -- d/in.txt",
			"git restore --source=HEAD d/in.txt",
		},
	},
	{
		// 6. git takes the last of --soft, --mixed and --hard.
		name: "the last reset mode wins",
		setup: func(t *testing.T, dir string) {
			// A reset to another commit rewrites the files that differ with the mode
			// git gives them, so the file starts out written by git, not by the fixture.
			if err := os.Remove(filepath.Join(dir, "clean.txt")); err != nil {
				t.Fatal(err)
			}
			runGit(t, dir, "checkout", "-q", "--", "clean.txt")
		},
		lines: []string{
			"git reset --soft --mixed HEAD~1",
			"git reset --mixed --soft HEAD~1",
			"git reset --hard --soft HEAD~1",
			"git reset --soft --hard HEAD~1",
		},
	},
}

// gitKept is what git keeps in the repository for a merge, a cherry-pick or a
// squash in progress, which `git status --porcelain` does not show.
func gitKept(dir string) string {
	var b strings.Builder
	for _, n := range []string{"MERGE_HEAD", "MERGE_MSG", "MERGE_MODE", "AUTO_MERGE", "SQUASH_MSG", "CHERRY_PICK_HEAD", "REVERT_HEAD"} {
		body, err := os.ReadFile(filepath.Join(dir, ".git", n))
		if err != nil {
			b.WriteString(n + ": absent\n")
			continue
		}
		b.WriteString(n + ":\n" + string(body))
	}
	return b.String()
}

func TestGitShapesAreUndoneOrSaidNotToBe(t *testing.T) {
	for _, shape := range gitShapes {
		for _, line := range shape.lines {
			t.Run(shape.name+"/"+strings.NewReplacer("&", "and", "|", "or", ";", "then").Replace(line), func(t *testing.T) {
				dir := rewindRepo(t)
				shape.setup(t, dir)
				t.Setenv("SYNAPSE_ANALYSIS", "strict")
				beforeState := gitState(t, dir) + gitKept(dir)
				before := takeTree(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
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
				if after := gitState(t, dir) + gitKept(dir); after != beforeState {
					t.Errorf("not warned, and after undo git shows something else\nbefore:\n%s\nafter:\n%s", beforeState, after)
				}
				var lost []string
				for _, p := range treesnap.Diff(before, takeTree(t, dir)) {
					if !strings.Contains(p, ".git/") && !strings.HasSuffix(p, ".git") {
						lost = append(lost, p)
					}
				}
				if len(lost) != 0 {
					t.Errorf("not warned, and after undo the files differ: %q\n%s", lost, errOut.String())
				}
			})
		}
	}
}
