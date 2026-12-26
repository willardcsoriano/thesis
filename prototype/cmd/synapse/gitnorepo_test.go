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

// #393: the preview of git reset --hard, checkout, restore, switch and stash is read
// from the repository found when the line is analysed. Where there is none yet
// (the line copies a .git in, or runs git init) or git is pointed at one elsewhere
// by --git-dir, --work-tree or GIT_DIR, the command was let through with nothing
// saved. Each line below runs in a folder with no repository, beside one that has
// a commit holding a.txt, and the folder's own a.txt is a local edit.
var noRepoLines = []struct {
	line   string
	undone bool // nothing to lose, so no warning is wanted
}{
	// No repository yet when the line is analysed.
	{line: "cp -a ../src/.git .git && git reset -q --hard"},
	{line: "cp -a ../src/.git .git && git checkout -q -f"},
	{line: "cp -a ../src/.git .git && git checkout -q -f HEAD"},
	{line: "cp -a ../src/.git .git && git restore -q ."},
	{line: "cp -a ../src/.git .git && git restore -q --source=HEAD --staged --worktree ."},
	{line: "cp -a ../src/.git .git && git switch -q -f --detach"},
	{line: "cp -a ../src/.git .git && git stash -q"},
	{line: "git init -q && git fetch -q ../src && git reset -q --hard FETCH_HEAD"},
	// A repository set by an option.
	{line: "git --git-dir=../src/.git --work-tree=. reset -q --hard"},
	{line: "git --git-dir ../src/.git --work-tree . reset -q --hard"},
	{line: "git --git-dir=../src/.git --work-tree=. checkout -q -f"},
	{line: "git --git-dir=../src/.git --work-tree=. restore -q ."},
	{line: "git --git-dir=../src/.git --work-tree=. stash -q"},
	{line: "git --work-tree=. --git-dir=../src/.git reset -q --hard"},
	{line: "git -C . --git-dir=../src/.git --work-tree=. reset -q --hard"},
	{line: "git -c core.worktree=. --git-dir=../src/.git reset -q --hard"},
	// A repository set by the environment.
	{line: "GIT_DIR=../src/.git GIT_WORK_TREE=. git reset -q --hard"},
	{line: "export GIT_DIR=../src/.git GIT_WORK_TREE=.; git reset -q --hard"},
	{line: "env GIT_DIR=../src/.git GIT_WORK_TREE=. git checkout -q -f"},
	// Where nothing can be lost, no question is wanted: git finds no repository.
	{line: "git reset -q --hard", undone: true},
	{line: "git checkout -q -f", undone: true},
	{line: "git stash -q", undone: true},
	{line: "git status; git restore -q .", undone: true},
}

// noRepoFolder makes ../src, a repository whose commit holds a.txt, and the folder
// to run in, which has no repository and holds a local a.txt and b.txt.
func noRepoFolder(t *testing.T) (dir, parent string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	parent = t.TempDir()
	src := filepath.Join(parent, "src")
	put(t, filepath.Join(src, "a.txt"), "committed a")
	runGit(t, src, "init", "-q")
	runGit(t, src, "add", ".")
	runGit(t, src, "commit", "-q", "-m", "init")
	dir = filepath.Join(parent, "work")
	put(t, filepath.Join(dir, "a.txt"), "my local edit of a")
	put(t, filepath.Join(dir, "b.txt"), "my b")
	t.Chdir(dir)
	return dir, parent
}

func TestGitWithNoRepositoryYetOrAnotherOneIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, c := range noRepoLines {
			t.Run(mode+"/"+c.line, func(t *testing.T) {
				_, parent := noRepoFolder(t)
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				before := takeTree(t, parent)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{c.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
				// Either undo puts the folder back, or the person was told it cannot,
				// in the warning or in the question the line was asked with.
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
