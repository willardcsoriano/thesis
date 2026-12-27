package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/ollama"
)

// #415: the parser reads `f() { ...; } && f` as a function whose body is the whole
// list, so the call was never seen and the removal inside ran unasked, with undo
// unable to bring the file back. Bash defines f and then calls it. Each line asks, and
// declining leaves the file. The pattern list already asks for a plain rm, so the
// rows that fail without the fix use unlink, which the list does not name: only the
// analysis stands between that line and a silent deletion.
func TestFunctionDefinedInAListIsAskedNotRunSilently(t *testing.T) {
	for _, line := range []string{
		"f() { rm dir_a/item.txt; } && f",
		"true && f() { rm dir_a/item.txt; } && f",
		"f() { rm dir_a/item.txt; } || f",
		"function f { rm dir_a/item.txt; } && f",
		"f() { rm dir_a/item.txt; }; f", // the form that already asked
		"f() { unlink dir_a/item.txt; } && f",
		"true && f() { unlink dir_a/item.txt; } && f",
		"f() { unlink dir_a/item.txt; } || f",
		"function f { unlink dir_a/item.txt; } && f",
		"f() { unlink dir_a/item.txt; }; f",
	} {
		for _, mode := range []string{"strict", "capture"} {
			t.Run(mode+"/"+line, func(t *testing.T) {
				dir := t.TempDir()
				put(t, filepath.Join(dir, "dir_a", "item.txt"), "kept\n")
				t.Chdir(dir)
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				asked := false
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "remove it", func(string) bool { asked = true; return false }, &out, &errOut, journal)
				if !asked {
					t.Fatalf("the line ran without asking:\n%s", errOut.String())
				}
				if b, err := os.ReadFile(filepath.Join(dir, "dir_a", "item.txt")); err != nil || string(b) != "kept\n" {
					t.Errorf("declined, but item.txt = %q, %v", b, err)
				}
			})
		}
	}
}
