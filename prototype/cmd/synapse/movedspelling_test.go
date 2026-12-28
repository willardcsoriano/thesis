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

// #474: a file moved and then written, or its folder removed, through another
// spelling of its new name: a link above it, or a `..` after a link. The two
// spellings name one file, so the line is undone exactly or said not to be.

var movedOtherSpellingLines = []struct {
	line  string
	moved string // a file the line moves away, which must be back after undo
	stays string // a file undo still leaves behind, a known leftover (#553)
}{
	{"mv d2/item.txt d2/x && echo n > d2/sub/../x", "dir_a/item.txt", ""},
	{"cd lk2 && mv d.txt ../deep/e.txt && echo n > e.txt", "sub/deep/d.txt", ""},
	{"mkdir s/n && mv a.txt ld/n/ && rm -rf s/n", "a.txt", ""},
	{"mv d2/item.txt d2/x && echo n > dir_a/x", "dir_a/item.txt", ""},
	{"mv dir_a/item.txt dir_a/x && echo n > d2/x", "dir_a/item.txt", ""},
	{"mv d2/item.txt d2/x && echo n >> dir_a/x", "dir_a/item.txt", ""},
	{"mv d2/item.txt d2/x && rm dir_a/x", "dir_a/item.txt", ""},
	{"mv dir_a/item.txt dir_a/x && rm d2/x", "dir_a/item.txt", ""},
	{"mv a.txt ld/f && rm -rf s", "a.txt", ""},
	{"mv a.txt ld/f && echo n > s/f", "a.txt", ""},
	{"mv a.txt ld/f && mv s/f ld/g && echo n > s/g", "a.txt", ""},
	{"mv a.txt ld/f && truncate -s 0 s/f", "a.txt", ""},
	{"mv a.txt ld/f && sed -i s/A/B/ s/f", "a.txt", ""},
	// the folder a file was moved into is then renamed (#559), and one of the
	// two moves names it through a link
	{"mv a.txt dir_a/sub/f && mv d2/sub t && echo n > t/f", "a.txt", "dir_a/sub/f"},
	{"mv a.txt d2/sub/f && mv dir_a/sub t && rm t/f", "a.txt", ""},
	{"mv a.txt ld/f && mv s t && echo n > t/f", "a.txt", ""},
	// a wrapper changes into the folder the line renamed
	{"mv sub t && env -C t rm deep/d.txt", "sub/deep/d.txt", ""},
	{"mv sub t && env --chdir=t truncate -s 0 deep/d.txt", "sub/deep/d.txt", ""},
}

func TestMovedThenOtherSpellingIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, policy := range []string{"strict", "capture"} {
		for _, c := range movedOtherSpellingLines {
			t.Run(policy+"/"+c.line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				dir := filepath.Join(t.TempDir(), "work")
				for name, content := range map[string]string{
					"dir_a/item.txt": strings.Repeat("an item\n", 3000),
					"sub/deep/d.txt": strings.Repeat("deep\n", 3000),
					"a.txt":          "A\n",
					"s/keep":         "kept\n",
				} {
					put(t, filepath.Join(dir, name), content)
				}
				if err := os.MkdirAll(filepath.Join(dir, "dir_a", "sub"), 0o755); err != nil {
					t.Fatal(err)
				}
				for link, target := range map[string]string{"lk2": "sub/deep", "d2": "dir_a", "ld": "s"} {
					if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
						t.Fatal(err)
					}
				}
				t.Chdir(dir)
				before := fileContents(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{c.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

				if _, err := os.Lstat(c.moved); !os.IsNotExist(err) {
					t.Fatalf("the line did not move %s: %v\n%s", c.moved, err, errOut.String())
				}
				if strings.Contains(errOut.String(), "undo will NOT") {
					return // asked about, with the warning: nothing is promised
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				after := fileContents(t, dir)
				for name, want := range before {
					if got, ok := after[name]; !ok || got != want {
						t.Errorf("%s after undo: %d bytes (there: %v), want %d bytes", name, len(got), ok, len(want))
					}
				}
				for name := range after {
					if _, ok := before[name]; !ok && name != c.stays {
						t.Errorf("%s is left over after undo", name)
					}
				}
			})
		}
	}
}

// A path through a link to a name the line moves away and makes anew reaches
// another file than the one there now, so the line is asked about, with the
// warning. ld is a link to real.
func TestLinkToAMovedAndRemadeNameIsAsked(t *testing.T) {
	for _, policy := range []string{"strict", "capture"} {
		for _, line := range []string{
			"mv real k && ln -s other real && echo n > ld/a.txt",
			"mv real k && ln -s k real && echo n > ld/a.txt",
			"mv real k && ln -s other real && cd ld && echo n > a.txt",
			"mv real k && mkdir real && echo n > ld/a.txt",
			"mv other new && echo n > dz/a.txt",
		} {
			t.Run(policy+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "real", "a.txt"), "R\n")
				put(t, filepath.Join(dir, "other", "a.txt"), "O\n")
				for link, target := range map[string]string{"ld": "real", "dz": "new"} {
					if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
						t.Fatal(err)
					}
				}
				t.Chdir(dir)
				before := fileContents(t, dir)
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return false }, &out, &errOut, filepath.Join(t.TempDir(), "undo.log"))

				if !strings.Contains(errOut.String(), "undo will NOT") {
					t.Errorf("not warned about: %s", errOut.String())
				}
				after := fileContents(t, dir)
				for name, want := range before {
					if after[name] != want {
						t.Errorf("%s changed though the line was declined", name)
					}
				}
			})
		}
	}
}
