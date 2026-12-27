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

// #462: with SYNAPSE_ANALYSIS=off a write inside a command or process
// substitution is a write the line's own text does not show. Each line either
// has every file given back by undo, or the person is told before the line
// runs that undo cannot. The confirm approves, so the line really runs.
var offSubstitutionLines = []string{
	"x=$(cp a important); rm u",
	"x=$(echo new | tee important); rm u",
	"x=$(sed -i s/keep/lost/ important); rm u",
	"v=$(cp a important)",
	"rm u > >(rm a); sleep 1",
	"rm u <<< $(rm a)",
	"rm u <<< $(cp a important); rm important",
	"x=`cp a important`; rm u",
	"cat <(cp a important) > /dev/null; rm u",
	"rm u; echo $(cp a important)",
	"rm u; echo \"$(cp a important)\"",
}

func TestOffSubstitutionWriteIsUndoneOrSaidNotToBe(t *testing.T) {
	for i, line := range offSubstitutionLines {
		t.Run(strings.ReplaceAll(line, "/", "_"), func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := filepath.Join(t.TempDir(), "work")
			for name, content := range map[string]string{"important": "keep me\n", "a": "from a\n", "u": "u\n"} {
				put(t, filepath.Join(dir, name), content)
			}
			t.Chdir(dir)
			before := fileContents(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)

			if strings.Contains(errOut.String(), "undo will NOT") {
				return // the person was told, before the line ran
			}
			if got := fileContents(t, dir); len(got) == len(before) {
				same := true
				for k, v := range before {
					if got[k] != v {
						same = false
					}
				}
				if same {
					t.Fatalf("line %d did not change the folder, so the test proves nothing:\n%s", i, errOut.String())
				}
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("not warned and no journal entry: %v\n%s", err, errOut.String())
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
