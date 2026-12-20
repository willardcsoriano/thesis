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

// #314: the preview of git clean is made before the line runs, so a part ahead
// of it that changes what git ignores made it miss files. These run the loop
// with analysis strict and look at the folder. undone says the line must be
// restored without a warning; the others may be either restored or warned about.
var cleanAfterLines = []struct {
	line   string
	undone bool
	// byDefault leaves core.excludesFile unset, so git reads its default ignore
	// file; setting it replaces that one.
	byDefault bool
	// separate keeps the git directory beside the work tree, and linked puts
	// info/exclude behind a symlink.
	separate, linked bool
}{
	{line: "rm .gitignore; git clean -fdq"},
	{line: "rm .gitignore && git clean -fdq"},
	{line: "echo > .gitignore; git clean -fdq"},
	{line: "mv .gitignore gi.bak; git clean -fdq"},
	{line: "git rm -q --cached .gitignore; git clean -fdq"},
	{line: "mv important important.bak; git clean -fdq"},
	{line: "touch x; git clean -fdq"},
	{line: "echo important >> .gitignore; git clean -fdqx"},
	{line: "git config core.excludesFile /dev/null; git clean -fdq"},
	{line: "git reset -q; git clean -fdq"},
	{line: "find . -name .gitignore -delete; git clean -fdq"},
	{line: "echo .gitignore | xargs rm; git clean -fdq"},
	{line: "sh -c 'rm .gitignore'; git clean -fdq"},
	{line: "rm .git/info/exclude; git clean -fdq"},
	{line: "rm ../excludes; git clean -fdq"},
	{line: "rm ../excl*; git clean -fdq"},
	{line: "rm ~/.config/git/ignore; git clean -fdq", byDefault: true},
	{line: "rm ~/.gitconfig; git clean -fdq"},
	{line: "HOME=/nonexistent git clean -fdq"},
	{line: "export XDG_CONFIG_HOME=/nonexistent; git clean -fdq", byDefault: true},
	{line: "for i in 1 2; do git clean -fdq; rm -f .gitignore; done"},
	{line: "git clean -fdq; rm .gitignore; git clean -fdq"},
	{line: "rm .gitignore | git clean -fdq"},
	{line: "git clean -fdq | rm .gitignore"},
	// The change comes before the pipeline: the stages run together, but after it.
	{line: "echo > .gitignore; git clean -fdq | cat"},
	{line: "rm .gitignore; git clean -fdq | cat"},
	{line: "git config core.excludesFile /dev/null; git clean -fdq | cat"},
	// The four shapes the review of #327 found (a loop condition, a removal or a
	// clean running beside, a git directory or exclude file that is not under .git).
	{line: "while git clean -fdq && [ -e .gitignore ]; do rm .gitignore; done"},
	{line: "(sleep 1; git clean -fdq) | find .gitignore -delete"},
	{line: ": <(sleep 1; git clean -fdq); rm .gitignore; sleep 2"},
	{line: ": >(sleep 1; git clean -fdq); rm .gitignore; sleep 2"},
	{line: "coproc { sleep 1; git clean -fdq; }; rm .gitignore; sleep 2"},
	{line: "rm ../sg/index; git clean -fdq", separate: true},
	{line: "rm ../sg/info/exclude; git clean -fdq", separate: true},
	{line: "rm ../excludes.d/exclude; git clean -fdq", linked: true},
	{line: "trap 'rm -f .gitignore' DEBUG; git clean -fdq"},
	{line: "sleep 1 & git clean -fdq"},
	// Now more than the preview can be trusted for.
	{line: "rm important; git clean -fdq"},
	{line: "rm ignored; git clean -fdq"},
	{line: "git status; git clean -fdq", undone: true},
	{line: "git clean -n; git clean -fdq", undone: true},
	{line: "cd sub && git clean -fdq", undone: true},
	{line: "ls >/dev/null && cat .gitignore 2>/dev/null; git clean -fdq", undone: true},
	{line: "git clean -fdq | cat"},
	{line: "git clean -fdq > /dev/null 2>&1", undone: true},
	{line: "echo cleaning 2>/dev/null; git clean -fdq", undone: true},
}

func TestGitCleanAfterAChangeIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, c := range cleanAfterLines {
		t.Run(c.line, func(t *testing.T) {
			dir, parent := cleanRepo(t)
			home := os.Getenv("HOME")
			// HermeticGit points git's global file at nothing; this test needs
			// git to read the one under this HOME, and the default ignore file.
			t.Setenv("GIT_CONFIG_GLOBAL", "")
			os.Unsetenv("GIT_CONFIG_GLOBAL")
			t.Setenv("XDG_CONFIG_HOME", "")
			// Each way of ignoring a file, so that losing it shows.
			put(t, filepath.Join(dir, ".gitignore"), "*.log\nignored\n")
			put(t, filepath.Join(dir, ".git", "info", "exclude"), "by-info\n")
			outside := "by-excludes"
			if c.byDefault {
				outside = "by-default"
				put(t, filepath.Join(home, ".config", "git", "ignore"), outside+"\n")
			} else {
				put(t, filepath.Join(home, ".gitconfig"), "[core]\n\texcludesFile = "+filepath.Join(parent, "excludes")+"\n")
				put(t, filepath.Join(parent, "excludes"), outside+"\n")
			}
			runGit(t, dir, "commit", "-q", "-am", "ignore")
			if c.separate {
				runGit(t, dir, "init", "-q", "--separate-git-dir", filepath.Join(parent, "sg"))
			}
			if c.linked {
				exclude := filepath.Join(dir, ".git", "info", "exclude")
				moved := filepath.Join(parent, "excludes.d", "exclude")
				put(t, moved, "by-info\n")
				if err := os.Remove(exclude); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(moved, exclude); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range []string{"ignored", "by-info", outside} {
				put(t, filepath.Join(dir, name), "content of "+name)
				runGit(t, dir, "check-ignore", "-q", name) // or the case shows nothing
			}
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			before := takeTree(t, parent)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{c.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				if c.undone {
					t.Errorf("warned, want the line undone:\n%s", errOut.String())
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
				if !strings.Contains(p, "work/.git/") && !strings.HasSuffix(p, "work/.git") {
					lost = append(lost, p)
				}
			}
			if len(lost) != 0 {
				t.Errorf("not warned, and after undo the folder differs: %q\n%s", lost, errOut.String())
			}
		})
	}
}
