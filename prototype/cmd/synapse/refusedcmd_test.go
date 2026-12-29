package main

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/effects"
	"synapseos/internal/ollama"
	"synapseos/internal/testenv"
	"synapseos/internal/undo"
)

// #641, #642, #643: a mkdir, mv, cp or ln that is refused changes nothing, and was read
// as done. The folder taken to be there was missing, so the next move renamed a file and
// the one after overwrote it, with nothing said. A real shell runs each line.
func TestRefusedCommandIsNotReadAsDone(t *testing.T) {
	// Each of these names a command that is refused.
	refused := []string{
		// #641: cp and mv refuse the option.
		"cp -X -r e new; mv a new; mv b new",
		"cp -r --preserve=zz e new; mv a new; mv b new",
		"cp -r -q e new; mv a new; mv b new",
		"mv -q e new; mv a new; mv b new",
		"mv --help e new; mv a new; mv b new",
		"mv --update=zz e new; mv a new; mv b new",
		"mv --verbose=1 e new; mv a new; mv b new",
		"mv -b -n e new; mv a new; mv b new",
		"cp -r -s -l e new; mv a new; mv b new",
		"mv -t e -T new; mv a new; mv b new",
		"cp -e new; mv a new; mv b new",
		// #642: mkdir refuses the option or the path.
		"mkdir --parents=x new; mv a new; mv b new",
		"mkdir --verbose=1 new; mv a new; rm new",
		"mkdir --parents= new; mv a new; mv b new",
		"mkdir new --verbose=x; mv a new; mv b new",
		"mkdir x/../new; mv a new; mv b new",
		"mkdir a/../new; mv a new; rm new",
		"mkdir -v x/y/../../new; mv a new; mv b new",
		"mkdir -p a/../new; mv a new; mv b new",
		"mkdir new/.; mv a new; mv b new",
		"mkdir ./new/./; mv a new; mv b new",
		"mkdir " + strings.Repeat("n", 300) + " new; mv a new; mv b new",
		// #643: the move or copy itself cannot be done.
		"mv e x/y; mkdir x; mv a x/y; mv b x/y",
		"mv e b; mv a b; mv e/f b",
		"mv nope e new; mv a new; mv b new",
		"mv a b new; mv a new; mv b new",
		"mv e e/new; mv a e/new; mv b e/new",
		"mv .. new; mv a new; mv b new",
		"mv a new/; mv b new",
		"mv e/f/ new; mv a new; mv b new",
		"mv e/. new; mv a new; mv b new",
		"cp -r e b; mv a b",
		"ln e new; mv a new; mv b new",
		"ln -s '' new; mv a new; mv b new",
		"ln -r e new; mv a new; mv b new",
		"true && touch new; mv e new; mv a new; mv b new",
		"mv e ro/new; mv a new; mv b new",
		// The line already moved the source away, or removed it.
		"mv e new; mv e new2; mv a new2; mv b new2",
		"cp -r e new; rm -r e; cp -r e new2; mv a new2; mv b new2",
		"mv e/f g; mv e/f new; mv a new; mv b new",
		// #587: a link onto a name the line makes only where an earlier part ran.
		"false && touch z; ln -s b z; cp a z",
		"until test -e z && cp a z; do ln -s b z; done",
		"false && touch z; cp -s $PWD/b z; cp a z",
	}
	// Nothing in these can be refused, so they are not asked about, and undo restores.
	plain := []string{
		"mkdir new; mv a new",
		"mkdir -p new/sub; mv a new",
		"mkdir -m 755 -v new; mv a new",
		"cp -r e new; mv a new",
		"cp -a e new; mv b new",
		"cp -r --preserve=mode,timestamps e new; mv a new",
		"mv -v e new; mv a new",
		"mv -t e a b",
		"mv a b e",
		"mv e/f e/g",
		"cp a e/",
		// The rules already take cp without -r to leave the folder out.
		"cp e new; mv a new; mv b new",
		"ln -s ../a e/l; mv b e",
		"ln a c; mv b e",
		// A symbolic link may name what is gone.
		"mv a c; ln -s a l; mv b e",
		// A link onto a file that is there is refused whatever the line does.
		"ln -s a b; mv a e",
		// A forced link replaces what the line made.
		"touch z && ln -sf b z",
		// The line put a link at the name it took away, and moves that.
		"ln -sf e/f a && mv a new",
	}
	// A refused command that is the whole line changes nothing, and there is no rest of
	// the line to misread, so it is not asked about and leaves nothing to undo.
	alone := []string{
		"cp -X -r e new",
		"mv -q e new",
		"mkdir x/../new",
		"mkdir --parents=x new",
		"mv a b new",
		"mv e e/new",
		"ln e new",
		"mv e ro/new",
	}
	checkRefusedRows(t, refused, plain, alone)
}

