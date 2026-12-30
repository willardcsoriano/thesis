package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #635: a curl that sends was marked as beyond restoring, and that dropped the
// copies of every other change on its line. A real shell and curl run each line.
func TestLineThatSendsWithCurlKeepsTheCopiesOfItsFileChanges(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("reply\n"))
	}))
	defer remote.Close()
	lines := []string{
		"sort -o a.txt n.txt; curl -s -d x=1 URL",
		"curl -s -d x=1 URL; sort -o a.txt n.txt",
		"sort -o a.txt n.txt && curl -s -T n.txt URL",
		"echo new > a.txt; curl -s -X DELETE URL",
		"curl -s -d x=1 -o a.txt URL",
		"curl -s --json {} -D a.txt URL",
		"sed -i s/keep/x/ a.txt; curl -s -F f=@n.txt URL",
	}
	for _, policy := range []string{"strict", "capture"} {
		for _, shape := range lines {
			t.Run(policy+"/"+shape, func(t *testing.T) {
				line := strings.ReplaceAll(shape, "URL", remote.URL)
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "a.txt"), "keep\n")
				put(t, filepath.Join(dir, "n.txt"), "2\n1\n")
				t.Chdir(dir)
				before := treeShape(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				asked := false
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { asked = true; return true }, &out, &errOut, journal)

				if !asked {
					t.Errorf("a line that sends ran without asking\n%s", errOut.String())
				}
				if strings.Join(treeShape(t, dir), "\n") == strings.Join(before, "\n") {
					t.Fatalf("the line changed nothing, so it tests nothing\n%s", errOut.String())
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("the line changed the tree and left no journal entry: %v\n%s", err, errOut.String())
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				if got, want := strings.Join(treeShape(t, dir), "\n"), strings.Join(before, "\n"); got != want {
					t.Errorf("tree after undo differs\nwant:\n%s\ngot:\n%s\n%s", want, got, errOut.String())
				}
			})
		}
	}
}
