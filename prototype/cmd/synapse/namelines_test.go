package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/undo"
)

// A file name may hold a line break, a carriage return and a tab. Shown as it
// is, the text after the break starts a line of its own that passes for the
// program's words, in the lists a person reads to decide (#357).
const hostileName = "a\nFORGED: nothing here is lost.\r\tb"

// assertNoForgedLine splits what was drawn the way a terminal does, and fails
// when the text after a name's line break stands on a line of its own.
func assertNoForgedLine(t *testing.T, what, drawn string) {
	t.Helper()
	for _, line := range strings.Split(drawn, "\n") {
		if strings.Contains(line, "FORGED") && !strings.Contains(line, `\n`) {
			t.Errorf("%s: a name's text starts a line of its own: %q\n%s", what, line, drawn)
		}
	}
}

func TestUndoListingShowsANameOnOneLine(t *testing.T) {
	h := hostileName
	journal := filepath.Join(t.TempDir(), "undo.log")
	entry := undo.Entry{
		Command: "mv x y", Dir: "/work/" + h,
		Moves:           []undo.Move{{OldPath: "old/" + h, NewPath: "new/" + h}},
		Created:         []string{"made/" + h},
		ContentBackups:  []undo.ContentBackup{{Path: "/work/content/" + h, BackupPath: "/nowhere"}},
		Trashed:         []undo.TrashedItem{{OriginalPath: "/work/trash/" + h, TrashPath: "/nowhere"}},
		MetadataBackups: []undo.MetadataBackup{{Path: "/work/meta/" + h}},
	}
	if err := undo.AppendJournal(journal, entry); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	runUndo(func(string) bool { return false }, true, &out, &errOut, journal, nil, "t")
	drawn := out.String()
	assertNoForgedLine(t, "undo listing", drawn)
	// Each of the six kinds of line shows the escaped name.
	if n := strings.Count(drawn, `a\nFORGED: nothing here is lost.\r\tb`); n < 6 {
		t.Errorf("%d of the 6 listed names are shown escaped:\n%s", n, drawn)
	}
	if strings.ContainsAny(strings.ReplaceAll(drawn, "\n", ""), "\r\t") {
		t.Errorf("a raw carriage return or tab reached the listing: %q", drawn)
	}
}

// The text-mode prompt and the --json approval, which the TUI draws, name a
// file with a line break in it on one line.
func TestApprovalNamesAFileOnOneLine(t *testing.T) {
	dir := t.TempDir()
	name := "a\nFORGED: nothing here is lost.\tb"
	writeFile(t, filepath.Join(dir, name), "x")
	cmd := "rm -- 'a\nFORGED: nothing here is lost.\tb'"
	m := newFakeModel(t, runStep(cmd))
	r := execSynapse(t, synapseRun{args: []string{"run", "delete it"}, env: m.env(), dir: dir})
	want := `It deletes a\nFORGED: nothing here is lost.\tb.`
	if !strings.Contains(r.stderr, want) {
		t.Errorf("text-mode approval lacks %q:\n%s", want, r.stderr)
	}
	m2 := newFakeModel(t, runStep(cmd))
	j := execSynapse(t, synapseRun{args: []string{"run", "--json", "delete it"}, env: m2.env(), dir: dir})
	text := approvalFromJSON(t, j.stdout)
	if !strings.Contains(text, want) {
		t.Errorf("--json approval lacks %q:\n%q", want, text)
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "FORGED") {
			t.Errorf("the json approval has a forged line: %q", text)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		t.Errorf("setup: the file went away without a yes: %v", err)
	}
}
