package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #569: a loop's condition runs again after the body, in what the body left behind, so
// a write that was harmless the first time may land on a file the second time.
func TestALoopConditionIsReadAgainAfterTheBody(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "s"), "source\n")
		put(t, filepath.Join(dir, "o", "f"), "the user's\n")
	}
	lines := []string{
		"until cp s n/f; do ln -s o n; done",
		"while ! cp s n/f; do ln -s o n; done",
		"until echo x > n/f; do ln -s o n; done",
		"until tee n/f < s; do ln -s o n; done",
		"until mv s n/f; do ln -s o n; done",
		"until cp s n/f; do mv o n; done",
		"d=n; until cp s $d/f; do d=o; done",
	}
	askedOrUndone(t, setup, lines)
}

// A loop left by break, continue or return does not run its condition again, so what
// the body did must not be forgotten by reading it.
func TestALoopLeftEarlyKeepsWhatItsBodyDid(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "s"), "source\n")
		put(t, filepath.Join(dir, "keep"), "the user's\n")
		put(t, filepath.Join(dir, "o", "f"), "the user's too\n")
	}
	lines := []string{
		"while a=new; do a=keep; break; done; echo x > $a",
		"while d=n; do d=o; break; done; cp s $d/f",
		"while a=new; do a=keep; [ -f $a ] && break; done; echo x > $a",
		"while { test -e done && break; d=n; }; do d=o; touch done; done; echo x > $d/f",
		"for i in 1; do while a=new; do a=keep; continue 2; done; done; echo x > $a",
		"until d=n; test -e nothing; do d=o; break; done; cp s $d/f",
		"while a=new; do a=keep; break; done; unlink $a",
		"while mv new z || true; do mv keep new; break; done; unlink new",
		"for i in 1; do while mv new z || true; do mv keep new; continue 2; done; done; unlink new",
		"until mv new z; do mv keep new; break; done; unlink new",
		// Other ways of saying break, and of leaving.
		"while a=new; do a=keep; eval break; done; echo x > $a",
		"while a=new; do a=keep; command break; done; echo x > $a",
		"while a=new; do a=keep; b=break; $b; done; echo x > $a",
		"f() { while a=new; do a=keep; return; done; }; f; echo x > $a",
	}
	askedOrUndone(t, setup, lines)
}

// The condition read after the body may be skipped or fail. A move in it must not be
// taken for done, or removing the old name afterwards looks harmless while it still
// holds the file the body put there.
func TestAMoveInALoopConditionIsNotTakenForDone(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "s"), "source\n")
		put(t, filepath.Join(dir, "keep"), "the user's\n")
		put(t, filepath.Join(dir, "o", "f"), "the user's too\n")
	}
	askedOrUndone(t, setup, []string{
		"until test -e new || mv new z; do mv keep new; done; unlink new",
		"until test -e new || mv new z; do mv keep new; done; rm new",
		"while mv new nodir/x; test -z \"$q\"; do mv keep new; q=1; done; unlink new",
		"while test -z \"$q\" && { mv new z || true; }; do mv keep new; q=1; done; unlink new",
		"(while mv new z || true; do mv keep new; exit; done); unlink new",
		"(set -e; while mv new z || true; do mv keep new; false; done); unlink new",
		"while test -e go && mv m z; test -z \"$q\"; do mv o m; q=1; done; rm -rf m",
		// What the second reading finds still counts: here the second try moves.
		"d=zz/y; until mv keep $d; do d=o; done; echo x > o/keep",
	})
}

// The second reading of a condition sees a different tree from the first. A move it
// ends still needs the file's bytes kept, and a name it would make stand for
// something else is not known after the loop.
func TestASecondReadingThatChangesANameLosesNothing(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "s"), "source\n")
		put(t, filepath.Join(dir, "keep"), "the user's\n")
		put(t, filepath.Join(dir, "k2"), "two\n")
		put(t, filepath.Join(dir, "o", "f"), "the user's too\n")
	}
	askedOrUndone(t, setup, []string{
		"until test -e new || unlink new; do mv keep new; done; cp s new",
		"until test -e new || unlink new; do mv keep new; done; echo x >> new",
		"while test -e go && rm new; test -z \"$q\"; do mv keep new; q=1; done; echo x > new",
		"until test -e z || unlink z; do mv k2 z; done; cp s z",
		"until test -e z || rm z; do mv keep z; done; echo x > z",
		"until test -e z/k2 || unlink z/k2; do mkdir z; mv k2 z/; done; cp s z/k2",
		"until mv z n; do mv keep z; done; echo x > n",
		"until mv z n; do mv keep z; done; cp s n",
		"until mv z n; do mv keep z; done; unlink n",
		"until mv l n; do ln -s o l; done; cp s n/f",
		"while cd n; test -z \"$q\"; do ln -s o n; q=1; done; echo x > f",
		"b=new; while a=$b; test -z \"$q\"; do b=keep; q=1; done; echo x > $a",
		// A folder only the second try makes: the move after the loop goes into it.
		"until mkdir n; do rmdir n; done; mv keep n; echo x > n/keep",
		// The second try of the condition takes away a file the body made: what is
		// then moved or linked to the name is the person's.
		"until unlink n; test -e flag; do echo y > n; touch flag; done; mv -n keep n; echo x > n",
		"until unlink n; test -e flag; do echo y > n; touch flag; done; ln keep n; echo x > n",
		"until unlink n; test -e flag; do echo y > n; touch flag; done; ln -s keep n; echo x > n",
	})
}

