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

// #459: git checkout -m <commit> (and --merge, and switch -m) carries a local edit
// into the target with a three-way merge, so it rewrites a dirty tracked file that
// the switch changes. It was read as a plain switch, which overwrites nothing, and
// ran unasked with the edit saved nowhere. The repository has two commits in which
// kept.txt differs, and kept.txt is edited locally.
var checkoutMergeLines = []struct {
	line   string
	undone bool // nothing to lose, so no warning is wanted
}{
	{line: "git checkout -q -m HEAD~1"},
	{line: "git checkout -q --merge HEAD~1"},
	{line: "git checkout -qm HEAD~1"},
	{line: "git checkout -m HEAD~1 -q"},
	{line: "git -C . checkout -q -m HEAD~1"},
	{line: "git switch -q -m --detach HEAD~1"},
	{line: "git switch -q --merge --detach HEAD~1"},
	// --conflict=<style> is --merge to git, given in any form (#470).
	{line: "git checkout -q --conflict diff3 mod"},
	{line: "git checkout -q --conflict=diff3 mod"},
	{line: "git checkout -q --conflict merge mod"},
	{line: "git checkout -q --conflict=zdiff3 mod"},
	{line: "git checkout -q --confl diff3 mod"},
	{line: "git checkout -q --conf=merge mod"},
	{line: "git checkout -q mod --conflict diff3"},
	{line: "git checkout -q --conflict diff3 mod --"},
	{line: "git checkout -q --conflict diff3 --detach mod"},
	{line: "git -C . checkout -q --conflict diff3 mod"},
	{line: "git checkout -q --conflict diff3 mod && ls"},
	{line: "git switch -q --conflict diff3 mod"},
	{line: "git switch -q --conflict=merge mod"},
	{line: "git switch -q --confl diff3 mod"},
	{line: "git switch -q mod --conflict=diff3"},
	{line: "git checkout -q --conflict diff3 -b nb mod"},
	{line: "git checkout -q -b nb --conflict diff3 mod"},
	{line: "git checkout -q --conflict=diff3 -b nb mod"},
	{line: "git switch -q --conflict diff3 -c nb mod"},
	{line: "git switch -q --conflict=diff3 -c nb mod"},
	{line: "git checkout -q -m -b nb mod"},
	{line: "git checkout -q mod --merge"},
	// A switch with no -m refuses to carry the edit, so nothing is lost either way.
	{line: "git checkout -q HEAD~1", undone: true},
	{line: "git checkout -q -m master", undone: true}, // already there: nothing changes
	{line: "git status -s; git checkout -q -m HEAD", undone: true},
}

func checkoutMergeRepo(t *testing.T) (dir, parent string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	parent = t.TempDir()
	dir = filepath.Join(parent, "work")
	put(t, filepath.Join(dir, "kept.txt"), "first\nline two\nline three\n")
	put(t, filepath.Join(dir, "other.txt"), "other\n")
	runGit(t, dir, "init", "-q", "-b", "master")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "first")
	put(t, filepath.Join(dir, "kept.txt"), "second\nline two\nline three\n")
	runGit(t, dir, "commit", "-q", "-a", "-m", "second")
	runGit(t, dir, "branch", "mod", "HEAD~1")
	put(t, filepath.Join(dir, "kept.txt"), "second\nline two\nmy local edit\n")
	t.Chdir(dir)
	return dir, parent
}

func TestCheckoutMergeKeepsALocalEditOrSaysItCannot(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, c := range checkoutMergeLines {
			t.Run(mode+"/"+c.line, func(t *testing.T) {
				_, parent := checkoutMergeRepo(t)
				keptOrWarned(t, parent, mode, c.line, c.undone)
			})
		}
	}
}

// git reads "-" as the previous branch only as the first operand of a checkout or
// a switch. Anywhere else, and anywhere in a restore, it is a file of that name,
// and a local edit in it is written over like any other (#470).
func TestCheckoutOfAFileNamedDashKeepsItsEdit(t *testing.T) {
	lines := []string{
		"git checkout -q mod -",
		"git checkout -q HEAD -",
		"git checkout -q HEAD kept.txt -",
		"git checkout -q -f mod -",
		"git checkout -q kept.txt -",
		"git checkout -q -- -",
		"git restore -q -",
		"git restore -q kept.txt -",
		"git restore -q --source=mod -",
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(mode+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				parent := t.TempDir()
				dir := filepath.Join(parent, "work")
				put(t, filepath.Join(dir, "-"), "first\n")
				put(t, filepath.Join(dir, "kept.txt"), "first\n")
				runGit(t, dir, "init", "-q", "-b", "master")
				runGit(t, dir, "add", ".")
				runGit(t, dir, "commit", "-q", "-m", "first")
				put(t, filepath.Join(dir, "-"), "second\n")
				runGit(t, dir, "commit", "-q", "-a", "-m", "second")
				runGit(t, dir, "branch", "mod", "HEAD~1")
				put(t, filepath.Join(dir, "-"), "my local edit\n")
				t.Chdir(dir)
				keptOrWarned(t, parent, mode, line, false)
			})
		}
	}
}

// keptOrWarned runs line, approving it, and requires that the line either warned
// that undo will not take it back or that undo leaves the folder as it was. undone
// says there is nothing to lose, so a warning is itself wrong.
func keptOrWarned(t *testing.T, parent, mode, line string, undone bool) {
	t.Helper()
	t.Setenv("SYNAPSE_ANALYSIS", mode)
	before := takeTree(t, parent)
	journal := filepath.Join(t.TempDir(), "undo.log")
	server := scriptedOllamaServer(t, []string{line, "DONE"})
	defer server.Close()
	var out, errOut bytes.Buffer
	runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
	if strings.Contains(out.String(), "not run:") {
		t.Fatalf("the line did not run:\n%s", out.String())
	}
	if told := errOut.String(); strings.Contains(told, "undo will NOT") || strings.Contains(told, "Undo cannot take this back") {
		if undone {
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
}
