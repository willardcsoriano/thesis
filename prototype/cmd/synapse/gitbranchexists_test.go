package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/ollama"
)

// A create of a name that is already a branch records no deletion (the test above),
// but the line must still ask: the branch is looked for in the repository read
// before the line runs, and the line may run in another one (-C, --git-dir, GIT_DIR)
// or remove the branch first, and then it creates one and rewrites the tree, losing
// an uncommitted edit (#414, review of #423).
func TestACreateOfAnExistingBranchStillAsks(t *testing.T) {
	for _, line := range []string{
		"git checkout -f -b other",
		"git switch -f -c other",
		"git switch dev -c other",
		"git switch -f --create=other dev",
		"git checkout -f -b other -b nb",
		"git switch -f -c other --no-create dev",
		"git switch -c other --no-create dev",
		"git -C sub -C . checkout -f -b other",
		"git -C sub -C . switch dev -c other",
		"git --git-dir=sub/.git --work-tree=sub checkout -f -b other",
		"git --git-dir sub/.git --work-tree sub checkout -f -b other",
		"GIT_DIR=sub/.git GIT_WORK_TREE=sub git checkout -f -b other",
		"mv .git/refs/heads/other x && git checkout -f -b other",
		"mv .git/refs/heads/other x && git switch dev -c other",
	} {
		t.Run(line, func(t *testing.T) {
			dir := branchRepo(t)
			runGit(t, dir, "branch", "other")
			sub := filepath.Join(dir, "sub")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			runGit(t, sub, "init", "-q", "-b", "main")
			runGit(t, sub, "config", "user.email", "t@t")
			runGit(t, sub, "config", "user.name", "t")
			put(t, filepath.Join(sub, "z"), "z\n")
			runGit(t, sub, "add", "-A")
			runGit(t, sub, "commit", "-qm", "z")
			put(t, filepath.Join(sub, "z"), "an uncommitted edit\n")
			put(t, filepath.Join(dir, "kept"), "an uncommitted edit\n")
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			asked := false
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "branch", func(string) bool { asked = true; return false }, &out, &errOut, journal)
			if !asked {
				t.Errorf("the line ran without asking:\n%s", errOut.String())
			}
			for _, f := range []string{filepath.Join(sub, "z"), filepath.Join(dir, "kept")} {
				if got, err := os.ReadFile(f); err != nil || string(got) != "an uncommitted edit\n" {
					t.Errorf("%s = %q (%v) after the line was declined", f, got, err)
				}
			}
		})
	}
}

// A create of a name that is not there yet is a state change and asks too, with an
// ignored or a dirty file in the way (#409, review of #435).
func TestACreateOfANewBranchAsks(t *testing.T) {
	for _, line := range []string{"git switch dev -c nb", "git switch -f --create=nb dev", "git checkout -f -b nb dev"} {
		t.Run(line, func(t *testing.T) {
			dir := branchRepo(t)
			put(t, filepath.Join(dir, ".gitignore"), "cfg.local\n")
			put(t, filepath.Join(dir, "cfg.local"), "ignored\n")
			put(t, filepath.Join(dir, "kept"), "an uncommitted edit\n")
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			asked := false
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "branch", func(string) bool { asked = true; return false }, &out, &errOut, journal)
			if !asked {
				t.Errorf("the line ran without asking:\n%s", errOut.String())
			}
		})
	}
}
