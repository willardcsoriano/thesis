package main

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #465: a git tag, switch --orphan or stash line that the analysis took for
// harmless or for fully undone lost a tag, the tracked files or a stash. Each line
// must either be warned about before it runs or be put back exactly, including
// every stash and tag that was there before.
func TestGitTagSwitchStashShapesAreUndoneOrWarned(t *testing.T) {
	for _, tc := range []struct {
		name, line string
		dirty      bool // a tracked file is edited when the line runs
		untracked  bool // an untracked file is present when the line runs
		older      bool // a stash made before the line exists
	}{
		{"cleanup value of tag delete", "git tag --cleanup --list -d v1", false, false, false},
		{"cleanup format tag delete", "git tag --cleanup --format -d v1", false, false, false},
		{"cleanup short list tag delete", "git tag --cleanup -l -d v1", false, false, false},
		{"abbreviated cleanup tag delete", "git tag --clean --list -d v1", false, false, false},
		{"orphan on a clean tree", "git switch --orphan fresh", false, false, false},
		{"abbreviated orphan", "git switch --orph fresh", false, false, false},
		{"stash with nothing to save beside an older one", "git stash", false, false, true},
		{"stash push of an unchanged path beside an older one", "git stash push -- kept", true, false, true},
		{"message takes dashes as its value", "git stash -m -- -u", false, true, false},
		{"message named list", "git stash -m list", true, false, false},
	} {
		t.Run(strings.ReplaceAll(tc.name, " ", "_"), func(t *testing.T) {
			dir := t.TempDir()
			runGit(t, dir, "init", "-q", "-b", "main")
			runGit(t, dir, "config", "user.email", "t@t")
			runGit(t, dir, "config", "user.name", "t")
			put(t, filepath.Join(dir, "kept"), "kept\n")
			put(t, filepath.Join(dir, "other"), "other\n")
			runGit(t, dir, "add", "-A")
			runGit(t, dir, "commit", "-qm", "i")
			runGit(t, dir, "tag", "v1")
			if tc.older {
				put(t, filepath.Join(dir, "other"), "older work\n")
				runGit(t, dir, "stash", "push", "-q", "-m", "older")
			}
			if tc.dirty {
				if strings.Contains(tc.line, "-- kept") {
					put(t, filepath.Join(dir, "other"), "edited other\n")
				} else {
					put(t, filepath.Join(dir, "kept"), "edited kept\n")
				}
			}
			if tc.untracked {
				put(t, filepath.Join(dir, "fresh.txt"), "untracked\n")
			}
			t.Chdir(dir)
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "strict")

			state := func() string {
				var b strings.Builder
				for _, args := range [][]string{
					{"tag", "-l"}, {"stash", "list", "--format=%gs"}, {"symbolic-ref", "-q", "HEAD"},
					{"status", "--porcelain=v1", "-uall"}, {"ls-files"},
				} {
					out, _ := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
					b.WriteString(strings.Join(args, " ") + ":\n" + string(out))
				}
				for _, f := range []string{"kept", "other", "fresh.txt"} {
					out, _ := exec.Command("cat", filepath.Join(dir, f)).CombinedOutput()
					b.WriteString(f + "=" + string(out))
				}
				return b.String()
			}
			before := state()
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{tc.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := 0
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { asked++; return true }, &out, &errOut, journal)
			if state() == before && !tc.older {
				t.Fatalf("the line changed nothing, so the test proves nothing:\n%s", errOut.String())
			}
			warned := strings.Contains(errOut.String(), "undo will NOT")
			if warned && asked == 0 {
				t.Errorf("the loss was only reported after the line ran: it never asked first\n%s", errOut.String())
			}
			if warned {
				return
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err == nil && !ok && state() == before {
				return // the line did nothing and nothing was recorded
			}
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			if after := state(); after != before {
				t.Errorf("after undo the repository differs\nbefore:\n%s\nafter:\n%s\n%s", before, after, errOut.String())
			}
		})
	}
}
