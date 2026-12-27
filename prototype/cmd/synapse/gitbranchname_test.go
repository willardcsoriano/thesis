package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #414: the undo of a branch create must delete the branch the line made, never the
// start point it names. The name is read as git reads it, wherever the start point
// and the option are written; when it cannot be told apart the line asks and records
// no deletion. Each line is run through the loop in strict and capture mode, undone,
// and the branch dev (which has a commit of its own) is checked afterwards.
func TestUndoOfABranchCreateNeverDeletesTheStartPoint(t *testing.T) {
	for _, c := range []struct {
		line  string
		clear bool // the name is known, so undo removes nb and the list is as before
	}{
		{"git checkout -q dev -b nb", true},
		{"git checkout -q -b nb dev", true},
		{"git switch -q --create nb dev", true},
		{"git switch -q dev --create nb", true},
		{"git switch -q dev -c nb", true},
		{"git switch -q -qc nb dev", true},
		{"git switch -q -t -c nb dev", true},
		// A name given in the option itself is not read, so the line asks and
		// records nothing (#466): dev must survive.
		{"git checkout -q -bnb dev", false},
		{"git checkout -q dev -bnb", false},
		{"git switch -q --create=nb dev", false},
		{"git switch -q dev --create=nb", false},
		{"git switch -q -cnb dev", false},
		{"git switch -q dev -cnb", false},
		{"git switch -q --crea=nb dev", false},
		// An abbreviation git cannot resolve, or one that turns the option off:
		// the name cannot be told apart, so dev must still survive.
		{"git switch -q --c=nb dev", false},
		{"git switch -q --create=nb --no-create dev", false},
	} {
		for _, mode := range []string{"strict", "capture"} {
			t.Run(mode+"/"+c.line, func(t *testing.T) {
				dir := branchRepo(t)
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				before := gitOut(t, dir, "branch", "--format=%(refname:short) %(objectname)")
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{c.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "branch", func(string) bool { return true }, &out, &errOut, journal)
				if c.clear && !strings.Contains(gitOut(t, dir, "branch", "--list", "nb"), "nb") {
					t.Fatalf("the line did not create nb:\n%s", errOut.String())
				}
				if entry, ok, err := undo.PeekLastJournal(journal); err != nil {
					t.Fatal(err)
				} else if ok {
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
				}
				after := gitOut(t, dir, "branch", "--format=%(refname:short) %(objectname)")
				var devBefore, devAfter string
				for _, l := range strings.Split(before, "\n") {
					if strings.HasPrefix(l, "dev ") {
						devBefore = l
					}
				}
				for _, l := range strings.Split(after, "\n") {
					if strings.HasPrefix(l, "dev ") {
						devAfter = l
					}
				}
				if devBefore == "" || devAfter != devBefore {
					t.Errorf("dev was lost or moved by the undo: before %q, after %q\nbranches after:\n%s\n%s", devBefore, devAfter, after, errOut.String())
				}
				if c.clear && after != before {
					t.Errorf("after undo the branches differ:\nbefore:\n%s\nafter:\n%s\n%s", before, after, errOut.String())
				}
			})
		}
	}
}

// A create of a name that is already a branch fails in git and changes nothing, so
// its undo must change nothing too: the journal must not hold a deletion of nb, whose
// own commit would be lost with it (#409, and the abbreviated spellings of #414).
func TestUndoOfACreateOfAnExistingBranchKeepsIt(t *testing.T) {
	for _, line := range []string{
		"git checkout -q -b nb dev",
		"git switch -q -c nb dev",
		"git switch -q --create nb dev",
		"git switch -q --crea=nb dev",
		"git switch -q --cr=nb dev",
		"git switch -q --cre nb dev",
		"git switch -q --crea nb dev",
		"git switch -q dev --crea=nb",
	} {
		for _, mode := range []string{"strict", "capture"} {
			t.Run(mode+"/"+line, func(t *testing.T) {
				dir := branchRepo(t)
				runGit(t, dir, "switch", "-q", "-c", "nb")
				put(t, filepath.Join(dir, "nbonly"), "only on nb\n")
				runGit(t, dir, "add", "-A")
				runGit(t, dir, "commit", "-qm", "nb's own commit")
				runGit(t, dir, "switch", "-q", "main")
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				before := gitOut(t, dir, "branch", "--format=%(refname:short) %(objectname)")
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "branch", func(string) bool { return true }, &out, &errOut, journal)
				if entry, ok, err := undo.PeekLastJournal(journal); err != nil {
					t.Fatal(err)
				} else if ok {
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
				}
				if after := gitOut(t, dir, "branch", "--format=%(refname:short) %(objectname)"); after != before {
					t.Errorf("the branches changed:\nbefore:\n%s\nafter:\n%s\n%s", before, after, errOut.String())
				}
			})
		}
	}
}

// branchRepo is a repository on main with a branch dev that holds a commit main
// lacks, and makes it the working directory.
func branchRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "config", "user.email", "t@t")
	runGit(t, dir, "config", "user.name", "t")
	put(t, filepath.Join(dir, "kept"), "kept\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "i")
	runGit(t, dir, "switch", "-q", "-c", "dev")
	put(t, filepath.Join(dir, "devonly"), "only on dev\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "dev's own commit")
	runGit(t, dir, "switch", "-q", "main")
	t.Chdir(dir)
	t.Setenv("HOME", t.TempDir())
	return dir
}

// A create named @{-1} is not a literal name: git expands it to the branch checked out
// before this one, at the create and again at the undo, so a journaled deletion of
// "@{-1}" would delete whatever branch that is by then, here dev (#423, review). The
// line must ask and record no deletion, so dev survives, in either mode.
func TestUndoOfACreateNamedByAReflogExpressionNeverDeletesAnotherBranch(t *testing.T) {
	for _, line := range []string{
		"git switch -q --create=@{-1}; git switch -q dev",
		"git switch -q --crea=@{-1}; git switch -q dev",
		"git switch -q -c@{-1}; git switch -q dev",
		"git checkout -q -b@{-1}; git checkout -q dev",
		"git checkout -q -b @{-1}; git checkout -q dev",
		"git switch -q -c @{-1}; git switch -q dev",
	} {
		for _, mode := range []string{"strict", "capture"} {
			t.Run(mode+"/"+line, func(t *testing.T) {
				dir := branchRepo(t)
				runGit(t, dir, "switch", "-q", "dev")
				runGit(t, dir, "switch", "-q", "-")
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				before := gitOut(t, dir, "branch", "--format=%(refname:short) %(objectname)")
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "branch", func(string) bool { return true }, &out, &errOut, journal)
				if entry, ok, err := undo.PeekLastJournal(journal); err != nil {
					t.Fatal(err)
				} else if ok {
					undo.Apply(entry)
				}
				after := gitOut(t, dir, "branch", "--format=%(refname:short) %(objectname)")
				if !strings.Contains(after, "dev ") {
					t.Errorf("dev was deleted by the undo:\nbefore:\n%s\nafter:\n%s\n%s", before, after, errOut.String())
				}
			})
		}
	}
}
