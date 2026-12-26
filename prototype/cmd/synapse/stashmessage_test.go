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

// stashMessageRepo is a repository with an edited tracked file and untracked files
// in folders, made the working directory.
func stashMessageRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "config", "user.email", "t@t")
	runGit(t, dir, "config", "user.name", "t")
	put(t, filepath.Join(dir, "kept"), "kept\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "i")
	put(t, filepath.Join(dir, "kept"), "edited kept\n")
	put(t, filepath.Join(dir, "work", "important"), "do not lose\n")
	put(t, filepath.Join(dir, "work", "sub", "b"), "b\n")
	t.Chdir(dir)
	t.Setenv("HOME", t.TempDir())
	return dir
}

// #419: a message named like a stash subcommand is still a push. With untracked
// files the stash removes them, which nothing here restores, so the line is asked
// about and, refused, leaves the folder as it was.
func TestStashWithAMessageNamedLikeASubcommandAsksAboutUntrackedFiles(t *testing.T) {
	for _, line := range []string{
		"git stash -m list --include-untracked",
		"git stash -m show -u",
		"git stash --message pop --all",
		"git stash --message=list -u",
		"git stash -um list",
	} {
		t.Run(line, func(t *testing.T) {
			dir := stashMessageRepo(t)
			withAnalysis(t, "strict")
			before := takeTree(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			asked := 0
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { asked++; return false }, &out, &errOut, journal)
			if asked == 0 {
				t.Fatalf("the line ran without a question:\n%s", errOut.String())
			}
			if diff := treesnap.Diff(before, takeTree(t, dir)); len(diff) != 0 {
				t.Errorf("a refused line changed the folder: %q", diff)
			}
		})
	}
}

// A message named like a subcommand with tracked changes only is a push that can be
// undone exactly, as any push can.
func TestStashWithAMessageNamedLikeASubcommandIsUndone(t *testing.T) {
	for _, line := range []string{"git stash -m list", "git stash -m show", "git stash --message=pop"} {
		t.Run(line, func(t *testing.T) {
			dir := stashMessageRepo(t)
			t.Setenv("SYNAPSE_ANALYSIS", "strict") // resolution on: a push of tracked changes needs the repository read
			before := takeTree(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
			if b, err := os.ReadFile(filepath.Join(dir, "kept")); err != nil || string(b) != "kept\n" {
				t.Fatalf("the line did not run: kept = %q, %v\n%s", b, err, errOut.String())
			}
			if strings.Contains(errOut.String(), "undo will NOT") {
				t.Fatalf("warned, want the line undone:\n%s", errOut.String())
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v", err)
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			var lost []string
			for _, p := range treesnap.Diff(before, takeTree(t, dir)) {
				if !strings.Contains(p, " .git/") && !strings.HasSuffix(p, " .git") {
					lost = append(lost, p)
				}
			}
			if len(lost) != 0 {
				t.Errorf("after undo the folder differs: %q\n%s", lost, errOut.String())
			}
		})
	}
}
