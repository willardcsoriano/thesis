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

// #473: a copy that makes backups puts the old file at name~ before it replaces it, and
// an older name~ is overwritten for it. The analysis recorded the backup only for the
// top-level destination, so a recursive copy lost the older backup of every file below
// it (and left the new ones behind). Each line either asks (declined, nothing changes)
// or is undone to the byte. Real cp, mv, ln and install run each line, in a throwaway
// folder that already holds an older backup for every name the line replaces.
func TestBackupsOverwritingAnOlderBackupAreUndoneOrAsked(t *testing.T) {
	type row struct {
		line string
		ask  bool // the line cannot be read, so it must ask
	}
	rows := []row{
		// The lines of the issue.
		{"cp -rb dir_c D", false},
		{"cp -rHb C D", false},
		// A top-level destination: the base already records it (controls).
		{"cp -b a.txt D/dir_c/f", false},
		{"mv -b a.txt D/dir_c/f", false},
		{"install -b a.txt D/dir_c/f", false},
		{"ln -sfb a.txt D/dir_c/f", false},
		{"cp -b a.txt D/dir_c", false},
		// The neighbours that make a backup of every file below the destination.
		{"cp -r --backup dir_c D", false},
		{"cp -r --backup=simple dir_c D", false},
		{"cp -r --backup=numbered dir_c D", false},
		{"cp -r --backup=existing dir_c D", false},
		{"cp -rb -S .bak dir_c D", false},
		{"cp -rb --suffix=.bak dir_c D", false},
		{"cp -rb --suffix .bak dir_c D", false},
		{"cp -rab dir_c D", false},
		{"cp -rb dir_c/. D/dir_c", false},
		{"cp -rb dir_c a.txt D", false},
		{"cp -rb -t D dir_c", false},
		{"cp -rb --target-directory=D dir_c", false},
		{"cp -rb dir_c D && cp -rb dir_c D", false},
		// mv, ln and install, with and without -f, into a folder, and numbered.
		{"ln -sb a.txt D/dir_c/f", false},
		{"ln -sb a.txt D", false},
		{"install -b a.txt D", false},
		{"mv -b a.txt D", false},
		{"mv --backup=numbered a.txt D", false},
		{"mv -bS .bak a.txt D/dir_c/f", false},
		{"cp -rbS.bak dir_c D", false},
		{"cp -rbS .bak dir_c D", false},
		// An abbreviation mv is not asked to expand: it asks.
		{"mv --back a.txt D", true},
		{"mv --suf=.bak -b a.txt D", true},
		// No backup asked for: the backup option is overridden by none, or absent.
		{"cp -r --backup=none dir_c D", false},
		{"cp -rb --backup=none dir_c D", false},
		{"cp -r dir_c D", false},
		// Abbreviations (read in full since #472).
		{"cp -r --back dir_c D", false},
		{"cp -r --backup=num dir_c D", false},
		{"cp -r --suffix=.bak --backup dir_c D", false},
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, r := range rows {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~").Replace(r.line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never") // hermetic: no resolver process
				backupFixture(t, dir)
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

// backupFixture builds the folders of the issue: dir_c copied over D/dir_c, which holds
// the older copy of each file and an older backup of it under every suffix and numbering
// the lines use; C is a link to dir_c, with the same below D/C.
func backupFixture(t *testing.T, dir string) {
	t.Helper()
	put(t, filepath.Join(dir, "a.txt"), "top\n")
	put(t, filepath.Join(dir, "dir_c", "f"), "f\n")
	put(t, filepath.Join(dir, "dir_c", "sub", "g"), "g\n")
	for _, base := range []string{"D/dir_c", "D/C"} {
		for _, name := range []string{"f", "sub/g"} {
			p := filepath.Join(dir, base, name)
			put(t, p, "old"+name+"\n")
			for _, suf := range []string{"~", ".bak", ".~1~", ".~2~"} {
				put(t, p+suf, "precious"+suf+"\n")
			}
		}
	}
	put(t, filepath.Join(dir, "D", "a.txt"), "olda\n")
	put(t, filepath.Join(dir, "D", "a.txt~"), "precious a\n")
	if err := os.Symlink("dir_c", filepath.Join(dir, "C")); err != nil {
		t.Fatal(err)
	}
}
