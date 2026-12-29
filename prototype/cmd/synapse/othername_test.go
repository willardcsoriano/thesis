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

// #546: a line that overwrites in place a file with a second name (a hard link)
// changes what both names hold, and undo brings back only the name written. Such a
// line warns that undo will not bring things back. A file with one name does not
// warn, and neither does a command that puts a new file at the name and leaves the
// old one, with its other name, as it was.
func TestOverwriteOfAFileWithAnotherNameWarns(t *testing.T) {
	warns := []string{
		"echo x > hb",
		"echo x >> hb",
		"echo x > b",
		"cp s b",
		"cp -f s hb",
		"tee a b < s",
		"cat s | tee a > b",
		"truncate -s 0 b",
		"sort s -o hb",
		"cp a b; cp b s; cp s a; rm a b",
		"mv a c; echo x > hb",
		"cd e && echo x > ../hb",
		"sh -c 'echo x > hb'",
		"mv hb z; echo x > z",
		"mv b z && echo x >> z",
		"mv hb z && mv z y && cp s y",
	}
	plain := []string{
		"echo x > a",
		"echo x >> a",
		"cp s a",
		"tee a < s",
		"truncate -s 0 a",
		"sort s -o a",
		"mv s b",
		"mv -f s hb",
		"sed -i s/B/x/ b",
		"install s b",
		"cat hb > a",
		"cp hb a",
		"rm hb; echo x > a",
		"mv hb z; echo x >> a",
		"mv a z && echo x >> z",
		// b is the file s by then, which has one name
		"mv s b; echo x >> b",
		"cp b n; echo x >> n",
	}
	for _, policy := range []string{"strict", "capture"} {
		for _, rows := range []struct {
			lines []string
			warns bool
		}{{warns, true}, {plain, false}} {
			for _, line := range rows.lines {
				t.Run(policy+"/"+line, func(t *testing.T) {
					t.Setenv("HOME", t.TempDir())
					t.Setenv("SYNAPSE_ANALYSIS", policy)
					t.Setenv("SYNAPSE_RESOLVE", "never")
					dir := filepath.Join(t.TempDir(), "work")
					put(t, filepath.Join(dir, "e", "keep"), "E\n")
					put(t, filepath.Join(dir, "a"), "A\n")
					put(t, filepath.Join(dir, "b"), "B\n")
					put(t, filepath.Join(dir, "s"), "S\n")
					if err := os.Link(filepath.Join(dir, "b"), filepath.Join(dir, "hb")); err != nil {
						t.Fatal(err)
					}
					t.Chdir(dir)
					before := treeShape(t, dir)
					journal := filepath.Join(t.TempDir(), "undo.log")
					server := scriptedOllamaServer(t, []string{line, "DONE"})
					defer server.Close()
					var out, errOut bytes.Buffer
					runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

					if got := strings.Join(treeShape(t, dir), "\n"); got == strings.Join(before, "\n") {
						t.Fatalf("the line did nothing:\n%s", errOut.String())
					}
					warned := strings.Contains(errOut.String(), "undo will NOT")
					if warned != rows.warns {
						t.Fatalf("warned = %v, want %v:\n%s", warned, rows.warns, errOut.String())
					}
					if rows.warns {
						return
					}
					entry, ok, err := undo.PeekLastJournal(journal)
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
