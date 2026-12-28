package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #509: a content backup is taken before the line runs, from what the line is
// expected to write. When the line never got to the write, the file is as the
// backup has it, and undo must not put the old bytes over an edit made since.

// notWrittenLines are confirmed lines that back up `important` and then do not
// write it. The rm is there so the line asks and the question is approved: a
// line the classifier lets through unasked takes no backup at all.
var notWrittenLines = []string{
	"rm u; false && cp a important",
	"rm u; false && x=$(cp a important; rm a)",
	"rm u; false && echo new > important",
	"rm u; false && sed -i s/keep/lost/ important",
	"rm u; false && truncate -s 0 important",
	"rm u; test -e nothing && echo new | tee important",
}

func TestUndoKeepsALaterEditOfAFileTheLineNeverWrote(t *testing.T) {
	for _, mode := range []string{"strict", "capture", "off"} {
		for _, line := range notWrittenLines {
			t.Run(mode+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := filepath.Join(t.TempDir(), "work")
				for name, content := range map[string]string{"important": "keep me\n", "a": "from a\n", "u": "u\n"} {
					put(t, filepath.Join(dir, name), content)
				}
				t.Chdir(dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				asked := false
				runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { asked = true; return true }, &out, &errOut, journal)
				if !asked {
					t.Fatalf("the line was not asked about, so it proves nothing:\n%s", errOut.String())
				}
				if got := readFile(t, filepath.Join(dir, "important")); got != "keep me\n" {
					t.Fatalf("the line wrote important (%q); it was meant not to", got)
				}

				// The person edits the file after the line ran.
				if err := os.WriteFile(filepath.Join(dir, "important"), []byte("my edit\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				if got := readFile(t, filepath.Join(dir, "important")); got != "my edit\n" {
					t.Errorf("important after undo = %q, want the edit %q", got, "my edit\n")
				}
				if got := readFile(t, filepath.Join(dir, "u")); got != "u\n" {
					t.Errorf("u after undo = %q, want %q (the rm should still be undone)", got, "u\n")
				}
			})
		}
	}
}

// A line that did write the file is still restored, edited since or not.
func TestUndoStillRestoresAFileTheLineWrote(t *testing.T) {
	for _, mode := range []string{"strict", "capture", "off"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", mode)
			dir := filepath.Join(t.TempDir(), "work")
			for name, content := range map[string]string{"important": "keep me\n", "a": "from a\n", "u": "u\n"} {
				put(t, filepath.Join(dir, name), content)
			}
			t.Chdir(dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{"rm u; true && cp a important", "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
			if got := readFile(t, filepath.Join(dir, "important")); got != "from a\n" {
				t.Fatalf("the line did not write important (%q)", got)
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			if got := readFile(t, filepath.Join(dir, "important")); got != "keep me\n" {
				t.Errorf("important after undo = %q, want %q", got, "keep me\n")
			}
		})
	}
}

// A file overwritten by a move is restored although the file now there has the
// same bytes as the original: it is the moved file (#509 review).
func TestUndoRestoresAFileAMoveOverwroteWithIdenticalBytes(t *testing.T) {
	lines := []string{
		"mv a b",
		"mv a important",
		"mv -f a important",
		"mv -T a important",
		"mv a d/x",
		"mv -f b a",
		"mv important a",
		"mv a important; mv b a",
		// A rotation (mv a important; mv b a; mv important b) is not here: since #496 the
		// line asks, because names cannot tell its files apart (movetwice_test.go).
		"mv a important; rm b",
		"rm important; mv a important",
		"rm u; mv a important",
		"rm u; mv a important; mv b a",
		"cp a d/x && mv a d/x",
	}
	// Off mode takes no capture of a move's overwritten file, with or without
	// this fix (documented limit), so only the modes that capture are checked.
	files := map[string]string{"important": "same\n", "a": "same\n", "b": "same\n", "u": "u\n", "d/x": "same\n"}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(mode+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := filepath.Join(t.TempDir(), "work")
				for name, content := range files {
					put(t, filepath.Join(dir, name), content)
				}
				if err := os.Symlink("important", filepath.Join(dir, "lnk")); err != nil {
					t.Fatal(err)
				}
				t.Chdir(dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				for name, want := range files {
					if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
						t.Errorf("%s after undo = %q (%v), want %q", name, got, err, want)
					}
				}
				if text, err := os.Readlink(filepath.Join(dir, "lnk")); err != nil || text != "important" {
					t.Errorf("lnk after undo = %q (%v)", text, err)
				}
			})
		}
	}
}
