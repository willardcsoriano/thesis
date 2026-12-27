package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #418: a copy that follows a link to a directory makes a directory with files in it,
// and the undo removed it with a call that fails on a folder that is not empty. Each
// line is run for real, approved, then undone, and the folder is compared with how it
// was before.
func TestCopyFollowingALinkIsUndoneWithItsTree(t *testing.T) {
	for _, tc := range []struct {
		name, line string
		mustAsk    bool // the line copies through a path it made, which the analysis cannot read
	}{
		{"-rL", "cp -rL C D", false},
		{"-rH", "cp -rH C D", false},
		{"--dereference", "cp -r --dereference C D", false},
		{"-RL", "cp -RL C D", false},
		{"link in the tree", "cp -rL T D", false},
		{"link made earlier in the line", "ln -s dir_c L && cp -rL L D", true},
		{"link made earlier, -H", "ln -s dir_c L && cp -rH L D", true},
		{"without following", "cp -r C D", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			dir := t.TempDir()
			put(t, filepath.Join(dir, "dir_c", "f"), "f\n")
			put(t, filepath.Join(dir, "dir_c", "sub", "g"), "g\n")
			put(t, filepath.Join(dir, "T", "own"), "o\n")
			for link, target := range map[string]string{"C": "dir_c", "T/inner": "../dir_c"} {
				if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(dir)
			before := takeTree(t, dir)

			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{tc.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			runLoop(context.Background(), ollama.New(server.URL), "m", "copy the folder", func(string) bool { asked = true; return true }, &out, &errOut, journal)
			// Done when: the copy is recorded so the undo removes all of it, or the
			// line asks. What the folder holds after the undo is checked.
			if tc.mustAsk {
				// Asking is the other way to meet the card: the user decides, and is
				// told the undo cannot bring it back.
				if !asked {
					t.Fatalf("ran without asking:\n%s", errOut.String())
				}
				return
			}
			if asked {
				t.Errorf("asked about a copy the analysis can list")
			}
			if strings.Contains(errOut.String(), "undo will NOT") {
				t.Fatalf("warned, want the line undone:\n%s", errOut.String())
			}
			if _, err := os.Lstat(filepath.Join(dir, "D")); err != nil {
				t.Fatalf("the line did not make D: %v\n%s", err, errOut.String())
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			if _, err := os.Lstat(filepath.Join(dir, "D")); !os.IsNotExist(err) {
				t.Errorf("after undo D is still there (%v)", err)
			}
			if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
				t.Errorf("after undo the folder differs from before: %q", d)
			}
		})
	}
}

// #438: a copy that follows a link and also keeps links, spelled with -d or a long
// option typed in part, was read as a plain following copy, and the undo removed the
// source through the copied link. Each line must ask; and if it is run anyway, the
// source files must be there after the undo.
func TestCopyFollowingAndKeepingLinksAsksAndKeepsTheSource(t *testing.T) {
	for _, line := range []string{
		"cp -rLd C D", "cp -rHd C D", "cp -r -L -d C D", "cp -rL -d C D", "cp -rLdf C D",
		"cp -rL --no-dere C D", "cp -rL --arch C D", "cp -rLd T D", "cp -rLd T/. D", "cp -rL --no-deref T D",
	} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			dir := t.TempDir()
			put(t, filepath.Join(dir, "dir_c", "f"), "f\n")
			put(t, filepath.Join(dir, "dir_c", "sub", "g"), "g\n")
			put(t, filepath.Join(dir, "T", "own"), "o\n")
			for link, target := range map[string]string{"C": "dir_c", "T/inner": "../dir_c"} {
				if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(dir)

			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			runLoop(context.Background(), ollama.New(server.URL), "m", "copy the folder", func(string) bool { asked = true; return true }, &out, &errOut, journal)
			if !asked {
				t.Errorf("ran without asking:\n%s", errOut.String())
			}
			if entry, ok, err := undo.PeekLastJournal(journal); err == nil && ok {
				undo.Apply(entry)
			}
			for _, f := range []string{"dir_c/f", "dir_c/sub/g"} {
				if _, err := os.Lstat(filepath.Join(dir, f)); err != nil {
					t.Errorf("the source file %s is gone after the undo: %v", f, err)
				}
			}
		})
	}
}
