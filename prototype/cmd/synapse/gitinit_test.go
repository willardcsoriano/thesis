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

// #486: git init makes a .git folder (and the folder itself when it is named and
// missing), and the analysis recorded nothing for it, so after undo the new
// repository was still there. Each line runs in "work", beside "src", a repository,
// and "plain", a folder with no repository; the folder named by the line is made
// by it or not.
var gitInitLines = []struct {
	line string
	// reinit: the folder already holds a repository, so the line makes nothing and
	// undo has nothing to take back; only the files outside .git are compared.
	reinit bool
}{
	{line: "git init -q"},
	{line: "git init -q -b main"},
	{line: "git init -q --initial-branch=main"},
	{line: "git init -q ../plain"},
	{line: "git -C ../plain init -q"},
	{line: "git init -q fresh"},
	{line: "git init -q deep/er/fresh"},
	{line: "git -C ../plain init -q && git -C ../plain status -s"},
	{line: "mkdir made && git init -q made"},
	{line: "git init -q ../src", reinit: true},
	{line: "git -C ../src init -q", reinit: true},
	{line: "git init -q . && git init -q .", reinit: false},
}

func TestGitInitIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, c := range gitInitLines {
			t.Run(mode+"/"+c.line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir()) // where undo sets things aside
				_, parent := noRepoFolder(t)
				put(t, filepath.Join(parent, "plain", "p.txt"), "plain p")
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				before := takeTree(t, parent)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{c.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "set up a repository", func(string) bool { return true }, &out, &errOut, journal)
				if told := errOut.String(); strings.Contains(told, "undo will NOT") || strings.Contains(told, "Undo cannot take this back") {
					t.Errorf("warned, want the line undone:\n%s", told)
					return
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil {
					t.Fatal(err)
				}
				if ok {
					// The undo the person runs: it sets aside what git put inside
					// the folder it made (.git holds files the analysis does not
					// list one by one), so the folder can then be removed.
					if res := undo.ApplySafely(entry); len(res.Errs) != 0 || res.Aborted {
						t.Errorf("undo errors: %v (aborted %v)", res.Errs, res.Aborted)
					}
				}
				var left []string
				for _, p := range treesnap.Diff(before, takeTree(t, parent)) {
					if c.reinit && strings.Contains("/"+p+"/", "/.git/") {
						continue
					}
					left = append(left, p)
				}
				if len(left) != 0 {
					t.Errorf("after undo the folder differs: %q\n%s", left, errOut.String())
				}
			})
		}
	}
}
