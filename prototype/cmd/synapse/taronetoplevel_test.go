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

// #476: `tar --one-top-level` extracts into a folder named after the archive (or the
// one it is given), so a file already there is overwritten. The line is undone exactly
// or said not to be.

// oneTopShape lists every entry under root with the content of each regular file and
// the target of each link.
func oneTopShape(t *testing.T, root string) string {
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
	return strings.Join(got, "\n")
}

// writeTar writes a tar archive of regular files, name to content.
func writeTar(t *testing.T, path string, files map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := w.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(files[n])), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(files[n])); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

var tarOneTopLines = []string{
	"tar --one-top-level -xf a.tar",
	"tar --one-top-level=a -xf a.tar",
	"tar --one-top-level=fresh -xf a.tar",
	"tar --one-top-level=a/inner -xf a.tar",
	"tar --one-top-level -xvf a.tar",
	"tar -xf a.tar --one-top-level",
	"tar xf a.tar --one-top-level",
	"tar --one -xf a.tar",
	"tar --one-top -xf a.tar",
	"tar --one-top-level= -xf a.tar",
	"tar --one-top-level=a --strip-components=1 -xf a.tar",
	"tar --one-top-level -C elsewhere -xf a.tar",
	"tar -C elsewhere --one-top-level -xf a.tar",
	"tar --one-top-level -xzf a.tar",
	"tar --one-top-level -k -xf a.tar",
	"tar --one-top-level -xf a.tar inner/m.txt",
	"tar --one-top-level -xf a.tar && rm -r a",
	// controls: no --one-top-level, so what is overwritten is in the folder itself
	"tar -xf a.tar",
	"tar -xf a.tar -C a",
	"tar --transform=s,^,a/, -xf a.tar",
}

func TestTarOneTopLevelIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, policy := range []string{"strict", "capture"} {
		for _, line := range tarOneTopLines {
			t.Run(policy+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "a", "inner", "m.txt"), "precious\n")
				put(t, filepath.Join(dir, "a", "keep"), "keep\n")
				put(t, filepath.Join(dir, "elsewhere", "a", "inner", "m.txt"), "other\n")
				writeTar(t, filepath.Join(dir, "a.tar"), map[string]string{"inner/m.txt": "new\n", "inner/n.txt": "n\n"})
				t.Chdir(dir)
				before := oneTopShape(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

				if strings.Contains(errOut.String(), "undo will NOT") {
					return // asked about, with the warning: nothing is promised
				}
				changed := oneTopShape(t, dir) != before
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || (!ok && changed) {
					t.Fatalf("the line changed the tree and left no journal entry: %v\n%s", err, errOut.String())
				}
				if ok {
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
				}
				if got := oneTopShape(t, dir); got != before {
					t.Errorf("tree after undo differs\nwant:\n%s\ngot:\n%s", before, got)
				}
			})
		}
	}
}
