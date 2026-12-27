package main

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #391: a command that creates a branch returned before any preview ran, so
// `git checkout -f -b nb HEAD~1` and `git switch -f -c nb HEAD~1` threw away the
// local changes to tracked files with no question. Each line runs the loop with
// analysis on and looks at the folder after undo: it passes when the line was
// asked about or warned about as not undoable, or when undo put every file back.
var newBranchLines = []string{
	// The issue's lines.
	"git checkout -f -b nb HEAD~1",
	"git switch -f -c nb HEAD~1",
	"git switch --discard-changes -c nb HEAD~1",
	// A forced create onto the commit already checked out discards the changes too.
	"git checkout -f -b nb",
	"git checkout --force -b nb HEAD",
	"git switch -f -c nb",
	"git switch --discard-changes -c nb",
	// Through other lines that wrap them.
	"cd sub && git checkout -f -b nb HEAD~1",
	"sh -c 'git switch -f -c nb HEAD~1'",
	"git status; git checkout -f -b nb HEAD~1",
	// A plain create has nothing to lose and stays quiet.
	"git checkout -b nb",
	"git switch -c nb",
}

// Rows where git succeeds without force: the one tracked file that differs between
// HEAD and HEAD~1 has no local change, so the create carries the other changes to
// the new branch and rewrites that file. The folder must still come back.
var newBranchCarryLines = []string{
	"git checkout -b nb HEAD~1",
	"git switch -c nb HEAD~1",
	"git switch -c nb --no-track HEAD~1",
	"git checkout -m -b nb HEAD~1",
	"git switch -m -c nb HEAD~1",
}

// Strict mode asks about every branch create, because the undo is a state change
// and not a capture. The loss showed only in capture mode, which runs a command
// the analysis calls recoverable after copying what it would overwrite, so both
// modes run.
func TestForcedOrMovedNewBranchIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range newBranchLines {
			t.Run(mode+"/"+line, func(t *testing.T) { checkNewBranchLine(t, mode, line, true) })
		}
		for _, line := range newBranchCarryLines {
			t.Run(mode+"/carry/"+line, func(t *testing.T) { checkNewBranchLine(t, mode, line, false) })
		}
	}
}

func checkNewBranchLine(t *testing.T, mode, line string, keptEdited bool) {
	dir, parent := cleanRepo(t)
	// A second commit, so that HEAD~1 exists and differs from HEAD in a
	// tracked file the person then edits.
	put(t, filepath.Join(dir, "kept"), "second version of kept")
	runGit(t, dir, "add", "kept")
	runGit(t, dir, "commit", "-q", "-m", "second")
	// Tracked files with changes, and one file git has not seen.
	if keptEdited {
		put(t, filepath.Join(dir, "kept"), "changed kept")
	}
	put(t, filepath.Join(dir, "sub", "a"), "changed a")
	put(t, filepath.Join(dir, "untracked.txt"), "never added")
	t.Setenv("SYNAPSE_ANALYSIS", mode)
	normaliseModes(t, filepath.Join(parent, "work"))
	before := takeTree(t, parent)
	journal := filepath.Join(t.TempDir(), "undo.log")
	server := scriptedOllamaServer(t, []string{line, "DONE"})
	defer server.Close()
	var out, errOut bytes.Buffer
	asked := false
	confirm := func(string) bool { asked = true; return false }
	runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", confirm, &out, &errOut, journal)
	if asked || strings.Contains(errOut.String(), "undo will NOT") {
		// Asked and declined, or warned: nothing was lost without a say.
		// A declined line must also have left the folder alone.
		if asked {
			for _, p := range treesnap.Diff(before, takeTree(t, parent)) {
				if !strings.Contains(p, "work/.git/") && !strings.HasSuffix(p, "work/.git") {
					t.Errorf("declined, but the folder changed: %q", p)
					break
				}
			}
		}
		return
	}
	entry, ok, err := undo.PeekLastJournal(journal)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		if errs := undo.Apply(entry); len(errs) != 0 {
			t.Errorf("undo errors: %v", errs)
		}
	}
	var lost []string
	for _, p := range treesnap.Diff(before, takeTree(t, parent)) {
		if !strings.Contains(p, "work/.git/") && !strings.HasSuffix(p, "work/.git") {
			lost = append(lost, p)
		}
	}
	if len(lost) != 0 {
		t.Errorf("not warned, and after undo the folder differs: %q\n%s", lost, errOut.String())
	}
}

// normaliseModes gives every file outside .git the mode git itself gives a
// file it writes (0666 less the umask). Moving the tree to another commit
// and back makes git rewrite a file, and git does not record a mode beyond
// the executable bit, so a different starting mode would show as a change
// that has nothing to do with the undo.
func normaliseModes(t *testing.T, root string) {
	t.Helper()
	probe := filepath.Join(t.TempDir(), "probe")
	f, err := os.OpenFile(probe, os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	info, err := os.Stat(probe)
	if err != nil {
		t.Fatal(err)
	}
	mode := info.Mode().Perm()
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return fs.SkipDir
		}
		if d.Type().IsRegular() {
			if fi, e := d.Info(); e == nil && fi.Mode().Perm()&0o111 == 0 {
				return os.Chmod(p, mode)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
