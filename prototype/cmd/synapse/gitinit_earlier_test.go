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

// #436 review, fourth round: when the line reaches a repository through a link the
// analysis did not follow, the repository's .git may be a file (a linked worktree or
// a separate git dir) or a link. git init there only re-initialises it, so undo has
// nothing to remove, and must not remove the .git file or link behind the link.
func TestGitInitThroughALinkLeavesAGitFileOrLink(t *testing.T) {
	link := func(t *testing.T, dir, target, name string) {
		t.Helper()
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	// A: a linked worktree wt, whose .git is a file.
	worktree := func(t *testing.T, d string) string {
		runGit(t, d, "init", "-q", "main")
		put(t, filepath.Join(d, "main", "a"), "a")
		runGit(t, filepath.Join(d, "main"), "add", "a")
		runGit(t, filepath.Join(d, "main"), "commit", "-qm", "i")
		runGit(t, filepath.Join(d, "main"), "worktree", "add", "-q", "../wt")
		link(t, d, "wt", "L")
		return "wt"
	}
	// B: a repository whose git dir is elsewhere, so sub/.git is a file.
	separate := func(t *testing.T, d string) string {
		runGit(t, d, "init", "-q", "--separate-git-dir", "sdir", "sub")
		link(t, d, "sub", "L")
		return "sub"
	}
	// C: a repository whose w/.git is a symbolic link.
	linked := func(t *testing.T, d string) string {
		runGit(t, d, "init", "-q", "r0")
		if err := os.Mkdir(filepath.Join(d, "w"), 0o755); err != nil {
			t.Fatal(err)
		}
		link(t, d, "../r0/.git", "w/.git")
		link(t, d, "w", "L")
		return "w"
	}
	rows := []struct {
		line  string
		setup func(t *testing.T, d string) string
	}{
		{"cp -P L C && git init C", worktree},
		{"cp -P L C && false && git init C", worktree},
		{"ln L D && git init D", separate},
		{"rsync -a L C && git init C", separate},
		{"ln -s sub C && mv C D && git init D", separate},
		{"cp -P L C && git init C", linked},
	}
	for _, mode := range []string{"strict", "capture"} {
		for i, row := range rows {
			t.Run(mode+"/"+strings.ReplaceAll(row.line, "/", "_")+string(rune('a'+i)), func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := t.TempDir()
				repoDir := row.setup(t, dir)
				t.Chdir(dir)
				gitPath := filepath.Join(dir, repoDir, ".git")
				before, err := os.Lstat(gitPath)
				if err != nil {
					t.Fatal(err)
				}
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{row.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "make a repository", func(string) bool { return true }, &out, &errOut, journal)
				if entry, ok, err := undo.PeekLastJournal(journal); err == nil && ok {
					undo.Apply(entry)
				}
				after, err := os.Lstat(gitPath)
				if err != nil {
					t.Fatalf("the .git behind the link is gone after undo: %v", err)
				}
				if after.Mode().Type() != before.Mode().Type() {
					t.Errorf(".git changed kind: %v -> %v", before.Mode().Type(), after.Mode().Type())
				}
			})
		}
	}
}
