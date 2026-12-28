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

// The pre-run save used to walk a compound line as a flat list, so it applied a
// cd in a subshell, a pipe or an untaken branch and saved from a folder rm was
// not in (#542). Each line is run through the loop and approved, then undone:
// with the analysis off the removed files must come back, and with it on they
// come back unless the person was told undo would not work.
func TestFolderChangeKeptOnlyWhereBashKeepsIt(t *testing.T) {
	for _, line := range []string{
		// The issue's four lines.
		"if true; then cd sub; (cd ..); rm a; fi",
		"if true; then cd sub; if false; then cd ..; fi; rm a; fi",
		"for i in 1; do cd sub; true | cd ..; rm a; done",
		"cd sub; if true; then cd deeper; (cd ..); rm a; fi",
		// Neighbouring shapes.
		"cd sub; if true; then true | cd deeper; rm a; fi",
		"cd sub; if true; then true || cd deeper; rm a; fi",
		"if true; then cd sub; echo $(cd ..); rm a; fi",
		"if true; then cd sub; cd .. & rm a; wait; fi",
		"if true; then cd sub; (cd deeper; rm a); rm a; fi",
		"if true; then cd sub; rm a; else cd sub/deeper; rm a; fi",
		"if false; then cd sub; else cd sub/deeper; rm a; fi",
		"if true; then if false; then cd sub; fi; rm a; fi",
		"case x in x) cd sub; case y in z) cd ..;; esac; rm a;; esac",
		"case x in x) cd sub;& y) rm a;; esac",
		"while true; do cd sub; rm a; break; done",
		"for i in 1 2; do rm a; cd sub; done",
		"f() { rm a; }; if true; then cd sub; f; fi",
		"if true; then cd sub; echo hi > \"$(rm a)\"; fi",
		"{ cd sub; (cd ..); rm a; }",
		"(cd sub; if true; then (cd ..); rm a; fi)",
		"if true; then if true; then cd sub; fi; cd deeper; rm a; fi",
		// lastpipe runs the last stage of a pipe in the shell itself.
		"shopt -s lastpipe; true | cd sub; rm a",
		"if true; then shopt -s lastpipe; true | cd sub; rm a; fi",
	} {
		for _, mode := range []string{"strict", "capture", "off"} {
			t.Run(mode+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := filepath.Join(t.TempDir(), "work")
				for _, f := range []string{"a", "sub/a", "sub/deeper/a"} {
					put(t, filepath.Join(dir, f), "content of "+f+"\n")
				}
				t.Chdir(dir)
				before := fileContents(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

				gone := 0
				for name := range before {
					if _, err := os.Lstat(filepath.Join(dir, name)); os.IsNotExist(err) {
						gone++
					}
				}
				if gone == 0 {
					t.Fatalf("the line removed nothing, so the check below proves nothing\n%s", errOut.String())
				}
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
			})
		}
	}
}
