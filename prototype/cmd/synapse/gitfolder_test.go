package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #457: git's folder was worked out as text, or from the wrong starting point,
// before links were followed. Each line below names that folder in a way that was
// misread, and loses tracked changes (or leaves a folder behind) when it is. Every
// line must either be undone exactly or make the line ask; a line that neither
// asks nor restores is the defect. These run the loop with analysis strict and
// look at the folder after undo, as gitlink_test.go does.
//
// In the lines, P stands for the folder that holds the repository: "work" is the
// repository, "L" links to work/sub from outside it, "D" links to plain/deep, a
// folder in no repository, and "L2" is a link the line itself makes.
var gitFolderLines = []string{
	// Several -C options: each one is applied from the folder the one before led to.
	"git -C P/work/sub -C .. reset -q --hard",
	"git -C P/work/sub -C .. checkout -q -f",
	"git -C P/work/sub -C .. stash -q",
	"git -C P/L -C .. reset -q --hard",
	"git -C P/L -C ../ stash -q",
	"git -C P/L -C .. checkout -q -f",
	"git -C P/work -C sub -C .. reset -q --hard",
	"git -C P/work -C . reset -q --hard",
	"git -C P/work -C sub reset -q --hard",
	"git -C P/work -C sub -C .. clean -q -f",
	// cd -P leaves the shell in the folder the link leads to, and resolves links
	// before "..".
	"cd -P P/L && cd .. && git reset -q --hard",
	"cd -P P/L && cd .. && git checkout -q -f",
	"cd -P P/L && cd .. && git stash -q",
	"cd P/L && cd -P .. && git reset -q --hard",
	"cd P/L && cd -P .. && git checkout -q -f",
	"cd P/L && cd -P .. && git stash -q",
	"cd -P P/L/.. && git reset -q --hard",
	// The same folder reached by cd, without git.
	"cd -P P/L/.. && rm z.txt",
	"cd -P P/L/.. && echo n > z.txt",
	"cd -P P/L && cd .. && rm z.txt",
	"cd -P P/D/.. && rm z.txt",
	"cd -P P/D/.. && echo n > z.txt",
	// A link the line made, then -C: where it leads is not known beforehand.
	"ln -s work P/L2 && git -C P/L2 checkout -q -f",
	"ln -s work P/L2 && git -C P/L2 reset -q --hard",
	"ln -s work P/L2 && git -C P/L2 stash -q",
	"ln -s work P/L2 && git -C . -C P/L2 reset -q --hard",
	"ln -s work P/L2 && cd P/L2 && git reset -q --hard",
}

func TestGitFolderIsResolvedThroughEveryOptionAndLink(t *testing.T) {
	for i, line := range gitFolderLines {
		// Numbered, since the name becomes part of a path and a line holds && and >.
		t.Run(fmt.Sprintf("line%02d", i), func(t *testing.T) {
			t.Log(line)
			dir, parent := cleanRepo(t)
			put(t, filepath.Join(dir, "kept"), "changed kept")
			put(t, filepath.Join(dir, "sub", "a"), "changed a")
			put(t, filepath.Join(dir, "u"), "untracked")
			// The same name above and below the repository's top, so the wrong folder
			// is a different file.
			put(t, filepath.Join(parent, "z.txt"), "top")
			put(t, filepath.Join(dir, "z.txt"), "in the repository")
			put(t, filepath.Join(parent, "plain", "deep", "x"), "x")
			put(t, filepath.Join(parent, "plain", "z.txt"), "plain")
			for link, to := range map[string]string{
				filepath.Join(parent, "L"): filepath.Join(dir, "sub"),
				filepath.Join(parent, "D"): filepath.Join(parent, "plain", "deep"),
			} {
				if err := os.Symlink(to, link); err != nil {
					t.Fatal(err)
				}
			}
			line := strings.ReplaceAll(line, "P/", parent+"/")
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			before := takeTree(t, parent)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(out.String(), "not run:") {
				t.Fatalf("the line did not run, so it proves nothing:\n%s", out.String())
			}
			if strings.Contains(errOut.String(), "undo will NOT") {
				return // the line said it cannot be undone: it was not mistaken for a safe one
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
				// A repository's own folder changes as git runs, and undo restores the
				// files, not git's records of them.
				if !strings.Contains(p, "work/.git") {
					lost = append(lost, p)
				}
			}
			if len(lost) != 0 {
				t.Errorf("not warned, and after undo the folder differs: %q\n%s", lost, errOut.String())
			}
		})
	}
}
