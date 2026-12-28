package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #404: git reset --soft and mixed, and git checkout REV -- FILE, move the branch,
// the index or a tracked file, and the plan held nothing for them. These run the
// loop with analysis strict, undo the line and compare the branch, git status, the
// index and the files. A line passes if it is restored exactly or asked about
// with the "undo will NOT" warning.
var rewindLines = []string{
	"git reset --soft HEAD~1",
	"git reset HEAD~1",
	"git reset --mixed HEAD~1",
	"git reset --soft HEAD~2",
	"git reset -q HEAD~1",
	"git reset",
	"git reset -- tracked.txt",
	"git reset HEAD~1 -- tracked.txt",
	"git reset --soft HEAD~1 && git reset HEAD~1",
	"git checkout HEAD~1 -- tracked.txt",
	"git checkout -q HEAD~2 -- tracked.txt",
	"git checkout HEAD~1 tracked.txt",
	"git checkout HEAD~1 -- .",
	"git checkout HEAD~1 -- gone.txt",
	"git restore --source=HEAD~1 tracked.txt",
	"git restore --source=HEAD~1 clean.txt",
	"git restore -s HEAD~2 clean.txt",
	"git checkout HEAD~1 -- clean.txt",
	"git restore -s HEAD~1 --worktree --staged tracked.txt",
	"git restore --staged second.txt",
	"git restore --staged .",
	"git reset --keep HEAD~1",
	"git reset --merge HEAD~1",
	"git add tracked.txt",
	"git add -A",
	"git add .",
	"git add -u",
	"git add --all",
	"git add -f tracked.txt",
	"git add -N newfile.txt",
	"git add newfile.txt other.txt",
	"git add -n tracked.txt",
	"git add gone.txt",
	"git add -A && git commit -q -m x",
	"git rm --cached second.txt",
	"git rm --cached -r .",
	"git rm --cached tracked.txt clean.txt",
	"git rm -n --cached tracked.txt",
	// A plain git rm beside a clean or a hard reset (#432): the index copy lists only
	// what git rm --cached drops, so the line must ask or be restored whole.
	"git rm -f second.txt && git reset --hard",
	"git rm clean.txt && git clean -fd",
	"git rm clean.txt; git clean -f newfile.txt",
	"cd . && git rm -q ':/clean.txt' && git clean -fd",
	// A dry run that a later --no-dry-run cancels does run (#432).
	"git stage -n --no-dry-run -A",
	"git add -n --no-dry-run newfile.txt",
	"git add --dry-run --no-dry-run newfile.txt",
	"git add -n --no-dry newfile.txt",
	"git mv -n --no-dry-run clean.txt moved.txt",
	"git add -n --no-dry-run newfile.txt && git clean -fd",
	"git mv clean.txt moved.txt",
	"git mv second.txt moved.txt",
}

// rewindRepo is a repository of three commits with a staged change and an
// unstaged one, so that every reader of the index and the branch has work to save.
func rewindRepo(t *testing.T) (dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in this environment")
	}
	t.Setenv("HOME", t.TempDir())
	dir = filepath.Join(t.TempDir(), "work")
	put(t, filepath.Join(dir, "tracked.txt"), "one\n")
	put(t, filepath.Join(dir, "gone.txt"), "gone\n")
	put(t, filepath.Join(dir, "clean.txt"), "c1\n")
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "one")
	put(t, filepath.Join(dir, "tracked.txt"), "one\ntwo\n")
	put(t, filepath.Join(dir, "second.txt"), "second\n")
	put(t, filepath.Join(dir, "clean.txt"), "c1\nc2\n")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "two")
	put(t, filepath.Join(dir, "clean.txt"), "c1\nc2\nc3\n")
	put(t, filepath.Join(dir, "tracked.txt"), "one\ntwo\nthree\n")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "three")
	// A staged change, an unstaged one, and a tracked file removed from the tree.
	put(t, filepath.Join(dir, "second.txt"), "second\nstaged\n")
	runGit(t, dir, "add", "second.txt")
	put(t, filepath.Join(dir, "tracked.txt"), "one\ntwo\nthree\nunstaged\n")
	put(t, filepath.Join(dir, "newfile.txt"), "new\n")
	put(t, filepath.Join(dir, "other.txt"), "other\n")
	if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	return dir
}

