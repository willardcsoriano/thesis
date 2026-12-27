package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #472: cp, ln and install take any unambiguous prefix of a long option, and the
// analysis read an abbreviation as no option, so it analysed another command than the
// one that ran. Each line either asks (declined, nothing changes) or is undone to the
// byte. A real cp and ln run each line, in a throwaway folder.
func TestAbbreviatedLongOptionsAreUndoneOrAsked(t *testing.T) {
	type row struct {
		setup string // "A": a link to a folder copied over an existing one; "S": a link to replace; "N": "S" with a file in the linked folder
		line  string
		ask   bool // the line cannot be read as one command, so it must ask
	}
	rows := []row{
		// Spelled in full: the controls, which the base already undoes.
		{"A", "cp -r --dereference C D", false},
		{"S", "ln -sf --no-dereference a.txt lnk", false},
		{"S", "cp -r --dereference lnk out", false},
		// The lines of the issue, and other prefixes of the same options.
		{"A", "cp -r --deref C D", false},
		{"A", "cp -r --dere C D", false},
		{"A", "cp --recurs -L C D", false},
		{"A", "cp --recursive --derefer C D", false},
		{"S", "ln -sf --no-deref a.txt lnk", false},
		{"S", "ln --symb --forc --no-d a.txt lnk", false},
		// -n with a trailing slash still enters the folder: the link is written inside
		// it, over the file that is there, and undo must put that file back.
		{"N", "ln -sfn a.txt lnk/", false},
		{"N", "ln -sf --no-deref a.txt lnk/", false},
		{"N", "ln -snf a.txt lnk/", false},
		{"N", "ln -sf -n a.txt lnk/", false},
		{"N", "ln -sfnb a.txt lnk/", false},
		{"S", "ln -sfn a.txt lnk/", false},
		{"S", "cp -r --deref lnk out", false},
		// A prefix that takes a value, written with = and with the value as the next word.
		{"S", "mkdir out && cp -r --target-dir=out a.txt", false},
		{"S", "mkdir out && cp -r --target-d out a.txt", false},
		{"S", "mkdir out && install --target-dir=out a.txt", false},
		{"S", "ln -s --target-dir=. a.txt lnk2", false},
		// A prefix that fits several options, or none: git's cp would stop, another
		// might not, so the line asks.
		{"S", "cp --re a.txt b.txt", true},
		{"S", "cp --nonsense a.txt b.txt", true},
		{"S", "ln --s a.txt b.txt", true},
		{"S", "install --not-an-option a.txt b.txt", true},
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, r := range rows {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~").Replace(r.line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never") // hermetic: no resolver process
				abbrevFixture(t, dir, r.setup)
				t.Chdir(dir)
				before := takeTree(t, dir)

				asked := 0
				server := scriptedOllamaServer(t, []string{r.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(string) bool { asked++; return false }
				runLoop(context.Background(), ollama.New(server.URL), "m", "copy", confirm, &out, &errOut, journal)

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

// abbrevFixture builds the folders of the issue: A is a link to a folder that is copied
// over an existing one holding a file of the same name; S is a link and a plain file.
func abbrevFixture(t *testing.T, dir, setup string) {
	t.Helper()
	switch setup {
	case "A":
		put(t, filepath.Join(dir, "dir_c", "f"), "f\n")
		put(t, filepath.Join(dir, "dir_c", "sub", "g"), "g\n")
		put(t, filepath.Join(dir, "D", "C", "keep"), "keep\n")
		put(t, filepath.Join(dir, "D", "C", "f"), "oldf\n")
		if err := os.Symlink("dir_c", filepath.Join(dir, "C")); err != nil {
			t.Fatal(err)
		}
	case "S", "N":
		if setup == "N" {
			put(t, filepath.Join(dir, "dir_b", "a.txt"), "precious\n")
		}
		put(t, filepath.Join(dir, "dir_b", "item.txt"), "b\n")
		put(t, filepath.Join(dir, "a.txt"), "top\n")
		if err := os.Symlink("dir_b", filepath.Join(dir, "lnk")); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unknown setup %q", setup)
	}
}
