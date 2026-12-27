package main

import (
	"archive/tar"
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

// #477: `xargs -a FILE`, `xargs < FILE` and `cat FILE | xargs` read a list that an
// earlier part of the same line may have rewritten. The analysis read the list as it
// is on disk before the line, so the command acted on files it never captured. The
// line is undone exactly or said not to be.

// xargsListShape lists every entry under root with the content of each regular file.
func xargsListShape(t *testing.T, root string) string {
	t.Helper()
	var got []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return err
		}
		name := p[len(root)+1:]
		if d.IsDir() {
			got = append(got, "dir "+name)
			return nil
		}
		b, err := os.ReadFile(p)
		got = append(got, "file "+name+" = "+string(b))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	return strings.Join(got, "\n")
}

// xargsListLines: the list on disk names a.txt; a.tar, new.list and the line's own
// writes name b.txt. Both files exist.
var xargsListLines = []string{
	"tar xf a.tar && xargs -a list rm",
	"tar xf a.tar; xargs -a list truncate -s 0",
	"tar xf a.tar && xargs rm < list",
	"tar xf a.tar && cat list | xargs rm",
	"tar xf a.tar && xargs -a list -n1 rm",
	"tar xf a.tar && xargs -a ./list rm",
	"tar xf a.tar && cd . && xargs -a list rm",
	"echo b.txt > list && xargs -a list rm",
	"echo b.txt > list; xargs rm < list",
	"echo b.txt > list && cat list | xargs rm",
	"echo b.txt >> list && xargs -a list rm",
	"printf 'b.txt\\n' > list && xargs -a list rm",
	"cp new.list list && xargs -a list rm",
	"mv new.list list && xargs -a list rm",
	"mv new.list list && xargs rm < list",
	"sed -i s/a.txt/b.txt/ list && xargs -a list rm",
	"tee list < new.list && xargs -a list rm",
	"rm list && xargs -a list rm",
	"rm list && cp new.list list && xargs -a list rm",
	"ln -sf new.list list && xargs -a list rm",
	// controls: the list is not changed by the line, so the command is read as it is
	"xargs -a list rm",
	"xargs rm < list",
	"cat list | xargs rm",
	"tar xf a.tar && xargs -a other.list rm",
	"touch b.txt && xargs -a list rm",
	"echo x > c.txt && xargs -a list rm",
}

func TestXargsListChangedEarlierIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, policy := range []string{"strict", "capture"} {
		for _, line := range xargsListLines {
			t.Run(policy+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "list"), "a.txt\n")
				put(t, filepath.Join(dir, "other.list"), "a.txt\n")
				put(t, filepath.Join(dir, "new.list"), "b.txt\n")
				put(t, filepath.Join(dir, "a.txt"), "aaa\n")
				put(t, filepath.Join(dir, "b.txt"), "bbb\n")
				var buf bytes.Buffer
				w := tar.NewWriter(&buf)
				if err := w.WriteHeader(&tar.Header{Name: "list", Mode: 0o644, Size: 6, Typeflag: tar.TypeReg}); err != nil {
					t.Fatal(err)
				}
				if _, err := w.Write([]byte("b.txt\n")); err != nil {
					t.Fatal(err)
				}
				if err := w.Close(); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "a.tar"), buf.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
				t.Chdir(dir)
				before := xargsListShape(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

				if strings.Contains(errOut.String(), "undo will NOT") {
					return // asked about, with the warning: nothing is promised
				}
				changed := xargsListShape(t, dir) != before
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || (!ok && changed) {
					t.Fatalf("the line changed the tree and left no journal entry: %v\n%s", err, errOut.String())
				}
				if ok {
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
				}
				if got := xargsListShape(t, dir); got != before {
					t.Errorf("tree after undo differs\nwant:\n%s\ngot:\n%s", before, got)
				}
			})
		}
	}
}
