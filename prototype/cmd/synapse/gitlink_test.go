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

// #335: two ways a git command that overwrites tracked changes was missed. One
// is a folder reached through a symlink, where the repository is not among its
// lexical parents; the other is a pathspec given without "--" that names no file
// that exists (a glob, ":/"), which the analysis took for a branch. These run
// the loop with analysis strict and look at the folder after undo, as
// gitreset_after_test.go does. Every line here is one the analysis can read, so
// each must be restored without a warning.
//
// In the lines, P stands for the folder that holds the repository: "work" is the
// repository, "L" links to work/sub from outside it, "work/o" links to the other
// repository "other" from inside it.
var gitLinkLines = []string{
	// A link from outside the repository to a folder inside it.
	"cd P/L && git checkout -q -f",
	"cd P/L && git reset -q --hard",
	"cd P/L && git checkout -q -f HEAD",
	"cd P/L && git restore -q --source=HEAD --staged --worktree .",
	"cd P/L && git checkout -q -- a",
	"cd P/L && git stash -q",
	"git -C P/L checkout -q -f",
	"git -C P/L reset -q --hard",
	"git -C P/L stash -q",
	// A ".." after a link is read from where the link leads, so it names the top.
	"git -C P/L/.. checkout -q -f",
	"git -C P/L/.. reset -q --hard",
	"git -C P/L/.. stash -q",
	"git -C P/L/../sub checkout -q -f",
	// git clean reads the same folder, and what it removes is untracked, so only a
	// capture brings it back (#402's second review).
	"git -C P/L/.. clean -q -f",
	"git -C P/L/.. clean -q -fd",
	"git -C P/L/.. clean -q -ffdx",
	"git -C P/L clean -q -f",
	// The pathspec is read from the folder the link leads to, and names the top.
	"cd P/L && git checkout -q :/",
	"cd P/L && git checkout -q -- :/",
	// A link inside this repository to another one: the other one is what changes.
	"cd P/work/o && git reset -q --hard",
	"cd P/work/o && git checkout -q -f",
	"git -C P/work/o stash -q",
	// A pathspec without "--" that names no file that exists.
	"git checkout -q ':/'",
	"git checkout -q '*'",
	"git checkout -q 'k*'",
	"git checkout -q 'ke[p]t'",
	"git checkout -q 'sub/*'",
	"git checkout -q ':(top)kept'",
	"git checkout -q ':!sub'",
	"git checkout -q HEAD 'k*'",
	"git checkout -q HEAD ':/'",
	"cd sub && git checkout -q ':/'",
	"git restore -q ':/'",
	"git restore -q 'k*'",
}

func TestGitThroughALinkOrAPathspecIsUndone(t *testing.T) {
	for _, line := range gitLinkLines {
		t.Run(line, func(t *testing.T) {
			dir, parent := cleanRepo(t)
			put(t, filepath.Join(dir, "kept"), "changed kept")
			put(t, filepath.Join(dir, "sub", "a"), "changed a")
			// Untracked files, which only git clean touches.
			put(t, filepath.Join(dir, "u"), "untracked")
			put(t, filepath.Join(dir, "sub", "b"), "untracked in sub")
			// The second repository, with a tracked change of its own.
			other := filepath.Join(parent, "other")
			put(t, filepath.Join(other, "o1"), "o1")
			runGit(t, other, "init", "-q")
			runGit(t, other, "add", ".")
			runGit(t, other, "commit", "-q", "-m", "init")
			put(t, filepath.Join(other, "o1"), "changed o1")
			for link, to := range map[string]string{
				filepath.Join(parent, "L"):        filepath.Join(dir, "sub"),
				filepath.Join(dir, "o"):           other,
				filepath.Join(parent, "other-up"): "work",
			} {
				if err := os.Symlink(to, link); err != nil {
					t.Fatal(err)
				}
			}
			line := strings.ReplaceAll(line, "P/", parent+"/")
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			before := takeTree(t, parent)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				t.Errorf("warned, want the line undone:\n%s", errOut.String())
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
				if !strings.Contains(p, ".git/") && !strings.HasSuffix(p, ".git") {
					lost = append(lost, p)
				}
			}
			if len(lost) != 0 {
				t.Errorf("not warned, and after undo the folder differs: %q\n%s", lost, errOut.String())
			}
		})
	}
}