// checkRefusedRows runs each line in a real shell, in the strict and capture modes,
// with every question approved. A refused line must warn that undo will not bring
// things back. A plain line must not warn, and undo must put the folder back. A line
// in alone must not warn, must leave nothing to undo, and must change nothing.
func checkRefusedRows(t *testing.T, refused, plain, alone []string) {
	t.Helper()
	for _, policy := range []string{"strict", "capture"} {
		for _, rows := range []struct {
			lines []string
			plain bool
			alone bool
		}{{refused, false, false}, {plain, true, false}, {alone, true, true}} {
			for _, line := range rows.lines {
				t.Run(policy+"/"+line, func(t *testing.T) {
					t.Setenv("HOME", t.TempDir())
					t.Setenv("SYNAPSE_ANALYSIS", policy)
					dir := filepath.Join(t.TempDir(), "work")
					put(t, filepath.Join(dir, "e", "f"), "E\n")
					put(t, filepath.Join(dir, "a"), "A\n")
					put(t, filepath.Join(dir, "b"), "B\n")
					put(t, filepath.Join(dir, "ro", "keep"), "R\n")
					locked := filepath.Join(dir, "ro")
					if err := os.Chmod(locked, 0o555); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { os.Chmod(locked, 0o755) })
					t.Chdir(dir)
					before := treeShape(t, dir)
					journal := filepath.Join(t.TempDir(), "undo.log")
					server := scriptedOllamaServer(t, []string{line, "DONE"})
					defer server.Close()
					var out, errOut bytes.Buffer
					runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

					warned := strings.Contains(errOut.String(), "undo will NOT")
					if !rows.plain {
						if !warned {
							t.Errorf("no warning:\n%s", errOut.String())
						}
						return
					}
					if warned {
						t.Fatalf("warned about a line nothing in it can refuse:\n%s", errOut.String())
					}
					entry, ok, err := undo.PeekLastJournal(journal)
					if rows.alone {
						if ok {
							t.Errorf("a refused command left an undo entry: %+v", entry)
						}
						if got, want := strings.Join(treeShape(t, dir), "\n"), strings.Join(before, "\n"); got != want {
							t.Errorf("a refused command changed the tree\nwant:\n%s\ngot:\n%s", want, got)
						}
						return
					}
					if err != nil || !ok {
						t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
					}
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
					if got, want := strings.Join(treeShape(t, dir), "\n"), strings.Join(before, "\n"); got != want {
						t.Errorf("tree after undo differs\nwant:\n%s\ngot:\n%s", want, got)
					}
				})
			}
		}
	}
}

// A git mv that git refuses, beside other commands, is asked about because the line
// changes the index. git mv -n moves nothing and is read that way.
func TestRefusedGitMvIsNotReadAsDone(t *testing.T) {
	if !effects.SandboxAvailable() {
		testenv.Unavailable(t, "no read-only sandbox: the repository cannot be read")
	}
	refused := []string{
		"git mv e new; mv a new; mv b new",
		"git mv u new; mv a new; mv b new",
		"git mv a b; mv sub/f a",
		"git mv -k u new; mv a new; mv b new",
	}
	plain := []string{
		"git mv a c",
		"git mv -f a b",
		"git mv sub s2",
		"git mv -n a new; mv b a",
	}
	for _, policy := range []string{"strict", "capture"} {
		for _, rows := range []struct {
			lines []string
			plain bool
		}{{refused, false}, {plain, true}} {
			for _, line := range rows.lines {
				t.Run(policy+"/"+line, func(t *testing.T) {
					dir := t.TempDir()
					t.Setenv("HOME", t.TempDir())
					t.Setenv("SYNAPSE_ANALYSIS", policy)
					t.Setenv("SYNAPSE_RESOLVE", "auto")
					runGit(t, dir, "init", "-q", "-b", "main")
					put(t, filepath.Join(dir, "a"), "A\n")
					put(t, filepath.Join(dir, "b"), "B\n")
					put(t, filepath.Join(dir, "sub", "f"), "F\n")
					runGit(t, dir, "add", "-A")
					runGit(t, dir, "commit", "-qm", "one")
					put(t, filepath.Join(dir, "e", "g"), "G\n")
					put(t, filepath.Join(dir, "u"), "U\n")
					t.Chdir(dir)
					before := workFiles(t, dir)
					server := scriptedOllamaServer(t, []string{line, "DONE"})
					defer server.Close()
					var out, errOut bytes.Buffer
					journal := filepath.Join(t.TempDir(), "undo.log")
					runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

					warned := strings.Contains(errOut.String(), "undo will NOT")
					if !rows.plain {
						if !warned {
							t.Errorf("no warning:\n%s", errOut.String())
						}
						return
					}
					if warned {
						t.Fatalf("warned about a line nothing in it can refuse:\n%s", errOut.String())
					}
					entry, ok, err := undo.PeekLastJournal(journal)
					if err != nil || !ok {
						t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
					}
					if res := undo.ApplySafely(entry); len(res.Errs) != 0 || res.Aborted {
						t.Errorf("undo errors: %v (aborted %v)", res.Errs, res.Aborted)
					}
					if after := workFiles(t, dir); !maps.Equal(after, before) {
						t.Errorf("after undo the files are %q, were %q\n%s", after, before, errOut.String())
					}
				})
			}
		}
	}
}
