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

// #468: git rm asked, and its question said synapse undo could put things back.
// A pathspec (the :/ form, a glob) named no file that exists, so nothing was saved
// and the file was gone with its uncommitted line. A file whose index entry held a
// staged change came back without that entry. Each row runs the loop on a fixture,
// undoes it, and the folder and the index must be as they were, or the person must
// have been told the change cannot be undone.

// gitOut returns what git prints in dir.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

// rmFixture is a repository with work done since the last commit. The first kind has
// an uncommitted line in tracked.txt; the second has f staged as v2 and then edited to
// v3, beside an unrelated g.
func rmFixture(t *testing.T, kind string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in this environment")
	}
	t.Setenv("HOME", t.TempDir())
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-q", "-b", "main")
	switch kind {
	case "uncommitted line":
		put(t, filepath.Join(dir, "tracked.txt"), "one\n")
		runGit(t, dir, "add", ".")
		runGit(t, dir, "commit", "-q", "-m", "c1")
		put(t, filepath.Join(dir, "tracked.txt"), "one\nmore\n")
	case "staged change":
		put(t, filepath.Join(dir, "f"), "v1\n")
		put(t, filepath.Join(dir, "g"), "g\n")
		runGit(t, dir, "add", ".")
		runGit(t, dir, "commit", "-q", "-m", "c1")
		put(t, filepath.Join(dir, "f"), "v2\n")
		runGit(t, dir, "add", "f")
		put(t, filepath.Join(dir, "f"), "v3\n")
	default:
		t.Fatal("unknown fixture " + kind)
	}
	t.Chdir(dir)
	return dir
}

func rmRow(t *testing.T, kind, line string) {
	t.Helper()
	for _, mode := range []string{"strict", "capture"} {
		t.Run(mode+"/"+kind+"/"+line, func(t *testing.T) {
			dir := rmFixture(t, kind)
			t.Setenv("SYNAPSE_ANALYSIS", mode)
			beforeIndex := gitOut(t, dir, "ls-files", "-s")
			beforeStatus := gitOut(t, dir, "status", "--porcelain")
			var beforeFiles string
			for _, f := range []string{"tracked.txt", "f"} {
				if b, err := os.ReadFile(filepath.Join(dir, f)); err == nil {
					beforeFiles += f + "=" + string(b) + ";"
				}
			}
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
			if gitOut(t, dir, "ls-files", "-s") == beforeIndex {
				t.Fatalf("the line did not remove an index entry, so the test proves nothing\n%s", errOut.String())
			}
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
			var afterFiles string
			for _, f := range []string{"tracked.txt", "f"} {
				if b, err := os.ReadFile(filepath.Join(dir, f)); err == nil {
					afterFiles += f + "=" + string(b) + ";"
				}
			}
			if afterFiles != beforeFiles {
				t.Errorf("not warned, and after undo the files are %q, not %q\n%s", afterFiles, beforeFiles, errOut.String())
			}
			if got := gitOut(t, dir, "ls-files", "-s"); got != beforeIndex {
				t.Errorf("not warned, and after undo the index is\n%s\nnot\n%s", got, beforeIndex)
			}
			if got := gitOut(t, dir, "status", "--porcelain"); got != beforeStatus {
				t.Errorf("not warned, and after undo git status is\n%s\nnot\n%s", got, beforeStatus)
			}
		})
	}
}

func TestGitRmIsUndoneExactlyOrSaysItCannotBe(t *testing.T) {
	for _, line := range []string{
		"git rm -qf tracked.txt",
		"git rm -qf ':/tracked.txt'",
		"git rm -qf 'track*'",
	} {
		rmRow(t, "uncommitted line", line)
	}
	for _, line := range []string{
		"git rm -qf f",
		"git rm -qf ':/f'",
		"git rm -qf 'f*'",
	} {
		rmRow(t, "staged change", line)
	}
}
