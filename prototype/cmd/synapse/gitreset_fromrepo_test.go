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

// #401: the session runs inside one repository (r1) and the line resets
// another (r2). The HEAD kept for the undo must be r2's, and r1, which the line
// never touches and which holds an uncommitted edit of its own, must come back
// from undo exactly as it was. (#329 keeps one commit per repository; this is
// the fixture where the folder the line runs in is itself a repository.)
//
// Each line either gets undone byte for byte or the person is told, before
// being asked, that undo will not bring it back.
var resetFromRepoLines = []string{
	"git -C ../r2 reset -q --hard",
	"git -C ../r2 reset --hard HEAD~1",
	"git --git-dir=../r2/.git --work-tree=../r2 reset -q --hard",
	"git --git-dir=../r2/.git --work-tree=../r2 reset --hard HEAD~1",
}

func TestResetOfAnotherRepositoryFromInsideARepository(t *testing.T) {
	for _, line := range resetFromRepoLines {
		t.Run(line, func(t *testing.T) {
			parent := twoRepos(t)
			r1, r2 := filepath.Join(parent, "r1"), filepath.Join(parent, "r2")
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			chdir(t, r1)
			before := takeTree(t, parent)
			h1, h2 := headOf(t, r1), headOf(t, r2)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "discard changes", func(string) bool { return true }, &out, &errOut, journal)
			if len(notInGit(treesnap.Diff(before, takeTree(t, parent)))) == 0 {
				t.Fatalf("the line changed nothing; the test proves nothing:\n%s", errOut.String())
			}
			if strings.Contains(errOut.String(), "undo will NOT") {
				return // the person was told before being asked
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: ok=%v err=%v", ok, err)
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			if got := headOf(t, r1); got != h1 {
				t.Errorf("r1 is at %s after undo, want %s", got, h1)
			}
			if got := headOf(t, r2); got != h2 {
				t.Errorf("r2 is at %s after undo, want %s", got, h2)
			}
			if lost := notInGit(treesnap.Diff(before, takeTree(t, parent))); len(lost) != 0 {
				t.Errorf("after undo the files differ: %q", lost)
			}
		})
	}
}
