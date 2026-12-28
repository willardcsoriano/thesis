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
	for _, c := range []struct {
		line string
		// quiet is a line the copy covers whole: it needs no warning, so a
		// warning there would be false.
		quiet bool
	}{
		{"truncate -s0 a && truncate -s0 important", false},
		{"sed -i d a; sed -i d important", false},
		{"cp important a; cp a sub/a", false},
		{"truncate -s0 sub/a && x=$(sed -i d a)", false},
		// A read-only sed before the one that edits in place, and lines split by a
		// newline or held in substitutions, which Backup reads one by one.
		{"sed -n p a; sed -i d a", true},
		// The same, with a second overwrite after it: the line holds two, so the
		// question must warn, and the file main saved (important) stays saved.
		{"sed -n p a; sed -i d a && tee important < sub/a", false},
		{"sed -n p a; sed -i d a && truncate -s0 important", false},
		{"truncate -s0 a\ntruncate -s0 important", false},
		{"echo $(truncate -s0 a) $(truncate -s0 important)", true}, // Backup reads each substitution
		// A backslash continuation keeps the command whole, so it is still read
		// and saved.
		{"sed -i s/a/z/ \\\n a", true},
		{"sed -i -e s/a/z/ \\\n -e s/z/y/ \\\n a", true},
		{"truncate -s 0 \\\n a", true},
		{"cp important \\\n a", true},
		// An escaped quote opens no string, so two commands stay two.
		{"sed -i s/a/\\\"/ a ; sed -i s/important/\\\"/ important", false},
		{"sed -i s/a/\\'/ a && sed -i s/sub/\\'/ sub/a", false},
		// A second line that writes a file the copy of the first line's command
		// does not name: the readers run on over the newline, so the later line's
		// file is the one saved, as on main.
		{"cp a new\ngzip important", false},
		{"truncate -s0 new\ngzip important", false},
		{"tee a < sub/a\nperl -pi -e s/important/gone/ important", false},
		// One overwrite, or one of each kind, is saved whole.
		{"truncate -s0 important", true},
		{"cp important a && echo x | tee sub/a", true},
	} {
		line := c.line
		t.Run(strings.NewReplacer("/", "_", " ", "_", "\n", "<LF>").Replace(line), func(t *testing.T) {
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
			warned := strings.Contains(errOut.String(), "undo will NOT")
			if warned && c.quiet {
				t.Errorf("%q was saved whole but the question said undo will NOT bring files back\n%s", line, errOut.String())
			}
			if warned {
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
