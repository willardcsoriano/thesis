package main

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #475: `mv -T` (--no-target-directory) onto an empty directory replaces it, so the
// empty directory is gone after the line and undo has to bring it back as well as
// the moved folder. The line is undone exactly or said not to be.

// treeShape lists every entry under root, folders and empty ones included, with
// the content of each regular file and the target of each link.
func treeShape(t *testing.T, root string) []string {
	t.Helper()
	var got []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return err
		}
		name := p[len(root)+1:]
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			to, err := os.Readlink(p)
			got = append(got, "link "+name+" -> "+to)
			return err
		case d.IsDir():
			got = append(got, "dir "+name)
		default:
			b, err := os.ReadFile(p)
			got = append(got, "file "+name+" = "+string(b))
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	return got
}

var mvTargetDirLines = []string{
	"mv -T full emptyd",
	"mv --no-target-directory full emptyd",
	"mv -fT full emptyd",
	"mv -Tv full emptyd",
	"mv -T full emptyd2 && mv -T emptyd emptyd2/inner",
	"mv -T full emptyd && rm -r emptyd",
	"mv full newname && rm -r newname",
	"mv -T full/sub emptyd",
	"mv -T full emptyd; mv -T emptyd2 emptyd",
	"mv -T emptyd emptyd2",
	"mv -T full newname",
	"mv -nT full emptyd",
	"mv -T full nonempty",
	"mv -T afile emptyd",
	"mv full emptyd",
}

func TestMvOntoEmptyDirectoryIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, policy := range []string{"strict", "capture"} {
		for _, line := range mvTargetDirLines {
			t.Run(policy+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "full", "k"), "k\n")
				put(t, filepath.Join(dir, "full", "sub", "s"), "s\n")
				put(t, filepath.Join(dir, "nonempty", "z"), "z\n")
				put(t, filepath.Join(dir, "afile"), "f\n")
				for _, d := range []string{"emptyd", "emptyd2"} {
					if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				t.Chdir(dir)
				before := treeShape(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

				if strings.Contains(errOut.String(), "undo will NOT") {
					return // asked about, with the warning: nothing is promised
				}
				changed := strings.Join(treeShape(t, dir), "\n") != strings.Join(before, "\n")
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || (!ok && changed) {
					t.Fatalf("the line changed the tree and left no journal entry: %v\n%s", err, errOut.String())
				}
				if ok {
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
				}
				if got, want := strings.Join(treeShape(t, dir), "\n"), strings.Join(before, "\n"); got != want {
					t.Errorf("tree after undo differs\nwant:\n%s\ngot:\n%s", want, got)
				}
			})
		}
	}
}
