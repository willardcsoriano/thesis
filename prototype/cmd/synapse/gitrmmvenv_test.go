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

// #482: git rm and git mv are judged against the repository around the folder. When the
// environment names another one (GIT_DIR, GIT_WORK_TREE) they ran unasked, so a file with
// uncommitted edits in the other repository was removed or overwritten with nothing saved.
// Each line below runs in a folder with a repository of its own at the top and another
// one level down, and both hold keep.txt with a local edit.
var gitRmMvEnvLines = []struct {
	line   string
	in     string // folder to run in: "" is the top, "r2" the repository one level down
	undone bool   // nothing to lose, so no warning is wanted
}{
	{line: "GIT_DIR=r2/.git GIT_WORK_TREE=r2 git rm -q -f keep.txt"},
	{line: "export GIT_DIR=r2/.git GIT_WORK_TREE=r2; git rm -q -f keep.txt"},
	{line: "env GIT_DIR=r2/.git GIT_WORK_TREE=r2 git rm -q -f keep.txt"},
	{line: "GIT_DIR=r2/.git GIT_WORK_TREE=r2 git mv -f keep.txt untracked.txt"},
	{line: "export GIT_DIR=r2/.git GIT_WORK_TREE=r2; git mv -f keep.txt untracked.txt"},
	{line: "GIT_DIR=r2/.git GIT_WORK_TREE=r2 git mv -f -q keep.txt untracked.txt"},
	// From the repository one level down, naming the one at the top.
	{line: "GIT_DIR=../.git GIT_WORK_TREE=.. git rm -q -f keep.txt", in: "r2"},
	{line: "GIT_DIR=../.git GIT_WORK_TREE=.. git mv -f keep.txt untracked.txt", in: "r2"},
	// With no variable set, the repository around the folder is the one used and the
	// edit is saved, so no warning is wanted.
	{line: "git rm -q -f keep.txt", undone: true},
	{line: "git mv -f keep.txt untracked.txt", undone: true},
	{line: "git rm -q -f keep.txt", in: "r2", undone: true},
}

// gitRmMvEnvFolder makes a repository at the top and one at r2, each with a committed
// keep.txt that has since been edited and an untracked untracked.txt.
func gitRmMvEnvFolder(t *testing.T, in string) (dir, parent string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	parent = t.TempDir()
	for _, repo := range []string{filepath.Join(parent, "top"), filepath.Join(parent, "top", "r2")} {
		put(t, filepath.Join(repo, "keep.txt"), "base")
		runGit(t, repo, "init", "-q")
		runGit(t, repo, "config", "user.email", "t@t")
		runGit(t, repo, "config", "user.name", "t")
		runGit(t, repo, "add", "keep.txt")
		runGit(t, repo, "commit", "-q", "-m", "one")
		put(t, filepath.Join(repo, "keep.txt"), "precious in "+filepath.Base(repo))
		put(t, filepath.Join(repo, "untracked.txt"), "new in "+filepath.Base(repo))
	}
	dir = filepath.Join(parent, "top", in)
	t.Chdir(dir)
	return dir, parent
}

func TestGitRmAndMvInARepositoryNamedByTheEnvironmentAreUndoneOrSaidNotToBe(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, c := range gitRmMvEnvLines {
			t.Run(mode+"/"+c.in+"/"+c.line, func(t *testing.T) {
				_, parent := gitRmMvEnvFolder(t, c.in)
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				before := takeTree(t, parent)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{c.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
				if told := errOut.String(); strings.Contains(told, "undo will NOT") || strings.Contains(told, "Undo cannot take this back") {
					if c.undone {
						t.Errorf("warned, want the line undone:\n%s", told)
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
					if !strings.Contains("/"+p+"/", "/.git/") {
						lost = append(lost, p)
					}
				}
				if len(lost) != 0 {
					t.Errorf("not warned, and after undo the folder differs: %q\n%s", lost, errOut.String())
				}
			})
		}
	}
}
