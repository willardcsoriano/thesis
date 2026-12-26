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

// #390: git takes any unique prefix of a long option, so `--har` is `--hard`,
// and the rules for reset, checkout, restore, switch and stash matched names
// exactly. Each line here runs the loop with analysis strict and looks at the
// folder after undo: it passes when the line was asked about or warned about as
// not undoable, or when undo put every file back.
var abbreviatedGitOptionLines = []string{
	// The issue's lines.
	"git reset -q --har",
	"git reset --ha",
	"git checkout --forc",
	"git checkout --for",
	"git stash --incl",
	"git stash --inc",
	// The same through the other commands and options that discard work.
	"git reset --har HEAD",
	"git checkout -q --forc HEAD",
	"git switch --discard HEAD",
	"git switch --force-c scratch",
	"git restore --worktre .",
	"git restore --sourc=HEAD --staged --worktree .",
	"git stash push --include-un",
	"git stash save --al",
	"git stash push -m msg --incl",
	"git stash save msg --incl",
	"git stash -q --incl -- important",
	// After a change to the index, and through other lines that wrap them.
	"git add important; git reset -q --har",
	"cd sub && git reset -q --har",
	"sh -c 'git reset -q --har'",
	"git status; git checkout --forc",
	"for i in 1; do git stash --incl; done",
	// An option the rule does not know is asked about, not skipped over.
	"git reset --frobnicate",
	"git checkout --no-such-flag",
}

func TestAbbreviatedGitOptionsAreUndoneOrSaidNotToBe(t *testing.T) {
	for _, line := range abbreviatedGitOptionLines {
		t.Run(line, func(t *testing.T) {
			dir, parent := cleanRepo(t)
			// Tracked files with changes, and one file git has not seen, so that
			// every command here has work to lose.
			put(t, filepath.Join(dir, "kept"), "changed kept")
			put(t, filepath.Join(dir, "sub", "a"), "changed a")
			put(t, filepath.Join(dir, "untracked.txt"), "never added")
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			before := takeTree(t, parent)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			confirm := func(string) bool { asked = true; return false }
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", confirm, &out, &errOut, journal)
			if asked || strings.Contains(errOut.String(), "undo will NOT") {
				// Asked and declined, or warned: nothing was lost without a say.
				// A declined line must also have left the folder alone.
				if got := treesnap.Diff(before, takeTree(t, parent)); asked && len(got) != 0 {
					for _, p := range got {
						if !strings.Contains(p, "work/.git/") && !strings.HasSuffix(p, "work/.git") {
							t.Errorf("declined, but the folder changed: %q", got)
							break
						}
					}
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
