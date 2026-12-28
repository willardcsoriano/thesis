package main

import (
	"bytes"
	"context"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// gzip, bzip2 and xz refuse to replace a file that has a second name, so a copy
// of it held as a hardlink stops the approved line. It runs, and undo gives back
// what was there (#601).
func TestCompressorLinesRunAndUndo(t *testing.T) {
	lines := []string{
		"gzip a.txt",
		"xz a.txt",
		"bzip2 a.txt",
		"gunzip g.txt.gz",
		"unxz x.txt.xz",
		"bunzip2 y.txt.bz2",
		"gzip -r d",
		"gzip -r d && rm -r d",
		"gzip a.txt b.txt",
		"rm b.txt && gzip a.txt",
		"mv a.txt m.txt && gzip m.txt",
		"echo more >> a.txt && gzip a.txt",
		"gzip a.txt && echo new > a.txt",
		// An option the analysis does not list by name (#591).
		"xz --check=sha256 a.txt",
		"gzip --uncompress g.txt.gz",
		// The compressor is in a part analysed on its own and merged in.
		"sh -c 'gzip a.txt'",
		`for f in a.txt b.txt; do gzip "$f"; done`,
		`echo "$(gzip a.txt)"`,
		"gzip $(cat list)",
		"cat list | xargs gzip",
	}
	start := func(t *testing.T) string {
		dir := t.TempDir()
		put(t, filepath.Join(dir, "a.txt"), "aaaa\n")
		put(t, filepath.Join(dir, "b.txt"), "bbbb\n")
		put(t, filepath.Join(dir, "list"), "a.txt\n")
		put(t, filepath.Join(dir, "d", "f"), "ffff\n")
		for name, tool := range map[string]string{"g.txt": "gzip", "x.txt": "xz", "y.txt": "bzip2"} {
			put(t, filepath.Join(dir, name), name+"\n")
			c := exec.Command(tool, name)
			c.Dir = dir
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("%s %s: %v: %s", tool, name, err, out)
			}
		}
		return dir
	}
	// The names under dir, which say whether every part of a line ran.
	names := func(t *testing.T, dir string) string {
		var out []string
		err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
			out = append(out, strings.TrimPrefix(p, dir))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(out, " ")
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(mode+"/"+line, func(t *testing.T) {
				// What bash leaves of the same line in the same folder.
				plain := start(t)
				c := exec.Command("bash", "-c", line)
				c.Dir = plain
				if out, err := c.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, out)
				}
				want := names(t, plain)
				dir := start(t)
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "auto")
				t.Chdir(dir)
				before := takeTree(t, dir)
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				journal := filepath.Join(t.TempDir(), "undo.log")
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "x", func(string) bool { return true }, &out, &errOut, journal)
				if got := names(t, dir); got != want {
					t.Fatalf("after the line: %q, and bash leaves %q\n%s%s", got, want, out.String(), errOut.String())
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if !ok {
					t.Fatalf("no journal entry: %v", err)
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Fatal(errs)
				}
				if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
					t.Fatalf("after undo: %v", d)
				}
			})
		}
	}
}
