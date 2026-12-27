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

// #491: mv, rm and the other commands whose rules read GNU options take any unambiguous
// prefix of a long option too, and the rules looked an option up by its full name, so an
// abbreviation was read as no option at all (#472 did cp, ln and install). Each line
// either asks (declined, nothing changes) or is undone to the byte. A real command runs
// each line, in a throwaway folder.
func TestAbbreviatedLongOptionsOfTheRestAreUndoneOrAsked(t *testing.T) {
	type row struct {
		line string
		ask  bool // the line cannot be read as one command, so it must ask
	}
	rows := []row{
		// Spelled in full: the controls, which the base already undoes.
		{"mv --target-directory=d a.txt", false},
		{"rm --recursive d", false},
		{"mkdir --parents new/deep/er", false},
		// The lines of the issue, and other prefixes of the same options.
		{"mv --target-dir=d a.txt", false},
		{"mv --target-d d a.txt", false},
		{"rm --recurs d", false},
		{"rm --rec d", false},
		{"mv --force --suff=.bak a.txt b.txt", false},
		{"mv --backup=simple --suffix .bak a.txt b.txt", false},
		// The same, for the other rules that read options by name.
		{"mkdir --par new/deep/er", false},
		{"uniq --skip-f 1 in.txt out.txt", false},
		{"uniq --skip-fields 1 in.txt out.txt", false},
		{"sort --outp=out.txt in.txt", false},
		{"sort --outp out.txt in.txt", false},
		{"truncate --siz 0 b.txt", false},
		{"truncate --size 0 b.txt", false},
		// A prefix that fits several options, or none, or an option the command does not
		// have: the system's own command may read it as anything, so the line asks.
		{"mv --n a.txt b.txt", true}, // --no-clobber, --no-copy, --no-target-directory
		{"mv --nonsense a.txt b.txt", true},
		{"rm --nonsense d", true},
		{"rm --no d", true},
		{"mkdir --nonsense new", true},
		{"uniq --nonsense in.txt out.txt", true},
		{"sort --nonsense -o out.txt in.txt", true},
		{"truncate --nonsense b.txt", true},
		{"touch --nonsense b.txt", true},
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, r := range rows {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~").Replace(r.line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never") // hermetic: no resolver process
				restFixture(t, dir)
				t.Chdir(dir)
				before := takeTree(t, dir)

				asked := 0
				server := scriptedOllamaServer(t, []string{r.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(string) bool { asked++; return false }
				runLoop(context.Background(), ollama.New(server.URL), "m", "change", confirm, &out, &errOut, journal)

				if r.ask && asked == 0 {
					t.Fatalf("the line was not asked about:\n%s", errOut.String())
				}
				if asked > 0 {
					if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
						t.Fatalf("declined, yet the folder changed: %q", d)
					}
					return
				}
				// Not asked: the line ran, and undo must put every byte back.
				if len(treesnap.Diff(before, takeTree(t, dir))) == 0 {
					t.Fatalf("the line did not run:\n%s", errOut.String())
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: ok=%v err=%v\nout=%s\nerr=%s", ok, err, out.String(), errOut.String())
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
					t.Errorf("after undo the folder differs: %q\n%s", d, errOut.String())
				}
			})
		}
	}
}

// restFixture builds the folders of the issue: d holds a file of the same name as a.txt,
// so moving a.txt into it overwrites.
func restFixture(t *testing.T, dir string) {
	t.Helper()
	put(t, filepath.Join(dir, "a.txt"), "top\n")
	put(t, filepath.Join(dir, "b.txt"), "bee\n")
	put(t, filepath.Join(dir, "d", "a.txt"), "old a\n")
	put(t, filepath.Join(dir, "d", "sub", "x"), "x\n")
	put(t, filepath.Join(dir, "in.txt"), "1 x\n2 x\n3 y\n")
	put(t, filepath.Join(dir, "out.txt"), "old out\n")
}
