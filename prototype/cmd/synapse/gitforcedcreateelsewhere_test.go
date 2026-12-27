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

// #483: a forced creation of a branch (checkout -f -b, -B, switch -f -c, -C) writes the
// starting point over the working tree, over files git does not track too. The preview
// is read from the repository around the folder, so where there is none yet (the line
// copies a .git in) or git is told to use another one (--git-dir, GIT_DIR), the line was
// let through with nothing saved. The folder has src/, a repository with keep.txt on its
// first branch and a branch "other" that adds gone.txt and deep/x, and at the top an
// untracked gone.txt and deep/x of the person's own.
var gitForcedCreateElsewhereLines = []struct {
	line   string
	undone bool // nothing to lose, so no warning is wanted
}{
	// No repository yet when the line is analysed.
	{line: "cp -a src/.git .git && git checkout -f -b nb other"},
	{line: "cp -a src/.git .git; git checkout -f -b nb other"},
	{line: "mv src/.git .git && git checkout -f -b nb other"},
	{line: "cp -a src/.git .git && git checkout -f -B nb other"},
	{line: "cp -a src/.git .git && git switch -f -c nb other"},
	{line: "cp -a src/.git .git && git switch -f -C nb other"},
	{line: "cp -a src/.git .git && git switch --force-create nb other --discard-changes"},
	// A repository named by an option.
	{line: "git --git-dir src/.git --work-tree . switch -f -c nb other"},
	{line: "git --git-dir=src/.git --work-tree=. checkout -f -b nb other"},
	{line: "git --git-dir=src/.git --work-tree=. checkout -f -B nb other"},
	// A repository named by the environment.
	{line: "GIT_DIR=src/.git GIT_WORK_TREE=. git checkout -f -b nb other"},
	{line: "export GIT_DIR=src/.git GIT_WORK_TREE=.; git switch -f -c nb other"},
	{line: "env GIT_DIR=src/.git GIT_WORK_TREE=. git checkout -f -b nb other"},
	// Where git refuses, or where nothing can be lost, no question is wanted.
	{line: "cp -a src/.git .git && git checkout -b nb other", undone: true},
	{line: "cp -a src/.git .git && git switch -c nb other", undone: true},
	{line: "git checkout -f -b nb other", undone: true},
}

func gitForcedCreateElsewhereFolder(t *testing.T) (dir string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir = t.TempDir()
	src := filepath.Join(dir, "src")
	put(t, filepath.Join(src, "keep.txt"), "kept")
	runGit(t, src, "init", "-q", "-b", "main")
	runGit(t, src, "config", "user.email", "t@t")
	runGit(t, src, "config", "user.name", "t")
	runGit(t, src, "add", ".")
	runGit(t, src, "commit", "-q", "-m", "one")
	runGit(t, src, "checkout", "-q", "-b", "other")
	put(t, filepath.Join(src, "gone.txt"), "from the branch")
	put(t, filepath.Join(src, "deep", "x"), "deep from the branch")
	runGit(t, src, "add", ".")
	runGit(t, src, "commit", "-q", "-m", "two")
	runGit(t, src, "checkout", "-q", "main")
	put(t, filepath.Join(dir, "gone.txt"), "mine, not in any repository")
	put(t, filepath.Join(dir, "deep", "x"), "my deep file")
	t.Chdir(dir)
	return dir
}

func TestForcedBranchCreateInARepositoryElsewhereIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, c := range gitForcedCreateElsewhereLines {
			t.Run(mode+"/"+c.line, func(t *testing.T) {
				dir := gitForcedCreateElsewhereFolder(t)
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				before := takeTree(t, dir)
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
				for _, p := range treesnap.Diff(before, takeTree(t, dir)) {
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
