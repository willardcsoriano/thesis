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

func unopenedFolder(t *testing.T, dir string) {
	put(t, filepath.Join(dir, "e", "keep"), "keep\n")
	put(t, filepath.Join(dir, "e", "more"), "more\n")
	put(t, filepath.Join(dir, "s"), "b\na\n")
	put(t, filepath.Join(dir, "ro", "keep"), "ro\n")
	put(t, filepath.Join(dir, "locked"), "locked\n")
	put(t, filepath.Join(dir, "sealed"), "sealed\n")
}

// shutFor takes the write bit off the folder ro and the file sealed, and every bit off
// the file locked, and returns what puts them back as they were.
func shutFor(t *testing.T, dir string) (open func()) {
	t.Helper()
	was := map[string]os.FileMode{}
	for name, m := range map[string]os.FileMode{"ro": 0o555, "locked": 0, "sealed": 0o444} {
		p := filepath.Join(dir, name)
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		was[p] = fi.Mode().Perm()
		if err := os.Chmod(p, m); err != nil {
			t.Fatal(err)
		}
	}
	open = func() {
		for p, m := range was {
			if err := os.Chmod(p, m); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Cleanup(open)
	return open
}

// #618: a redirect that cannot be opened stops the command, block or loop it hangs on,
// so the folder a mkdir there was to make is missing, and the move after it renames
// its source instead of going inside. Undo then took the files out of place.
func TestUnopenedRedirectAsks(t *testing.T) {
	lines := []string{
		"mkdir new < nope; mv e new",
		"mkdir new > nope/x; mv e new",
		"mkdir new >> nope/x; mv e new",
		"mkdir new 2> nope/x; mv e new",
		"mkdir new &> nope/x; mv e new",
		"{ mkdir new; } < nope; mv e new",
		"( mkdir new ) < nope; mv e new",
		"for i in 1; do mkdir new; done < nope; mv e new",
		"while mkdir new; do break; done < nope; mv e new",
		"if true; then mkdir new; fi < nope; mv e new",
		"mkdir new < e/nope; mv e new",
		// a name that is not known, or is more than one word (found by review)
		`mkdir new < "$nope"; mv e new`,
		"mkdir new < $1; mv e new",
		"mkdir new < e/*; mv e new",
		"{ mkdir new; } < $nope; mv e new",
		"mkdir new <&$nope; mv e new",
		// descriptors that are not open, or not descriptors
		"mkdir new <&nope; mv e new",
		"mkdir new <&5-; mv e new",
		"mkdir new 3>&5-; mv e new",
		"mkdir new 2>&log; mv e new",
		"mkdir new > /dev/fd/9; mv e new",
		"mkdir new < /proc/self/fd/7; mv e new",
		// devices that are not there, and files written as folders
		"mkdir new < /dev/nope; mv e new",
		"mkdir new < s/; mv e new",
		"mkdir new < e/keep/; mv e new",
		"mkdir new > out/; mv e new",
		// noclobber set among other options, and the other redirects it refuses
		"set -Cx; mkdir new > s; mv e new",
		"set -x -C; mkdir new > s; mv e new",
		"set -u -o noclobber; mkdir new > s; mv e new",
		"shopt -so noclobber; mkdir new > s; mv e new",
		"set -C; mkdir new &> s; mv e new",
		"set -C; mkdir new >& s; mv e new",
		// a command that only prints is left alone only as the last one on the line
		"test -e nope && mkdir d; echo y > d/log; mv s e",
		"test -e nope && mkdir d; mv s e > d/log",
		"test -e nope && mkdir d; mv s e; echo y > d/log &",
		"cd e && mkdir ../new < s; cd ..; mv e new",
		// A file or a folder that is there but cannot be opened.
		"mkdir new > ro/x; mv e new",
		"mkdir new < locked; mv e new",
		"mkdir new > sealed; mv e new",
		"mkdir new >> sealed; mv e new",
		"mkdir new >& nope/x; mv e new",
		// A descriptor that is not open.
		"mkdir new <&9; mv e new",
		"mkdir new >&9; mv e new",
		// A name an earlier part of the line may have taken away, or may not have made.
		"rm s; mkdir new < s; mv e new",
		"mv s t; mkdir new < s; mv e new",
		"false && touch q; mkdir new < q; mv e new",
		"false && mkdir d; mkdir new > d/x; mv e new",
		// Under noclobber, > refuses a file that is there.
		"set -C; mkdir new > s; mv e new",
		"set -o noclobber; mkdir new > s; mv e new",
		// A path bash cannot walk, which reads as e/keep once cleaned.
		"mkdir new < e/nope/../keep; mv e new",
		// One statement, but the redirect is on a part of it.
		"{ mkdir new < nope; mv e new; }",
		"mkdir new < nope || mv e new",
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(mode+"/"+strings.NewReplacer(" ", "_", "/", "~").Replace(line), func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never")
				dir := t.TempDir()
				unopenedFolder(t, dir)
				t.Chdir(dir)
				before := takeTree(t, dir)
				// The folder ro and the file sealed cannot be written, and the file locked
				// cannot be opened, while the line is read; the tree is compared with all
				// three as they were.
				open := shutFor(t, dir)

				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut, questions bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(q string) bool { questions.WriteString(q + "\n"); return false }
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", confirm, &out, &errOut, journal)
				said := questions.String() + errOut.String()
				open()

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

// A redirect that can be opened is not asked about, nor one on a command that is the
// whole line, and undo puts the folder back.
func TestOpenedRedirectsDoNotAsk(t *testing.T) {
	runRareRows(t, unopenedFolder, []rareRow{
		{"mkdir out; sort < s > out/sorted", false},
		{"sort < s > t; mkdir new; mv e new", false},
		{"cat < e/keep > k2 && mv e new", false},
		{"mkdir -p a/b && echo x > a/b/f", false},
		{"echo x > f; cat < f > g", false},
		{"cd e && sort < ../s > sorted", false},
		{"mv e new; cat < new/keep > k", false},
		{"sort < s > t 2> /dev/null; mv e new", false},
		{"sort < s > t 2>&1; mv e new", false},
		{"echo x >> s; mv e new", false},
		{"sort s >| t; mv e new", false},
		{"sort s >& t; mv e new", false},
		{"sort s > t; mv e new", false},
		{"echo hi >&2; mv e new", false},
		{"set -C; echo x >> s; mv e new", false},
		{"mkdir new < <(echo hi); mv e new", false},
		{"mkdir new < e/; mv e new", false},
		{"mkdir new < /dev/null; mv e new", false},
		{"mkdir new > /dev/null; mv e new", false},
		{"mkdir new < /dev/fd/0; mv e new", false},
		{"mkdir new <&0; mv e new", false},
		{"mkdir new 2>&-; mv e new", false},
		{"mkdir new 2>&1-; mv e new", false},
		{"mkdir new 1>&out3; mv e new", false},
		{"mkdir new >&out1; mv e new", false},
		{"x=s; mkdir new < $x; mv e new", false},
		{"set -C; mkdir new >| s; mv e new", false},
		{"set -C; mkdir new > /dev/null; mv e new", false},
		{"set -C; mkdir new &>> s; mv e new", false},
		{"set -x; mkdir new > s 2>/dev/null; mv e new", false},
		// The last command only prints: where its redirect does not open, nothing but
		// that write is left undone.
		{"mv e m && mv s m/s2 && mv m n; echo y >> n/log", false},
		{"test -e nope && mkdir d; mv s e; echo y > d/log", false},
		{"test -e nope && mkdir d; mv s e; printf y > d/log", false},
	})
}

// A command that is the whole line does not run and changes nothing, so there is no
// rest of the line to misread and no question.
func TestUnopenedRedirectOnALoneCommandDoesNotAsk(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range []string{"cp s t < nope", "mkdir new > nope/x", "sort < nope"} {
			t.Run(mode+"/"+strings.NewReplacer(" ", "_", "/", "~").Replace(line), func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never")
				dir := t.TempDir()
				unopenedFolder(t, dir)
				t.Chdir(dir)
				before := takeTree(t, dir)

				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut, questions bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(q string) bool { questions.WriteString(q + "\n"); return true }
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", confirm, &out, &errOut, journal)

				if said := questions.String() + errOut.String(); strings.Contains(said, cannotTell) {
					t.Fatalf("asked about a lone command that does not run:\n%s", said)
				}
				if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
					t.Fatalf("the folder changed: %q", d)
				}
			})
		}
	}
}

// A file that can be neither read nor written is left to the copy taken before the
// line runs: the copy fails and the line is not run, as before this question existed.
// Asking about it would let an approved line run with no copy.
func TestRedirectOntoAFileThatCannotBeCopiedIsNotRun(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", mode)
			t.Setenv("SYNAPSE_RESOLVE", "never")
			dir := t.TempDir()
			unopenedFolder(t, dir)
			t.Chdir(dir)
			before := takeTree(t, dir)
			open := shutFor(t, dir)

			server := scriptedOllamaServer(t, []string{"mkdir new > locked; mv e new", "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			journal := filepath.Join(t.TempDir(), "undo.log")
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)
			open()

			if said := out.String() + errOut.String(); !strings.Contains(said, "was not run") {
				t.Errorf("not refused:\n%s", said)
			}
			if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
				t.Fatalf("the folder changed: %q", d)
			}
		})
	}
}
