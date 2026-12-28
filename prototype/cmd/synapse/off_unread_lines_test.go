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

// #550, #568: with SYNAPSE_ANALYSIS=off the copy made before the line is read
// from the line's text, and some spellings made it read a different file than
// bash runs, or none at all. A carriage return is not a separator to the reader but a name to
// bash's rm, and a ~ after = or : is expanded by bash, so a cd to such a word
// fails and the line runs in the starting folder. Each line either has every
// file given back by undo, or the person is told before it runs that undo will
// not bring them back. After a cd, the operands of cp, mv, ln, truncate, sed -i
// and tee are not in the starting folder (#568), and an mv or a forced ln onto
// a file that is there replaces it. The confirm approves, so the line really runs.
var offUnreadLines = []string{
	"cd sub && truncate -s0 a:~",
	"cd sub && cp ../keep a:~",
	"cd sub && mv ../keep a:~",
	"rm f\r\necho done",
	"cd y=~; git clean -fdx",
	// Control: the same shape with no carriage return.
	"rm f\necho done",
	// #568: a writer after a cd, and a replacement the line does not name.
	"cd sub && truncate -s0 a",
	"cd sub && cp ../keep a",
	"cd sub && mv ../keep a",
	"cd sub && sed -i s/sub/x/ a",
	"cd sub && echo x | tee a",
	"cd sub && ln -sf ../keep a",
	"cd sub && cp -t . ../keep",
	"mv keep u",
	"ln -sf keep u",
}

func TestOffLinesTheReaderCannotFollowAreUndoneOrSaidNotToBe(t *testing.T) {
	for _, line := range offUnreadLines {
		t.Run(strings.NewReplacer("/", "_", "\r", "<CR>", "\n", "<LF>").Replace(line), func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := filepath.Join(t.TempDir(), "work")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			runGit(t, dir, "init", "-q")
			put(t, filepath.Join(dir, "tracked"), "t\n")
			runGit(t, dir, "add", "tracked")
			runGit(t, dir, "commit", "-q", "-m", "x")
			files := map[string]string{
				"keep": "keep me\n", "f": "f\n", "f\r": "f cr\n", "u": "u\n", "v/w": "w\n",
				"sub/a": "sub a\n", "sub/a:~": "sub a tilde\n", "y=~/z": "z\n",
			}
			for name, content := range files {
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
