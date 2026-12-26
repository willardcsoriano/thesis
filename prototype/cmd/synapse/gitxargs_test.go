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

// #389: under xargs the git subcommand arrives on stdin, so the line names none
// when it is analysed. A git call whose subcommand is not known then is not
// read-only: it must be asked about, or undone. These run the loop with analysis
// strict and look at the folder after undo, as the #318 lines do.
var gitSubcommandOnStdin = []string{
	"echo reset -q --hard | xargs git",
	"echo stash | xargs git",
	"echo checkout -q -f | xargs git",
	// The same through the other ways to hand git its subcommand late.
	"echo reset -q --hard | xargs -n 1 git",
	"echo reset -q --hard | xargs git -C .",
	// A trailing -C or -c takes the first stand-in as its value.
	"echo . reset -q --hard | xargs git -C",
	"echo user.name=x stash | xargs git -c",
	"echo reset -q --hard | xargs -I{} git {}",
	"echo -q --hard | xargs git reset",
	// Through env, which runs git with the same late operands (#412).
	"echo reset -q --hard | xargs env git",
	"echo -q --hard | xargs env git reset",
	"echo reset -q --hard | xargs env VAR=x git",
	"echo reset -q --hard | xargs nice env git",
}

func TestGitSubcommandFromStdinIsAskedAboutOrUndone(t *testing.T) {
	for _, line := range gitSubcommandOnStdin {
		t.Run(line, func(t *testing.T) {
			dir, parent := cleanRepo(t)
			put(t, filepath.Join(dir, "kept"), "changed kept")
			put(t, filepath.Join(dir, "sub", "a"), "changed a")
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			before := takeTree(t, parent)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { asked = true; return false }, &out, &errOut, journal)
			if asked {
				return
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
			var lost []string
			for _, p := range treesnap.Diff(before, takeTree(t, parent)) {
				if !strings.Contains(p, "work/.git/") && !strings.HasSuffix(p, "work/.git") {
					lost = append(lost, p)
				}
			}
			if len(lost) != 0 {
				t.Errorf("not asked or warned, and after undo the folder differs: %q\n%s", lost, errOut.String())
			}
		})
	}
}
