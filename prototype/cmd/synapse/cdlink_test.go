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

// A file removed through a link, on a line that also removes the link, used to
// be left out of the pre-run save: it was listed under the link's name, and a
// listed path is taken to cover what is under it, but saving a link saves
// nothing under it. Saving from every folder the line reaches (#542) lists the
// link on lines where its rm runs elsewhere or not at all. The same held for a
// link inside a listed folder. Each line is run
// through the loop and approved, then undone: every file and link must be back
// as it was, unless the person was told undo would not work.
func TestFileRemovedThroughALinkTheLineAlsoRemoves(t *testing.T) {
	for _, line := range []string{
		"rm ln/f; cd sub; rm -f ln; cd -",
		"rm ln/*; cd sub; rm -f ln; cd ..",
		"rm ln/f; cd sub; rm ln; cd nothere",
		"rm ln/f; cd sub; rm ln; cd $nope",
		"rm ln/f; cd sub; rm ln; false && cd ..",
		"rm ln/f; cd sub; rm -f ln; . /dev/null",
		"rm ln/f && cd sub && rm -f ln && cd ..",
		"rm ln/f; cd sub; rm -r ln; case x in y) cd ..;; esac",
		"pushd . >/dev/null; rm ln/f; cd sub; rm -f ln; popd >/dev/null",
		// The link itself removed, with no folder change.
		"rm ln/f; rm ln",
		"rm ln/f; rm -r ln",
		"rm ln/f; true | rm ln",
		"rm ln; rm d/f",
		"true; rm ln/f; if false; then cd sub; rm ln; fi",
		// A link to the link.
		"rm two/f; rm ln",
		"rm two/f; rm two ln",
		// The link is inside a listed folder, which is saved with the link
		// and nothing behind it.
		"rm dd/ln2/f; cd sub; rm -r dd; cd -",
		"rm dd/ln2/f; cd sub; rm -rf dd; cd nothere",
		"rm dd/ln2/f; cd sub; rm -r dd; false && cd ..",
		"rm dd/ln2/f; rm -r dd",
		"rm dd/ln2/*; rm -rf dd/",
	} {
		for _, mode := range []string{"strict", "capture", "off"} {
			t.Run(mode+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "d", "f"), "content of d/f\n")
				put(t, filepath.Join(dir, "d", "g"), "content of d/g\n")
				put(t, filepath.Join(dir, "dd", "h"), "content of dd/h\n")
				if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
					t.Fatal(err)
				}
				links := map[string]string{"ln": "d", "two": "ln", "dd/ln2": "../d"}
				for name, to := range links {
					if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
						t.Fatal(err)
					}
				}
				t.Chdir(dir)
				before := fileContents(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

				if mode != "off" && strings.Contains(errOut.String(), "undo will NOT") {
					return // asked, with the warning: nothing is promised
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
				}
				undoErrs := undo.ApplySafely(entry)
				after := fileContents(t, dir)
				for name, want := range before {
					if got, ok := after[name]; !ok || got != want {
						t.Errorf("%s not restored by undo %v\n%s", name, undoErrs, errOut.String())
					}
				}
				for name, to := range links {
					if got, err := os.Readlink(filepath.Join(dir, name)); err != nil || got != to {
						t.Errorf("%s is not the link to %s after undo: %q %v %v", name, to, got, err, undoErrs)
					}
				}
			})
		}
	}
}
