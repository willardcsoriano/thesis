package main

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// onlyKept is kept, and nothing the line made is left behind (#619).
func onlyKept(t *testing.T, line string, before, after map[string]string, errText string) {
	t.Helper()
	kept(t, line, before, after, errText)
	for name := range after {
		if _, ok := before[name]; !ok && !strings.HasPrefix(name, ".git/") {
			t.Errorf("%q: %q is left after undo\n%s", line, name, errText)
		}
	}
}

// A move that reaches deeper than the folder listings, or out of the folder, is
// undone all the same: the file moved is followed by its identity (#619).
func TestOffMoveOutsideTheListingsIsUndone(t *testing.T) {
	for _, line := range []string{
		"mv a sub/deep",
		"mv a sub/deep/",
		"mv -f a sub/deep",
		"command mv a sub/deep",
		"mv a sub/deep/new",
		"mv a sub/deep/x",
		"mv sub/a sub/deep",
		"mv a sub",
		"mv dst sub/deep",
		"mv sub/deep/x sub/deep/y",
		"mv sub/deep/x .",
		"mv sub/deep/x y",
		"mv sub/deep/x dst",
		"mv sub/deep newdir",
		"mv sub dst",
		"mv a ..",
		"mv a ../gone",
		"mkdir d && mv sub/deep/x d",
		"mkdir -p n1/n2 && mv a n1/n2",
		"mkdir -p d/e && mv sub d/e/f",
		// A line that fails after the move has still moved the file.
		"mv a sub/deep && false",
		"mv a sub/deep; false",
		// A move that does not run moves nothing back.
		"false && mv a sub/deep",
		"mv missing sub/deep",
	} {
		asked, warned, before, after, errText := runOff(t, line)
		if asked && warned {
			continue // the person was told undo may not restore it
		}
		onlyKept(t, line, before, after, errText)
	}
}

func TestOffMoveFromOutsideTheFolderIsUndone(t *testing.T) {
	for _, dst := range []string{".", "a2", "sub/deep", "sub/deep/o2"} {
		o := filepath.Join(t.TempDir(), "o")
		put(t, o, "OUTSIDE-O\n")
		line := "mv " + o + " " + dst
		asked, warned, before, after, errText := runOff(t, line)
		if asked && warned {
			continue
		}
		onlyKept(t, line, before, after, errText)
		if got := fileContents(t, filepath.Dir(o))["o"]; got != "OUTSIDE-O\n" {
			t.Errorf("%q: the outside file after undo = %q\n%s", line, got, errText)
		}
	}
}

// undoneInRepo runs line with the analysis off and undoes it as synapse undo
// does, in a repository where a is committed and then edited. It returns what
// the folder holds afterwards.
func undoneInRepo(t *testing.T, line string, setup func(dir string)) (map[string]string, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SYNAPSE_ANALYSIS", "off")
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(filepath.Join(dir, "sub", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "a"), "COMMITTED\n")
	put(t, filepath.Join(dir, "sub", "deep", "x"), "X\n")
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qm", "chore: seed")
	put(t, filepath.Join(dir, "a"), "EDIT\n")
	if setup != nil {
		setup(dir)
	}
	t.Chdir(dir)
	journal := filepath.Join(t.TempDir(), "undo.log")
	server := scriptedOllamaServer(t, []string{line, "DONE"})
	defer server.Close()
	var out, errOut bytes.Buffer
	runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
	if entry, ok, err := undo.PeekLastJournal(journal); err == nil && ok {
		undo.ApplySafely(entry)
	}
	return fileContents(t, dir), errOut.String()
}

// Undo resets the repository after it moves files back, so a file moved back
// would be written over and its uncommitted edit lost, whether or not the
// reset in the line ever ran.
func TestOffMoveBesideAGitResetKeepsTheUncommittedEdit(t *testing.T) {
	for _, line := range []string{
		"mv a sub/deep; git reset -q --hard",
		"mv a sub/deep && git reset -q --hard",
		"mv a sub/deep || git reset -q --hard",
		"false && git reset -q --hard; mv a sub/deep",
		"if false; then git reset -q --hard; fi; mv a sub/deep",
		"mv -n a sub/deep; git reset -q --hard HEAD",
		"mv a ../gone; git reset -q --hard",
		"mv a sub; git reset -q --hard",
	} {
		after, errText := undoneInRepo(t, line, nil)
		if strings.HasPrefix(line, "mv a ../gone") {
			after["../gone"] = fileContents(t, "..")["gone"]
		}
		if !slices.Contains(slices.Collect(maps.Values(after)), "EDIT\n") {
			t.Errorf("%q: the uncommitted edit is in no file after undo: %q\n%s", line, after, errText)
		}
	}
}

// A second name of the file, there before the line, is no sign that it was
// moved, and undo leaves it.
func TestOffUndoLeavesAHardLinkOfAFileNotMoved(t *testing.T) {
	for _, other := range []string{"b2", "sub/deep/a"} {
		line := "test -f missing && mv a " + other + "; rm a"
		after, errText := undoneInRepo(t, line, func(dir string) {
			if err := os.Link(filepath.Join(dir, "a"), filepath.Join(dir, other)); err != nil {
				t.Fatal(err)
			}
		})
		if after[other] != "EDIT\n" {
			t.Errorf("%q: %q after undo = %q\n%s", line, other, after[other], errText)
		}
	}
}
