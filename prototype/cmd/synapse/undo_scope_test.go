package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"synapseos/internal/telemetry"
	"synapseos/internal/undo"
)

// Undo asks before reverting a step done in another folder or another session,
// and with no one to ask it reverts nothing (D56, issue #218). Each test undoes
// for real and then reads what is left on disk and in the journal.

// sessionField is the session an entry records, as the journal writes it.
var sessionField = regexp.MustCompile(`,"session":"[^"]*"`)

// madeFile runs a step that creates made.txt in dir and returns its path.
func madeFile(t *testing.T, dir, home string, newSession bool) string {
	t.Helper()
	m := newFakeModel(t, runStep("touch made.txt"))
	if r := execSynapse(t, synapseRun{args: []string{"run", "make a file"}, env: m.env(), dir: dir, home: home, newSession: newSession}); r.code != exitOK {
		t.Fatalf("setup: exit %d %s", r.code, r.stderr)
	}
	p := filepath.Join(dir, "made.txt")
	if !fileExists(p) {
		t.Fatal("setup: made.txt was not created")
	}
	if n := len(journalEntries(t, home)); n != 1 {
		t.Fatalf("setup: %d journal entries, want 1", n)
	}
	return p
}

// A refused undo changes nothing and leaves the entry for an undo that is
// asked properly.
func assertRefused(t *testing.T, r synapseResult, made, home, where string) {
	t.Helper()
	if r.code != exitDeclined {
		t.Errorf("exit %d, want %d (declined)", r.code, exitDeclined)
	}
	if !fileExists(made) {
		t.Error("made.txt was removed: the undo ran on a scripted yes")
	}
	if n := len(journalEntries(t, home)); n != 1 {
		t.Errorf("%d journal entries after the refusal, want the entry kept", n)
	}
	if !strings.Contains(r.stderr, "Not undone") || !strings.Contains(r.stderr, where) {
		t.Errorf("stderr does not say why nothing was undone (want %q):\n%s", where, r.stderr)
	}
}

func TestAScriptedYesDoesNotUndoAStepFromAnotherFolder(t *testing.T) {
	dir, elsewhere, home := t.TempDir(), t.TempDir(), t.TempDir()
	made := madeFile(t, dir, home, false)
	r := execSynapse(t, synapseRun{args: []string{"undo"}, dir: elsewhere, home: home, stdin: "y\n"})
	assertRefused(t, r, made, home, "another folder")
	if !strings.Contains(r.stderr, dir) {
		t.Errorf("stderr does not name the folder the step was done in:\n%s", r.stderr)
	}
	// From the step's own folder the same scripted yes undoes it.
	r = execSynapse(t, synapseRun{args: []string{"undo"}, dir: dir, home: home, stdin: "y\n"})
	if r.code != exitOK || fileExists(made) {
		t.Fatalf("undo from the step's folder: exit %d, made.txt exists=%v\n%s", r.code, fileExists(made), r.stderr)
	}
}

func TestAScriptedYesDoesNotUndoAStepFromAnotherSession(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	// The step runs in a Unix session of its own, as in another terminal.
	made := madeFile(t, dir, home, true)
	r := execSynapse(t, synapseRun{args: []string{"undo"}, dir: dir, home: home, stdin: "y\n"})
	assertRefused(t, r, made, home, "another session")
}

func TestAStepFromAnotherFolderAndSessionNamesBoth(t *testing.T) {
	dir, elsewhere, home := t.TempDir(), t.TempDir(), t.TempDir()
	made := madeFile(t, dir, home, true)
	r := execSynapse(t, synapseRun{args: []string{"undo"}, dir: elsewhere, home: home, stdin: "y\n"})
	assertRefused(t, r, made, home, "another folder")
	if !strings.Contains(r.stderr, "another session") {
		t.Errorf("stderr does not say the session differs too:\n%s", r.stderr)
	}
}

