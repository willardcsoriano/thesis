package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// bash keeps these names as written, so what rm removes under them is saved and
// put back with no warning. The check for a tilde after = or : belongs to
// `git clean` alone (#485, #503 review).
func TestRemovingATildeNamedFileIsUndone(t *testing.T) {
	for _, line := range []string{
		"cd sub && rm ./a=~",
		"cd sub && rm a:~",
		"cd sub && rm x-y=~",
		"cd sub && rm ./x:~",
		"cd sub; rm ./a=~",
		"cd sub && rm -- x-y=~",
		"cd sub && rm *:~",
		"cd sub && rm *=~",
		"(cd sub && rm ./a=~)",
		"rm -rf 'z:~' && rm ./a=~",
		"cd x:~ && rm f",
		"cd ./y=~ && rm f",
		"cd x:~; rm f",
		"command cd x:~ && rm f",
	} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := filepath.Join(t.TempDir(), "work")
			for _, name := range []string{"a=~", "z:~", "sub/a=~", "sub/a:~", "sub/x-y=~", "sub/x:~", "x:~/f", "y=~/f"} {
				put(t, filepath.Join(dir, name), "content of "+name+"\n")
			}
			t.Chdir(dir)
			before := fileContents(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
			if len(fileContents(t, dir)) == len(before) {
				t.Fatalf("the line removed nothing:\n%s", errOut.String())
			}
			if strings.Contains(errOut.String(), "undo will NOT") {
				t.Errorf("warned that undo will not restore:\n%s", errOut.String())
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			after := fileContents(t, dir)
			for name, want := range before {
				if got, ok := after[name]; !ok || got != want {
					t.Errorf("%s after undo = %q (there: %v), want %q", name, got, ok, want)
				}
			}
		})
	}
}