// gitState is what a person sees of the repository: where the branch is, the status
// with its staged and unstaged halves, and the staged diff.
func gitState(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	for _, args := range [][]string{
		{"rev-parse", "HEAD"}, {"symbolic-ref", "-q", "HEAD"},
		{"status", "--porcelain=v2", "--branch"}, {"diff", "--cached"}, {"diff"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, _ := cmd.CombinedOutput()
		b.WriteString(strings.Join(args, " ") + "\n" + string(out))
	}
	return b.String()
}

// indexLines change only the index, so each is undone; asking about one is a
// failure here, where the loop test above would accept it (#432).
var indexLines = []string{
	"git add tracked.txt", "git add -A", "git add .", "git add -u", "git add --all",
	"git add -f tracked.txt", "git add -N newfile.txt", "git add newfile.txt other.txt",
	"git add gone.txt", "git rm --cached second.txt", "git rm --cached -r .",
	"git rm --cached tracked.txt clean.txt", "git stage tracked.txt", "cd . && git add -A", "git mv clean.txt moved.txt", "git mv second.txt moved.txt",
}

func TestIndexLinesAreUndoneNotAskedAbout(t *testing.T) {
	for _, line := range indexLines {
		t.Run(line, func(t *testing.T) {
			dir := rewindRepo(t)
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			beforeState := gitState(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				t.Fatalf("asked, but the index copy undoes it:\n%s", errOut.String())
			}
			if gitState(t, dir) == beforeState {
				t.Fatal("the line changed nothing, so the row proves nothing")
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v", err)
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			if after := gitState(t, dir); after != beforeState {
				t.Errorf("after undo git shows something else\nbefore:\n%s\nafter:\n%s", beforeState, after)
			}
		})
	}
}

// Through a link from outside the repository, git changes the index of the
// repository the link leads into, and undo puts that one back (#335, #432). In the
// lines, L is the link.
func TestIndexLinesThroughALinkAreUndone(t *testing.T) {
	// A subtest's TempDir is named after the line, "&&" included, so the
	// link a line names is kept in the parent's.
	links := t.TempDir()
	for i, line := range []string{"cd L && git add -A", "git -C L add -A", "git -C L rm --cached tracked.txt"} {
		t.Run(line, func(t *testing.T) {
			dir := rewindRepo(t)
			link := filepath.Join(links, "L"+strconv.Itoa(i))
			if err := os.Symlink(dir, link); err != nil {
				t.Fatal(err)
			}
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			beforeState := gitState(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{strings.Replace(line, " L ", " "+link+" ", 1), "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				t.Fatalf("asked, but the index copy undoes it:\n%s", errOut.String())
			}
			if gitState(t, dir) == beforeState {
				t.Fatalf("the line changed nothing, so the row proves nothing:\n%s\n%s", out.String(), errOut.String())
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v", err)
			}
			if res := undo.ApplySafely(entry); len(res.Errs) != 0 {
				t.Errorf("undo errors: %v", res.Errs)
			}
			if after := gitState(t, dir); after != beforeState {
				t.Errorf("after undo git shows something else\nbefore:\n%s\nafter:\n%s", beforeState, after)
			}
		})
	}
}

func TestRewindLinesAreUndoneOrSaidNotToBe(t *testing.T) {
	for _, line := range rewindLines {
		t.Run(line, func(t *testing.T) {
			dir := rewindRepo(t)
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			beforeState := gitState(t, dir)
			before := takeTree(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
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
			if after := gitState(t, dir); after != beforeState {
				t.Errorf("not warned, and after undo git shows something else\nbefore:\n%s\nafter:\n%s", beforeState, after)
			}
			var lost []string
			for _, p := range treesnap.Diff(before, takeTree(t, dir)) {
				if !strings.Contains(p, ".git/") && !strings.HasSuffix(p, ".git") {
					lost = append(lost, p)
				}
			}
			if len(lost) != 0 {
				t.Errorf("not warned, and after undo the files differ: %q\n%s", lost, errOut.String())
			}
		})
	}
}
