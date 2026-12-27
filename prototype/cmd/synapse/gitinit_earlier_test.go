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

// repoOnMaster makes dir a repository on master with two commits, the shape the
// review of #417 reproduced the loss on.
func repoOnMaster(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-q", "-b", "master")
	put(t, filepath.Join(dir, "a"), "one\n")
	runGit(t, dir, "add", "a")
	runGit(t, dir, "commit", "-qm", "one")
	put(t, filepath.Join(dir, "a"), "two\n")
	runGit(t, dir, "commit", "-qam", "two")
}

func gitLog(t *testing.T, dir string) string {
	t.Helper()
	c := exec.Command("git", "log", "--oneline", "--all")
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		return "ERR " + err.Error()
	}
	return string(out)
}

// #417 review: a line that takes the folder's repository away and then runs git init
// must not leave an undo that deletes the repository it brings back. The safe
// outcomes are a warning that undo will not cover the line, or an undo that puts
// the folder back exactly, history included. Losing history silently is the failure.
func TestGitInitAfterTheRepositoryWasTakenAwayDoesNotLoseItOnUndo(t *testing.T) {
	for _, tc := range []struct{ name, line string }{
		{"rm then init with another branch", "rm -rf .git && git init -b main"},
		{"relative spellings", "cd . && rm -rf ./.git && git init"},
		{"find delete", "find .git -delete && git init -b main"},
		{"mv aside", "mv .git old.git && git init"},
		{"staged blob in the new one", "rm -rf .git && git init -b main && echo x > staged && git add staged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			dir := t.TempDir()
			repoOnMaster(t, dir)
			t.Chdir(dir)
			before := takeTree(t, dir)
			logBefore := gitLog(t, dir)

			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{tc.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "remake the repository", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				return // told the person the undo does not cover this line: safe
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry and no warning: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Logf("undo errors: %v", errs)
			}
			if got := gitLog(t, dir); got != logBefore {
				t.Errorf("history after undo = %q, want %q", got, logBefore)
			}
			if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
				t.Errorf("after undo the folder differs from before: %q", d)
			}
		})
	}
}

// A link the line makes to a folder that already holds a repository: the init is a
// re-init, and undoing the line removes the link and leaves the repository alone.
func TestGitInitThroughALinkToARepositoryLeavesItOnUndo(t *testing.T) {
	for _, line := range []string{"ln -s dir_c C && git init C", "ln -s dir_c C && git -C C init"} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			dir := t.TempDir()
			repoOnMaster(t, filepath.Join(dir, "dir_c"))
			t.Chdir(dir)
			before := takeTree(t, dir)
			logBefore := gitLog(t, filepath.Join(dir, "dir_c"))

			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "link the repository", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				t.Fatalf("warned, want the line undone:\n%s", errOut.String())
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			if got := gitLog(t, filepath.Join(dir, "dir_c")); got != logBefore {
				t.Errorf("history after undo = %q, want %q", got, logBefore)
			}
			if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
				t.Errorf("after undo the folder differs from before: %q", d)
			}
		})
	}
}

// A link the line makes some way other than `ln -s` (a copy, a hard link, a move)
// is not one the analysis follows, so `git init` on it only re-initialises the
// repository the link leads to. Undo must not follow the link and remove that
// repository's .git: the staged file and the remote it holds are lost for good
// (#436, the second review). Run in strict mode (answered yes) and in capture mode,
// where the line runs without asking.
func TestGitInitThroughALinkMadeAnotherWayLeavesTheRepository(t *testing.T) {
	repo := func(t *testing.T, dir string, withRemote bool) {
		t.Helper()
		runGit(t, dir, "init", "-q", "dir_c")
		put(t, filepath.Join(dir, "dir_c", "a"), "a")
		runGit(t, filepath.Join(dir, "dir_c"), "add", "a")
		if withRemote {
			runGit(t, filepath.Join(dir, "dir_c"), "remote", "add", "origin", "https://example.invalid/r.git")
		}
	}
	link := func(t *testing.T, dir, target, name string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct {
		line   string
		remote bool
		setup  func(t *testing.T, dir string)
	}{
		{line: "cp -P L C && git init C", setup: func(t *testing.T, d string) { link(t, d, "dir_c", "L") }},
		{line: "cp -a L C && git init C", setup: func(t *testing.T, d string) { link(t, d, "dir_c", "L") }},
		{line: "cp -r L C && git init C", setup: func(t *testing.T, d string) { link(t, d, "dir_c", "L") }},
		{line: "ln L D && git init D", setup: func(t *testing.T, d string) { link(t, d, "dir_c", "L") }},
		{line: "ln -s dir_c C && cp -P C D && git init D"},
		{line: "ln -s dir_c C && mv C D && git init D"},
		{line: "cp -a proj copy && git init copy/vendor", setup: func(t *testing.T, d string) { link(t, d, "../dir_c", "proj/vendor") }},
		{line: "cp -d L C && git init -q C", remote: true, setup: func(t *testing.T, d string) { link(t, d, "dir_c", "L") }},
	}
	state := func(t *testing.T, dir string) string {
		t.Helper()
		var b strings.Builder
		for _, args := range [][]string{{"ls-files", "-s"}, {"config", "--local", "-l"}, {"status", "--porcelain"}} {
			out, err := exec.Command("git", append([]string{"-C", filepath.Join(dir, "dir_c")}, args...)...).CombinedOutput()
			b.WriteString(strings.Join(args, " ") + ": " + string(out))
			if err != nil {
				b.WriteString(" (" + err.Error() + ")")
			}
		}
		return b.String()
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, row := range rows {
			t.Run(mode+"/"+row.line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := t.TempDir()
				repo(t, dir, row.remote)
				if row.setup != nil {
					row.setup(t, dir)
				}
				t.Chdir(dir)
				before := state(t, dir)
				if !strings.Contains(before, "a\n") {
					t.Fatalf("the fixture has no staged file:\n%s", before)
				}

				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{row.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "make a repository", func(string) bool { return true }, &out, &errOut, journal)
				if entry, ok, err := undo.PeekLastJournal(journal); err == nil && ok {
					undo.Apply(entry)
				}
				if after := state(t, dir); after != before {
					t.Errorf("the repository the link leads to changed:\nbefore:\n%s\nafter:\n%s", before, after)
				}
			})
		}
	}
}
