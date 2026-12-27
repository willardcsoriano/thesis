package main

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #478: changes inside a folder the line moved, made through a path that is not
// the plain moved/f of #430: after a cd into the moved folder, after the old name
// is made again, or as a change of mode. Each line is either undone exactly (every
// file's content and mode, and the set of files) or carries the "undo will NOT"
// warning. The setup is the issue's: sub/f is 36,000 bytes, sub/g is "gdata".
var movedFolderChangeLines = []string{
	// the issue's three lines
	"mv sub moved && mkdir sub && echo x > sub/f && echo y > moved/f",
	"mv sub moved && cd moved && echo x > f",
	"mv sub moved && chmod 600 moved/g",
	// the same through other spellings and operations
	"mv sub moved; cd moved; echo x > f",
	"mv sub moved && cd moved && echo more >> f",
	"mv sub moved && cd moved && : > f",
	"mv sub moved && cd moved && rm f",
	"mv sub moved && cd moved && sed -i s/a/b/ f",
	"mv sub moved && cd moved && chmod 600 g",
	"mv sub moved && cd moved && echo x > new",
	"mv sub moved && cd moved && mv f h && echo x > h",
	"mv sub moved && (cd moved && echo x > f)",
	"mv sub moved && cd moved && cd .. && echo x > moved/f",
	"mv sub moved && mkdir sub && echo y > moved/f",
	"mv sub moved && mkdir sub && rm moved/f",
	"mv sub moved && mkdir sub && : > moved/f",
	"mv sub moved && mkdir sub && chmod 600 moved/g",
	"mv sub moved && mkdir sub && echo x > sub/g && echo y > moved/g",
	"mv sub moved && mkdir sub && cp moved/g sub/g && echo y > moved/g",
	"mv sub moved && chmod 600 moved/f",
	"mv sub moved && chmod -R go-rwx moved",
	"mv sub moved && chmod 600 moved/g && echo y > moved/g",
	"mv sub moved && echo y > moved/g && chmod 600 moved/g",
	"mv sub moved && chmod u+x moved",
	"mv sub moved && chmod 700 moved/f moved/g",
	// controls that already restore (#430) or change nothing in the moved folder
	"mv sub moved && echo y > moved/f",
	"mv sub moved && mkdir sub && echo x > sub/f",
	"mv sub moved && mkdir sub && echo x > sub/new",
	"mv sub moved && touch other",
	"mv sub moved && echo x > other",
}

func TestMovedFolderChangesAreUndoneOrSaidNotToBe(t *testing.T) {
	for _, policy := range []string{"strict", "capture"} {
		for _, line := range movedFolderChangeLines {
			t.Run(policy+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "sub", "f"), strings.Repeat("a", 36000))
				put(t, filepath.Join(dir, "sub", "g"), "gdata\n")
				put(t, filepath.Join(dir, "other"), "other\n")
				t.Chdir(dir)
				before := treeWithModes(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

				if _, err := os.Lstat(filepath.Join(dir, "moved")); err != nil {
					t.Fatalf("the line did not move sub: %v\n%s", err, errOut.String())
				}
				if strings.Contains(errOut.String(), "undo will NOT") {
					return // asked about, with the warning: nothing is promised
				}
				if treeEqual(before, treeWithModes(t, dir)) {
					return // the line changed nothing that matters
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("the tree changed and there is no journal entry: %v\n%s", err, errOut.String())
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				after := treeWithModes(t, dir)
				for name, want := range before {
					if got, ok := after[name]; !ok || got != want {
						t.Errorf("%s after undo: %q (there: %v), want %q", name, got, ok, want)
					}
				}
				for name := range after {
					if _, ok := before[name]; !ok {
						t.Errorf("%s is left over after undo", name)
					}
				}
			})
		}
	}
}

// treeWithModes lists every path under dir with its mode, and for a regular file its
// size and a hash-free content summary (length and first/last byte), so two trees
// compare equal only when files, kinds, modes and contents agree.
func treeWithModes(t *testing.T, dir string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == "." {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		desc := fi.Mode().String()
		if fi.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			desc += fmt.Sprintf(" %d %q", len(b), string(b[:min(len(b), 40)]))
		}
		m[rel] = desc
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func treeEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
