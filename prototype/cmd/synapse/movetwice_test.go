package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #496: a folder moved twice in one line (`mv sub moved && mv moved moved2`) was not
// restored: undo reported "removing moved2: directory not empty" and left moved2 and
// its contents, with sub gone. Each line either asks (declined, nothing changes) or is
// undone to the byte. A real command runs each line, in a throwaway folder.
func TestFolderMovedTwiceInOneLineIsUndoneOrAsked(t *testing.T) {
	rows := []string{
		"mv sub moved && mv moved moved2",
		"mv sub moved && echo y > moved/g && mv moved moved2",
		"mv sub moved && chmod 600 moved/f && mv moved moved2",
		"mv sub moved && mv moved moved2 && mv moved2 moved3",
		"mv a.txt b.txt && mv b.txt c.txt",
		"mv sub moved && mv moved sub",
		"mv sub moved && mv moved d/",
		"mv sub moved && cp -r moved copy && mv moved moved2",
		"mv sub moved && rm moved/f && mv moved moved2",
		"mv sub moved ; mv moved moved2",
		"mv a.txt n.txt && mv n.txt b.txt",
		"mv sub moved && echo y > moved/g",
		"mv sub moved && chmod 600 moved/f",
		"mv sub moved && echo z > moved/f",
		"mv sub moved && mv moved moved2 && rm -r moved2",
		"mv sub moved && mv moved moved2 && rm moved2/f",
		"mv sub moved && mv moved moved2 && echo z > moved2/f",
		"mv sub moved && mv moved moved2 && chmod 600 moved2/f",
		// A swap or rotation through a temporary name asks (#507 review).
		"mv a.txt b.txt && mv notes.txt a.txt && mv b.txt notes.txt",
		"mv a.txt x && mv b.txt a.txt && mv x b.txt",
		"mv a.txt c.txt && mv b.txt a.txt && mv c.txt b.txt",
		"mv a.txt x && mv b.txt a.txt && mv x b.txt && rm b.txt",
		"mv a.txt x ; mv b.txt a.txt ; mv x b.txt",
		// A move onto a path an earlier move of the line wrote or vacated asks (#507 review 2).
		"mv a.txt x && mv b.txt a.txt && mv a.txt x",
		"mv a.txt b.txt && mv notes.txt a.txt && mv a.txt b.txt",
		"mv a.txt x && mkdir a.txt && mv x a.txt/",
		"mv a.txt x && mkdir a.txt && mv x a.txt/ && mv a.txt/x a.txt/y",
		"mv a.txt tmp && mv b.txt a.txt && mv tmp b.txt",
		"mv a.txt tmp && mv b.txt a.txt && mv tmp b.txt && rm a.txt",
		"mv a.txt tmp && mv b.txt a.txt && mv tmp b.txt && rm b.txt",
		"mv a.txt b.txt && mv b.txt a.txt",
		"mv a.txt x && mv x a.txt",
		"mv a.txt b.txt ; mv b.txt c.txt ; mv c.txt a.txt",
		// The name a carried move leaves is not one the line made (#258).
		"mkdir n && mv d n/ && mv n/d k && rmdir n",
		"mv a.txt b.txt && mkdir a.txt && touch a.txt/f && rm a.txt/f && rm b.txt",
		"mv sub moved && mkdir sub && touch sub/f && rm sub/f && rm moved/f",
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range rows {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~", ">", "to").Replace(line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never") // hermetic: no resolver process
				put(t, filepath.Join(dir, "sub", "f"), "a\n")
				put(t, filepath.Join(dir, "a.txt"), "top\n")
				put(t, filepath.Join(dir, "b.txt"), "bee\n")
				put(t, filepath.Join(dir, "notes.txt"), "N\n")
				put(t, filepath.Join(dir, "d", "keep"), "k\n")
				put(t, filepath.Join(dir, "tmp", "keep"), "t\n")
				t.Chdir(dir)
				before := takeTree(t, dir)

				asked := 0
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(string) bool { asked++; return false }
				runLoop(context.Background(), ollama.New(server.URL), "m", "change", confirm, &out, &errOut, journal)

				if asked > 0 {
					if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
						t.Fatalf("declined, yet the folder changed: %q", d)
					}
					return
				}
				// Not asked: the line ran, and undo must put every byte back.
				if len(treesnap.Diff(before, takeTree(t, dir))) == 0 {
					if line == "mv sub moved && mv moved sub" || line == "mv a.txt x && mv x a.txt" || line == "mv a.txt b.txt && mv b.txt a.txt" {
						return // moved there and back: nothing left to undo
					}
					t.Fatalf("the line did not run:\n%s", errOut.String())
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: ok=%v err=%v\nout=%s\nerr=%s", ok, err, out.String(), errOut.String())
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
					t.Errorf("after undo the folder differs: %q\n%s", d, errOut.String())
				}
			})
		}
	}
}