func TestAnEntryWithNoRecordedSessionCountsAsAnotherSession(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	made := madeFile(t, dir, home, false)
	// An entry written before sessions were recorded.
	jp := filepath.Join(home, ".synapse", "undo.log")
	data, err := os.ReadFile(jp)
	if err != nil {
		t.Fatal(err)
	}
	stripped := sessionField.ReplaceAll(data, nil)
	if bytes.Equal(stripped, data) {
		t.Fatal("setup: the journal entry has no session field to remove")
	}
	if err := os.WriteFile(jp, stripped, 0o600); err != nil {
		t.Fatal(err)
	}
	r := execSynapse(t, synapseRun{args: []string{"undo"}, dir: dir, home: home, stdin: "y\n"})
	assertRefused(t, r, made, home, "another session")
}

func TestAStepFromThisFolderAndSessionStillUndoesOnAScriptedYes(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	made := madeFile(t, dir, home, false)
	// The same folder reached through a symlink is the same folder.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	r := execSynapse(t, synapseRun{args: []string{"undo"}, dir: link, home: home, stdin: "y\n"})
	if r.code != exitOK || fileExists(made) {
		t.Fatalf("exit %d, made.txt exists=%v\n%s%s", r.code, fileExists(made), r.stdout, r.stderr)
	}
	if strings.Contains(r.stdout, "another") {
		t.Errorf("a step from this folder and session was called another's:\n%s", r.stdout)
	}
}

// With a person at the terminal, undo asks a question that names the scope,
// and does what the answer says.
func TestAPersonIsAskedAboutAStepFromAnotherFolderAndTheAnswerHolds(t *testing.T) {
	for _, answer := range []bool{true, false} {
		dir := t.TempDir()
		t.Chdir(t.TempDir()) // undo runs in another folder
		journal := filepath.Join(t.TempDir(), "undo.log")
		made := filepath.Join(dir, "made.txt")
		writeFile(t, made, "x")
		e := undo.Entry{Timestamp: time.Now(), Command: "touch made.txt", Dir: dir, Session: undo.CurrentSession(), Created: []string{"made.txt"}}
		if err := undo.AppendJournal(journal, e); err != nil {
			t.Fatal(err)
		}
		var asked []string
		var out, errOut bytes.Buffer
		code := runUndo(func(q string) bool { asked = append(asked, q); return answer }, true, &out, &errOut, journal, nil, "")
		if len(asked) != 1 || !strings.Contains(asked[0], "another folder") || !strings.Contains(asked[0], "Undo it anyway?") {
			t.Fatalf("answer %v: asked %q, want one question naming another folder", answer, asked)
		}
		left, _, _ := undo.PeekLastJournal(journal)
		if answer {
			if code != exitOK || fileExists(made) {
				t.Errorf("yes: exit %d, made.txt exists=%v\n%s", code, fileExists(made), errOut.String())
			}
		} else {
			if code != exitDeclined || !fileExists(made) || left.Command != e.Command {
				t.Errorf("no: exit %d, made.txt exists=%v, entry kept=%v", code, fileExists(made), left.Command == e.Command)
			}
		}
	}
}

func TestAPersonIsAskedTheOrdinaryQuestionForAStepFromHere(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	journal := filepath.Join(t.TempDir(), "undo.log")
	made := filepath.Join(dir, "made.txt")
	writeFile(t, made, "x")
	if err := undo.AppendJournal(journal, undo.Entry{Timestamp: time.Now(), Command: "touch made.txt", Dir: dir, Session: undo.CurrentSession(), Created: []string{"made.txt"}}); err != nil {
		t.Fatal(err)
	}
	var asked []string
	var out, errOut bytes.Buffer
	if code := runUndo(func(q string) bool { asked = append(asked, q); return true }, true, &out, &errOut, journal, nil, ""); code != exitOK || fileExists(made) {
		t.Fatalf("exit %d, made.txt exists=%v\n%s\n%s", code, fileExists(made), out.String(), errOut.String())
	}
	if len(asked) != 1 || asked[0] != "apply this undo?" {
		t.Fatalf("asked %q, want the ordinary question", asked)
	}
}

