package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/ollama"
)

// A redirect on the end of a command must not stop the file the command
// overwrites or removes from being captured (list path).
func TestApprovedCommandWithARedirectIsUndone(t *testing.T) {
	for _, c := range []struct{ line, file, was string }{
		{"cp a b 2>/dev/null", "b", "b"},
		{"sed -i s/a/z/ a 2>/dev/null", "a", "a"},
		{"rm a 2>/dev/null", "a", "a"},
		{"xargs -I{} rm {} <<< a", "a", "a"},
		{"bash -o pipefail -c 'date > a'", "a", "a"},
		{"bash <<< 'date > a'", "a", "a"},
		{`eval date \> a`, "a", "a"},
		{"flock l -c 'date > a'", "a", "a"},
		{"sed -i s/a/z/ b > a", "a", "a"},
	} {
		t.Run(c.line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := t.TempDir()
			for _, name := range []string{"a", "b"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(dir)

			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{c.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			yes := func(string) bool { asked = true; return true }
			if code := runLoop(context.Background(), ollama.New(server.URL), "m", "task", yes, &out, &errOut, journal); code != 0 {
				t.Fatalf("exit %d; stderr:\n%s", code, errOut.String())
			}
			if got, err := os.ReadFile(c.file); !asked || (err == nil && string(got) == c.was) {
				t.Fatalf("asked=%v; %s is %q, so the command did not run", asked, c.file, got)
			}
			if code := runUndo(yes, true, &out, &errOut, journal, nil, ""); code != 0 {
				t.Fatalf("undo exit %d; stderr:\n%s", code, errOut.String())
			}
			if got, err := os.ReadFile(c.file); err != nil || string(got) != c.was {
				t.Errorf("after undo %s = %q (%v), want %q; stderr:\n%s", c.file, got, err, c.was, errOut.String())
			}
		})
	}
}
