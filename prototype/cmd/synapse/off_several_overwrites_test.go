package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #589: with SYNAPSE_ANALYSIS=off a line that overwrites more than one file
// asks, and the copy made before it holds only the first command of each
// shape. Each line either has every file given back by undo, or the person is
// told before it runs that undo will not bring them back. The confirm
// approves, so the line really runs.
func TestOffSeveralOverwritesAreUndoneOrSaidNotToBe(t *testing.T) {
	for _, line := range []string{
		"truncate -s0 a && truncate -s0 important",
		"sed -i d a; sed -i d important",
		"cp important a; cp a sub/a",
		"truncate -s0 sub/a && x=$(sed -i d a)",
		// Control: one overwrite is saved and given back, with no warning needed.
		"truncate -s0 important",
	} {
		t.Run(strings.NewReplacer("/", "_", " ", "_").Replace(line), func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := filepath.Join(t.TempDir(), "work")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			runGit(t, dir, "init", "-q")
			for name, content := range map[string]string{"a": "a\n", "important": "important\n", "sub/a": "sub a\n"} {
				put(t, filepath.Join(dir, name), content)
			}
			t.Chdir(dir)
			before := fileContents(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { asked = true; return true }, &out, &errOut, journal)
			if !asked {
				t.Fatalf("%q did not ask", line)
			}
			if strings.Contains(errOut.String(), "undo will NOT") {
				return // the person was told, before the line ran
			}
			if entry, ok, err := undo.PeekLastJournal(journal); err == nil && ok {
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
			}
			after := fileContents(t, dir)
			for name, want := range before {
				if strings.HasPrefix(name, ".git/") {
					continue
				}
				if got, ok := after[name]; !ok || got != want {
					t.Errorf("%q after the line and undo = %q (there: %v), want %q\n%s", name, got, ok, want, errOut.String())
				}
			}
		})
	}
}