// openPTY returns a pseudo-terminal: what is written to master is read from
// the terminal at slavePath, which a program sees as a person's terminal.
func openPTY(t *testing.T) (master *os.File, slavePath string) {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("no pseudo-terminals here: %v", err)
	}
	t.Cleanup(func() { m.Close() })
	var unlock int32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, m.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); e != 0 {
		t.Fatalf("unlocking the pseudo-terminal: %v", e)
	}
	var n uint32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, m.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n))); e != 0 {
		t.Fatalf("naming the pseudo-terminal: %v", e)
	}
	return m, fmt.Sprintf("/dev/pts/%d", n)
}

// Through the real main: with a terminal on stdin, undo of a step from
// another folder asks the scope question, and the typed answer holds.
func TestAtATerminalUndoAsksAboutAnotherFolderAndTheTypedAnswerHolds(t *testing.T) {
	for _, answer := range []string{"y", "n"} {
		dir, elsewhere, home := t.TempDir(), t.TempDir(), t.TempDir()
		made := madeFile(t, dir, home, false)
		master, slave := openPTY(t)
		// Typed ahead: the terminal holds the line until synapse reads it.
		if _, err := master.WriteString(answer + "\n"); err != nil {
			t.Fatal(err)
		}
		r := execSynapse(t, synapseRun{args: []string{"undo"}, dir: elsewhere, home: home, stdinFile: slave})
		if !strings.Contains(r.stderr, "in another folder") || !strings.Contains(r.stderr, "Undo it anyway?") {
			t.Fatalf("answer %s: the scope question was not asked:\n%s", answer, r.stderr)
		}
		if strings.Contains(r.stderr, "Not undone") {
			t.Fatalf("answer %s: refused as if no one were at a terminal:\n%s", answer, r.stderr)
		}
		switch answer {
		case "y":
			if r.code != exitOK || fileExists(made) {
				t.Errorf("yes: exit %d, made.txt exists=%v\n%s", r.code, fileExists(made), r.stderr)
			}
		case "n":
			if r.code != exitDeclined || !fileExists(made) || len(journalEntries(t, home)) != 1 {
				t.Errorf("no: exit %d, made.txt exists=%v, entries %d", r.code, fileExists(made), len(journalEntries(t, home)))
			}
		}
	}
}

// "undo" typed into a session fed by a pipe gets the same refusal (D56).
func TestASessionFedByAPipeRefusesUndoFromAnotherFolder(t *testing.T) {
	dir, elsewhere, home := t.TempDir(), t.TempDir(), t.TempDir()
	made := madeFile(t, dir, home, false)
	m := newFakeModel(t) // a model request would show as a step
	r := execSynapse(t, synapseRun{args: []string{"repl"}, env: m.env(), dir: elsewhere, home: home, stdin: "undo\n"})
	if m.steps.Load() != 0 {
		t.Errorf("a line was sent to the model")
	}
	if !strings.Contains(r.stderr, "Not undone") || !strings.Contains(r.stderr, "another folder") {
		t.Errorf("the session did not refuse:\nstdout:\n%s\nstderr:\n%s", r.stdout, r.stderr)
	}
	if !fileExists(made) || len(journalEntries(t, home)) != 1 {
		t.Errorf("made.txt exists=%v, entries %d: the undo ran", fileExists(made), len(journalEntries(t, home)))
	}
}

// A refusal is logged as its own outcome: no participant chose anything.
func TestARefusedUndoIsLoggedAsRefusedNotDeclined(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	journal := filepath.Join(t.TempDir(), "undo.log")
	writeFile(t, filepath.Join(dir, "made.txt"), "x")
	if err := undo.AppendJournal(journal, undo.Entry{Timestamp: time.Now(), Command: "touch made.txt", Dir: dir, Session: undo.CurrentSession(), Created: []string{"made.txt"}}); err != nil {
		t.Fatal(err)
	}
	var log, out, errOut bytes.Buffer
	if code := runUndo(func(string) bool { t.Fatal("asked with no one there"); return false }, false, &out, &errOut, journal, telemetry.New(&log, "P01"), "T1"); code != exitDeclined {
		t.Fatalf("exit %d, want %d", code, exitDeclined)
	}
	if !strings.Contains(log.String(), `"outcome":"refused"`) || strings.Contains(log.String(), `"outcome":"declined"`) {
		t.Fatalf("study log = %s, want one refused undo", log.String())
	}
}
