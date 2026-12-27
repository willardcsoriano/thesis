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

// rareRow is one line of an issue that #552 answers with a rule.
type rareRow struct {
	line string
	ask  bool // the line must be asked about as one the analysis cannot read
}

// cannotTell is how a question says the analysis does not know what a line would do. An
// ordinary overwrite or delete is asked about too, without it.
const cannotTell = "I can't tell "

// runRareRows runs each line in a throwaway folder with the analysis strict and capture.
// A line to be asked about is declined and must leave the folder alone. Any other runs,
// approved where it is destructive in the ordinary way, and is undone to the byte.
func runRareRows(t *testing.T, setup func(t *testing.T, dir string), rows []rareRow) {
	t.Helper()
	for _, mode := range []string{"strict", "capture"} {
		for _, r := range rows {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~").Replace(r.line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never") // hermetic: no resolver process
				setup(t, dir)
				t.Chdir(dir)
				before := takeTree(t, dir)

				server := scriptedOllamaServer(t, []string{r.line, "DONE"})
				defer server.Close()
				var out, errOut, questions bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(q string) bool { questions.WriteString(q + "\n"); return !r.ask }
				runLoop(context.Background(), ollama.New(server.URL), "m", "copy", confirm, &out, &errOut, journal)
				said := questions.String() + errOut.String()

				if r.ask != strings.Contains(said, cannotTell) {
					t.Fatalf("asked as one the analysis cannot read = %v, want %v:\n%s", !r.ask, r.ask, said)
				}
				if r.ask {
					if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
						t.Fatalf("declined, yet the folder changed: %q", d)
					}
					return
				}
				if len(treesnap.Diff(before, takeTree(t, dir))) == 0 {
					t.Fatalf("the line did not run:\n%s", said)
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: ok=%v err=%v\nout=%s\n%s", ok, err, out.String(), said)
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
					t.Errorf("after undo the folder differs: %q\n%s", d, said)
				}
			})
		}
	}
}

// #491: a shortened long option was read as no option, so another command than the one
// that runs was analysed.
func TestShortenedLongOptionsAskOrUndo(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "a.txt"), "a\n")
		put(t, filepath.Join(dir, "b.txt"), "b\n")
		put(t, filepath.Join(dir, "d", "x"), "x\n")
	}
	runRareRows(t, setup, []rareRow{
		{"mv --target-dir=d a.txt", true},
		{"mv --no-t a.txt b.txt", true},
		{"sort --outp=b.txt a.txt", true},
		{"sed --in-pl s/a/b/ a.txt", true},
		{"echo a.txt | xargs sed --in-pl s/a/b/", true},
		{"rm --recurs d", false}, // rm reads every prefix of --recursive
		{"mv --target-directory=d a.txt", false},
	})
}

// #473: a backup option overwrote an older backup, or made one the undo did not know.
func TestBackupOptionsAsk(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "dir_c", "f"), "f\n")
		put(t, filepath.Join(dir, "D", "dir_c", "f"), "oldf\n")
		put(t, filepath.Join(dir, "D", "dir_c", "f~"), "precious\n")
		put(t, filepath.Join(dir, "D", "C", "f"), "oldc\n")
		put(t, filepath.Join(dir, "D", "C", "f~"), "precious\n")
		put(t, filepath.Join(dir, "a.txt"), "a\n")
		put(t, filepath.Join(dir, "b.txt"), "b\n")
		put(t, filepath.Join(dir, "b.txt~"), "older\n")
		if err := os.Symlink("dir_c", filepath.Join(dir, "C")); err != nil {
			t.Fatal(err)
		}
	}
	rows := []rareRow{{"cp -r dir_c D", false}, {"cp a.txt b.txt", false}}
	for _, line := range []string{
		"cp -rb dir_c D",
		"cp -rHb C D",
		"cp -b a.txt b.txt",
		"cp --backup=simple a.txt b.txt",
		"cp -b -S .bak a.txt b.txt",
		"cp --suffix=.bak a.txt b.txt",
		"mv -b a.txt b.txt",
		"mv --backup=numbered a.txt b.txt",
		"ln -b a.txt b.txt",
		"ln -sfb a.txt b.txt",
		"install -b a.txt b.txt",
	} {
		rows = append(rows, rareRow{line, true})
	}
	// A shortened backup option is asked about as a shortened one by mv, whose rule reads
	// full names only, and as a backup by cp, which expands it.
	rows = append(rows, rareRow{"cp --back a.txt b.txt", true}, rareRow{"mv --suff=.bak a.txt b.txt", true})
	runRareRows(t, setup, rows)
}
