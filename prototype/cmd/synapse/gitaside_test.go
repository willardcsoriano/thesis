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
	"synapseos/internal/undo"
)

// #469: moving .git aside and then running git init made a new repository on the
// default branch. Undo could not put the old one back ("remove old.git: directory
// not empty"), left old.git behind and left HEAD on the default branch, although
// the history was still in .git. Each line runs in a repository whose commit is on
// a branch other than the default one. Either the person is told undo cannot take
// the line back, or undo leaves the folder as it was: .git with the same HEAD and
// refs, and nothing called old.git.
var gitAsideLines = []string{
	"mv .git old.git && git init -q",
	"mv .git old.git; git init -q",
	"mv .git old.git && git init -q && git add -A",
	"mv -T .git old.git && git init -q",
	"mv --no-clobber .git old.git && git init -q",
	"cp -a .git old.git && rm -rf .git && git init -q",
	"mv .git ../old.git && git init -q",
	// An abbreviated long option is expanded before the rules read the line, and
	// the guard has to see the line after that (the review of #442, where a merge
	// of main had dropped the guard and no test used these).
	"mv .git old.git && git init -q --initial-br main",
	"mv .git old.git && git init -q --temp /usr/share/git-core/templates",
	"mv .git old.git && git init -q --obj sha1",
	"mv .git old.git && git init -q --ref-f files",
}

// gitAsideFolder makes a repository whose commit is on the branch "other" and
// returns it with the HEAD and branch tips it starts with.
func gitAsideFolder(t *testing.T) (dir, head, refs string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir = filepath.Join(t.TempDir(), "work")
	put(t, filepath.Join(dir, "a.txt"), "committed a")
	runGit(t, dir, "init", "-q", "-b", "trunk")
	runGit(t, dir, "checkout", "-q", "-b", "other")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)
	head, refs = gitAsideState(t, dir)
	return dir, head, refs
}

// gitAsideState reads HEAD and every branch, tag and remote ref by git itself.
func gitAsideState(t *testing.T, dir string) (head, refs string) {
	t.Helper()
	read := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "error: " + err.Error() + " " + string(out)
		}
		return string(out)
	}
	return read("symbolic-ref", "HEAD"), read("for-each-ref")
}

func TestMovingGitAsideThenInitIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range gitAsideLines {
			t.Run(mode+"/"+line, func(t *testing.T) {
				dir, head, refs := gitAsideFolder(t)
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
				if told := errOut.String(); strings.Contains(told, "undo will NOT") || strings.Contains(told, "Undo cannot take this back") {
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
				for _, stray := range []string{"old.git", "../old.git"} {
					if _, err := os.Lstat(filepath.Join(dir, stray)); err == nil {
						t.Errorf("not warned, and after undo %s is still there\n%s", stray, errOut.String())
					}
				}
				gotHead, gotRefs := gitAsideState(t, dir)
				if gotHead != head || gotRefs != refs {
					t.Errorf("not warned, and after undo the repository differs:\nHEAD %q, want %q\nrefs %q, want %q\n%s", gotHead, head, gotRefs, refs, errOut.String())
				}
			})
		}
	}
}

// Moving .git aside without making a new repository is undone by moving it back,
// and is not warned about: the guard that the question above is asked only where
// undo could not do it.
func TestMovingGitAsideAloneIsUndone(t *testing.T) {
	for _, line := range []string{"mv .git old.git", "mv .git old.git && git --git-dir=old.git status -q"} {
		t.Run(line, func(t *testing.T) {
			dir, head, refs := gitAsideFolder(t)
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
			if told := errOut.String(); strings.Contains(told, "undo will NOT") || strings.Contains(told, "Undo cannot take this back") {
				t.Fatalf("warned, want the line undone:\n%s", told)
			}
			if _, err := os.Lstat(filepath.Join(dir, "old.git")); err != nil {
				t.Fatalf("the line did not move .git aside: %v", err)
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no undo entry: %v", err)
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			if _, err := os.Lstat(filepath.Join(dir, "old.git")); err == nil {
				t.Errorf("old.git is still there after undo")
			}
			if gotHead, gotRefs := gitAsideState(t, dir); gotHead != head || gotRefs != refs {
				t.Errorf("after undo HEAD %q refs %q, want %q %q", gotHead, gotRefs, head, refs)
			}
		})
	}
}