// askedOrUndone runs each line in both modes, refusing whatever is asked, and fails
// unless every file is then as it was: the line did not run, or undo brought it back.
func askedOrUndone(t *testing.T, setup func(*testing.T, string), lines []string) {
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(mode+"/"+strings.NewReplacer(" ", "_", "/", "~").Replace(line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never")
				setup(t, dir)
				t.Chdir(dir)
				before := takeTree(t, dir)

				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				asked := false
				confirm := func(string) bool { asked = true; return false }
				runLoop(context.Background(), ollama.New(server.URL), "m", "go", confirm, &out, &errOut, journal)
				t.Logf("asked=%v changed=%v", asked, treesnap.Diff(before, takeTree(t, dir)))
				if !asked {
					if entry, ok, err := undo.PeekLastJournal(journal); err != nil || !ok {
						t.Fatalf("no journal entry: ok=%v err=%v", ok, err)
					} else if res := undo.ApplySafely(entry); len(res.Errs) != 0 || res.Aborted {
						t.Errorf("undo errors: %v (aborted %v)", res.Errs, res.Aborted)
					}
				}
				if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
					t.Errorf("left after asking or undo: %v\n%s", d, errOut.String())
				}
			})
		}
	}
}

// A line may name a file two ways, through a symlinked session folder or a link to
// a folder, and undo must still leave every file as it was. Reading a loop's
// condition twice does that, and so do lines with no loop.
func TestALineNamingAFileTwoWaysIsUndone(t *testing.T) {
	const plain, linked = false, true
	rows := []struct {
		line    string
		folders []bool
	}{
		{"until mv keep bak && touch keep; do sleep 1; done", []bool{linked}},
		{"until mv keep bak && echo x > keep; do sleep 1; done", []bool{linked}},
		{"until mv keep bak && cat s > keep; do sleep 1; done", []bool{linked}},
		{"until mv keep bak && tee keep < s; do sleep 1; done", []bool{linked}},
		{"until mv keep bak && cp s keep; do sleep 1; done", []bool{linked}},
		{"until mv keep bak && cp -n s keep; do sleep 1; done", []bool{linked}},
		{"while ! { mv keep bak && cp s keep; }; do break; done", []bool{linked}},
		{"until test -e keep && mv keep bak && cp s keep; do sleep 1; done", []bool{linked}},
		{"mv keep bak && cp s keep || { mv keep bak && cp s keep; }", []bool{linked}},
		{"until cp s n/f; do mv o n; done", []bool{plain, linked}},
		{"rm keep && touch keep || { mv keep bak && echo x > bak; }", []bool{linked}},
		{"mv keep bak && echo x > bak && ln -s o keep", []bool{linked}},
		{"echo x >> ld/f && ln -f k2 o/f", []bool{plain, linked}},
		{"cp s ld/f && ln -sf ld/f o/f", []bool{plain, linked}},
		// Two names of one file, which undo keeps together by what the trash holds.
		{"mv k2 keep; ln keep k2; mv k2 keep", []bool{linked}},
		{"for i in 1 2; do ln keep k2; mv k2 keep; done", []bool{linked}},
		{"mv ro h1; echo x > h1; mv ro h2", []bool{linked}},
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, row := range rows {
			for _, throughLink := range row.folders {
				name := mode + "/" + strings.NewReplacer(" ", "_", "/", "~").Replace(row.line)
				if throughLink {
					name += "/linked"
				}
				t.Run(name, func(t *testing.T) {
					base := t.TempDir()
					dir := filepath.Join(base, "real")
					t.Setenv("HOME", t.TempDir())
					t.Setenv("SYNAPSE_ANALYSIS", mode)
					t.Setenv("SYNAPSE_RESOLVE", "never")
					put(t, filepath.Join(dir, "s"), "source\n")
					put(t, filepath.Join(dir, "keep"), "the user's\n")
					put(t, filepath.Join(dir, "k2"), "two\n")
					put(t, filepath.Join(dir, "ro"), "read only\n")
					put(t, filepath.Join(dir, "o", "f"), "old\n")
					put(t, filepath.Join(dir, "h1"), "h\n")
					if err := errors.Join(
						os.Chmod(filepath.Join(dir, "ro"), 0o444),
						os.Link(filepath.Join(dir, "h1"), filepath.Join(dir, "h2")),
						os.Symlink("o", filepath.Join(dir, "ld")),
						os.Symlink(dir, filepath.Join(base, "link")),
					); err != nil {
						t.Fatal(err)
					}
					if throughLink {
						t.Chdir(filepath.Join(base, "link"))
					} else {
						t.Chdir(dir)
					}
					before := takeTree(t, dir)

					server := scriptedOllamaServer(t, []string{row.line, "DONE"})
					defer server.Close()
					var out, errOut bytes.Buffer
					journal := filepath.Join(t.TempDir(), "undo.log")
					// Asked or not, the line runs: the user says yes, and can still undo.
					asked := false
					confirm := func(string) bool { asked = true; return true }
					runLoop(context.Background(), ollama.New(server.URL), "m", "go", confirm, &out, &errOut, journal)
					t.Logf("asked=%v changed=%v", asked, treesnap.Diff(before, takeTree(t, dir)))
					if entry, ok, err := undo.PeekLastJournal(journal); err != nil || !ok {
						t.Fatalf("no journal entry: ok=%v err=%v", ok, err)
					} else if res := undo.ApplySafely(entry); len(res.Errs) != 0 || res.Aborted {
						t.Errorf("undo errors: %v (aborted %v)", res.Errs, res.Aborted)
					}
					if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
						t.Errorf("left after undo: %v\n%s", d, errOut.String())
					}
				})
			}
		}
	}
}
