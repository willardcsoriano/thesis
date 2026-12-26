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

// #417: git init made a .git the undo did not know about, so undoing it left the
// repository behind. Each line is run for real in a plain folder, approved, then
// undone, and the folder is checked for what the line made.
func TestGitInitIsUndoneWithItsRepository(t *testing.T) {
	for _, tc := range []struct {
		name, line string
		made       []string // paths that must exist after the line and be gone after the undo
		kept       []string // paths that must exist both before and after
	}{
		{"new folder", "git init newrepo", []string{"newrepo/.git", "newrepo"}, nil},
		{"-C a folder that is there", "git -C C init", []string{"C/.git"}, []string{"C"}},
		{"-C an existing folder", "git -C existing init", []string{"existing/.git"}, []string{"existing", "existing/file"}},
		{"through a link", "ln -s dir_c C && git init C", []string{"C", "dir_c/.git"}, []string{"dir_c"}},
		{"the folder it made is then removed", "git init d && rmdir d", []string{"d/.git", "d"}, nil},
		{"nested new folders", "git init a/b/c", []string{"a/b/c/.git", "a/b/c", "a/b", "a"}, nil},
		{"here", "git init", []string{".git"}, []string{"file"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			dir := t.TempDir()
			put(t, filepath.Join(dir, "file"), "file\n")
			put(t, filepath.Join(dir, "existing", "file"), "e\n")
			for _, d := range []string{"dir_c", "C"} {
				if tc.line == "ln -s dir_c C && git init C" && d == "C" {
					continue
				}
				if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(dir)
			before := takeTree(t, dir)

			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{tc.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			runLoop(context.Background(), ollama.New(server.URL), "m", "make a repository", func(string) bool { asked = true; return true }, &out, &errOut, journal)
			// Done when: the init is recorded so the undo removes it, or the line asks.
			// Either way what the folder holds after the undo is what is checked.
			t.Logf("asked: %v", asked)
			if strings.Contains(errOut.String(), "undo will NOT") {
				t.Fatalf("warned, want the line undone:\n%s", errOut.String())
			}
			// "git init d && rmdir d" cannot remove a folder that holds a .git,
			// so the folder stays; every other line leaves its paths in place.
			if tc.line != "git init d && rmdir d" {
				for _, p := range tc.made {
					if _, err := os.Lstat(filepath.Join(dir, p)); err != nil {
						t.Fatalf("the line did not make %s: %v\n%s", p, err, errOut.String())
					}
				}
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			for _, p := range tc.made {
				if _, err := os.Lstat(filepath.Join(dir, p)); !os.IsNotExist(err) {
					t.Errorf("after undo %s is still there (%v)", p, err)
				}
			}
			for _, p := range tc.kept {
				if _, err := os.Lstat(filepath.Join(dir, p)); err != nil {
					t.Errorf("after undo %s is gone: %v", p, err)
				}
			}
			if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
				t.Errorf("after undo the folder differs from before: %q", d)
			}
		})
	}
}

// A repository the person has committed in since the init is not thrown away by the
// undo of the init: the undo says so instead.
func TestGitInitUndoLeavesARepositoryWithCommitsAlone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SYNAPSE_ANALYSIS", "strict")
	dir := t.TempDir()
	t.Chdir(dir)
	journal := filepath.Join(t.TempDir(), "undo.log")
	server := scriptedOllamaServer(t, []string{"git init r", "DONE"})
	defer server.Close()
	var out, errOut bytes.Buffer
	runLoop(context.Background(), ollama.New(server.URL), "m", "make a repository", func(string) bool { return true }, &out, &errOut, journal)
	r := filepath.Join(dir, "r")
	runGit(t, r, "config", "user.email", "t@t")
	runGit(t, r, "config", "user.name", "t")
	put(t, filepath.Join(r, "work"), "work\n")
	runGit(t, r, "add", "work")
	runGit(t, r, "commit", "-qm", "work")
	entry, ok, err := undo.PeekLastJournal(journal)
	if err != nil || !ok {
		t.Fatalf("no journal entry: %v", err)
	}
	if errs := undo.Apply(entry); len(errs) == 0 {
		t.Error("undo reported no problem for a repository it could not remove")
	}
	if b, err := os.ReadFile(filepath.Join(r, "work")); err != nil || string(b) != "work\n" {
		t.Errorf("the committed file was lost: %q, %v", b, err)
	}
	runGit(t, r, "log", "--oneline")
}
