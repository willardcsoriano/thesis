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
)

// noUndoWarning is how a question says that approving cannot be taken back.
const noUndoWarning = "undo will NOT be able to bring things back"

// loopShapeFolder holds what the lines of #575, #576 and #579 lose: an existing o/f,
// and a folder a line can rename before it fills it.
func loopShapeFolder(t *testing.T, dir string) {
	t.Helper()
	put(t, filepath.Join(dir, "s"), "new\n")
	put(t, filepath.Join(dir, "o", "f"), "old\n")
	put(t, filepath.Join(dir, "d", "g"), "g\n")
}

// loopShapeSession makes a session folder, reached through a symlink when linked,
// moves into it, and returns the folder itself.
func loopShapeSession(t *testing.T, linked bool, setup func(t *testing.T, dir string)) string {
	t.Helper()
	dir := t.TempDir()
	setup(t, dir)
	session := dir
	if linked {
		session = filepath.Join(t.TempDir(), "session")
		if err := os.Symlink(dir, session); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(session)
	return dir
}

// Each line must ask as one the analysis cannot follow, say that undo will not bring
// things back, and leave the folder alone when the answer is no. The analysis does not
// follow what a loop changes for its own later passes (#576), a move onto a folder the
// line has filled (#575), or where break and continue leave a loop (#579).
func TestLoopAndMoveShapesAsk(t *testing.T) {
	lines := []string{
		// #576
		"while :; do cp s n/f && break; ln -s o n; done",
		"until grep -q new n/f; do cp s n/f; ln -s o n; done",
		"until cp s n/f; do mv m n; ln -s o m; done",
		"until cp s n/f; do mv p n; mv o p; done",
		// continue comes back to the condition with what the body changed.
		"d=nodir/f; until cp s $d; do d=o/f; continue; done",
		"d=nodir/f; until cp s $d; do d=o/f; test -e s && continue; done",
		"d=nodir/f; until cp s $d; do d=o/f; command true; done",
		"d=nodir/f; until cp s $d && for i in 1; do true; done; do d=o/f; done",
		"until cp s n/f; do cd o; done",
		// #575
		"cp s n/f; mv o n",
		"touch n/f; mv o n",
		"echo x > n/f; mv o n",
		"cp s n/g; mv o n",
		"until cp s n/f; do mv o n; done",
		// The first move fails, and the line is read as if n/f were there.
		"mv s n/f; mv o n",
		// The filled folder is inside one the line renamed first.
		"mv d e; mv s e/n/f; mv o e/n; mv e/n/f t",
		// Only the first pass runs, so o/f is still there for the write.
		"for x in s o/f; do mv $x $x.b; break; done; echo x > o/f",
		"for x in s o/f; do mv $x $x.b; break; done; rm o/f",
		// #579
		"d=n; while true; do d=o/f; break; d=n; done; cp s $d",
		"d=n; for i in 1; do d=o/f; continue; d=n; done; cp s $d",
		"d=n; while true; do while true; do d=o/f; break 2; d=n; done; done; cp s $d",
		"d=n; until false; do d=o/f; break; d=n; done; cp s $d",
		"d=n; while true; do d=o/f; command break; d=n; done; cp s $d",
		"d=n; while true; do d=o/f; b=break; $b; d=n; done; cp s $d",
		"for x in o/f n; do d=$x; break; done; cp s $d",
		// #626: a break in the condition, or one that eval reads out of a backslash or
		// a quote.
		"d=n; while d=o/f; break; d=n; do :; done; cp s $d",
		"d=n; until d=o/f; break; d=n; do :; done; cp s $d",
		"d=n; while d=o/f; continue 2; d=n; do :; done; cp s $d",
		"d=n; for i in 1; do d=o/f; eval 'br\\eak'; d=n; done; cp s $d",
		"d=n; for i in 1; do d=o/f; eval br\\\\eak; d=n; done; cp s $d",
		"d=n; for i in 1; do d=o/f; eval 'b\"r\"eak'; d=n; done; cp s $d",
		"d=n; for i in 1; do d=o/f; eval \"b'r'eak\"; d=n; done; cp s $d",
		"d=n; for i in 1; do d=o/f; eval 'cont\\inue'; d=n; done; cp s $d",
	}
	for _, linked := range []bool{false, true} {
		for _, mode := range []string{"strict", "capture"} {
			for _, line := range lines {
				name := mode + "/" + strings.NewReplacer(" ", "_", "/", "~").Replace(line)
				if linked {
					name = "linked/" + name
				}
				t.Run(name, func(t *testing.T) {
					t.Setenv("HOME", t.TempDir())
					t.Setenv("SYNAPSE_ANALYSIS", mode)
					t.Setenv("SYNAPSE_RESOLVE", "never")
					dir := loopShapeSession(t, linked, loopShapeFolder)
					before := takeTree(t, dir)

					server := scriptedOllamaServer(t, []string{line, "DONE"})
					defer server.Close()
					var out, errOut, questions bytes.Buffer
					journal := filepath.Join(t.TempDir(), "undo.log")
					confirm := func(q string) bool { questions.WriteString(q + "\n"); return false }
					runLoop(context.Background(), ollama.New(server.URL), "m", "copy", confirm, &out, &errOut, journal)
					said := questions.String() + errOut.String()

					if !strings.Contains(said, cannotTell) || !strings.Contains(said, noUndoWarning) {
						t.Fatalf("not asked with the warning:\n%s", said)
					}
					if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
						t.Fatalf("declined, yet the folder changed: %q", d)
					}
				})
			}
		}
	}
}

// The asks above are for those shapes only: these loops and moves still run without
// one, and are undone to the byte.
func TestOrdinaryLoopsAndMovesDoNotAsk(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "s"), "new\n")
		put(t, filepath.Join(dir, "a.txt"), "a\n")
		put(t, filepath.Join(dir, "b.txt"), "b\n")
		put(t, filepath.Join(dir, "build", "out"), "o\n")
	}
	rows := []rareRow{
		{"for f in *.txt; do cp $f $f.bak; done", false},
		{"for f in *.txt; do mv $f $f.old; done", false},
		{"for i in 1 2; do mkdir -p out; cp s out/$i; done", false},
		{"for i in 1 2; do cp s c$i || break; done", false},
		{"for i in 1 2; do for j in 1; do break; done; cp s c$i; done", false},
		{"for i in 1 2; do cp s c$i; test -e s || continue; done", false},
		{"i=0; while test $i != x; do cp s c; i=x; done", false},
		{"until test -e c; do cp s c; done", false},
		{"mkdir -p dist; cp s dist/; mv build dist", false},
		{"cp s build/n; mv build dist", false},
		{"mv build dist; cp s dist/n", false},
	}
	runRareRows(t, setup, rows)
}

// An approved line of these shapes still keeps the copies of what was listed, so what
// the analysis did follow is still put back.
func TestApprovedLoopShapeKeepsItsCopies(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "s"), "new\n")
		put(t, filepath.Join(dir, "a.txt"), "a\n")
	}
	for _, mode := range []string{"strict", "capture"} {
		t.Run(mode, func(t *testing.T) {
			approveAskedAndUndo(t, mode, setup, "for i in 1; do cp s a.txt; break; cp s b; done")
		})
	}
}
