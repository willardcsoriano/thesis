package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// synapse ended in the middle of a command that removes files: what it had
// removed comes back with undo, and what it had not reached is left alone
// (#312). The command ends synapse itself, so the moment is exact.
func TestUndoAfterSynapseIsEndedDuringACommand(t *testing.T) {
	for _, sig := range []string{"HUP", "TERM", "KILL"} {
		t.Run(sig, func(t *testing.T) {
			dir, home := t.TempDir(), t.TempDir()
			writeFile(t, filepath.Join(dir, "a.txt"), "first")
			writeFile(t, filepath.Join(dir, "b.txt"), "second")
			// $PPID is synapse and $$ the command's own shell.
			command := "rm a.txt; kill -" + sig + " $PPID $$; sleep 5; rm b.txt"
			// One command, then done; run asks for the model list first.
			var steps atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/tags" {
					w.Write([]byte(`{"models":[]}`))
					return
				}
				d := stepDecision{Action: "done"}
				if steps.Add(1) == 1 {
					d = runStep(command)
				}
				raw, _ := json.Marshal(d)
				json.NewEncoder(w).Encode(ollama.GenerateResponse{Response: string(raw), Done: true})
			}))
			defer srv.Close()
			env := []string{"SYNAPSE_OLLAMA=" + srv.URL}
			stdin := filepath.Join(t.TempDir(), "in")
			writeFile(t, stdin, "y\n")

			execSynapse(t, synapseRun{args: []string{"run", "remove the files"}, stdinFile: stdin, dir: dir, home: home, env: env})
			if fileExists(filepath.Join(dir, "a.txt")) || !fileExists(filepath.Join(dir, "b.txt")) {
				t.Fatal("setup: the command was not cut off between its two removals")
			}

			t.Setenv("HOME", home)
			t.Chdir(dir)
			journal, err := undo.DefaultJournalPath()
			if err != nil {
				t.Fatal(err)
			}
			var out, errOut bytes.Buffer
			code := runUndo(func(string) bool { return true }, true, &out, &errOut, journal, nil, "t")
			if code != 0 {
				t.Fatalf("undo: exit %d\n%s%s", code, out.String(), errOut.String())
			}
			for name, want := range map[string]string{"a.txt": "first", "b.txt": "second"} {
				if got, _ := os.ReadFile(filepath.Join(dir, name)); string(got) != want {
					t.Errorf("%s = %q, want %q\n%s", name, got, want, out.String())
				}
			}
			// SIGKILL leaves synapse no chance to write anything afterwards.
			if sig == "KILL" && !strings.Contains(out.String(), "did not finish") {
				t.Errorf("undo does not say the step was cut off:\n%s", out.String())
			}
		})
	}
}

// Under the strict analysis the entry is on disk while the command runs, and
// one finished entry replaces it.
func TestJournalHoldsTheEntryWhileTheCommandRuns(t *testing.T) {
	t.Setenv("SYNAPSE_ANALYSIS", "strict")
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(dir)
	writeFile(t, filepath.Join(dir, "a.txt"), "first")
	journal := filepath.Join(home, "undo.log")
	srv := scriptedStructuredServer(t,
		runStep("rm a.txt; cp '"+journal+"' seen.txt"), stepDecision{Action: "done"})
	defer srv.Close()

	var out, errOut bytes.Buffer
	runLoop(context.Background(), ollama.New(srv.URL), "m", "remove a.txt",
		func(string) bool { return true }, &out, &errOut, journal)

	seen, err := os.ReadFile(filepath.Join(dir, "seen.txt"))
	if err != nil || !strings.Contains(string(seen), `"pending":true`) || !strings.Contains(string(seen), "a.txt") {
		t.Fatalf("journal during the command = %q (%v)\n%s%s", seen, err, out.String(), errOut.String())
	}
	after, _ := os.ReadFile(journal)
	if strings.Contains(string(after), `"pending"`) || strings.Count(string(after), "\n") != 1 {
		t.Fatalf("journal after the command = %q", after)
	}
}

// A command that never started leaves no entry in front of the last real one.
func TestNoEntryForACommandThatDidNotStart(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(dir)
	writeFile(t, filepath.Join(dir, "a.txt"), "first")
	journal := filepath.Join(home, "undo.log")
	srv := scriptedStructuredServer(t, runStep("rm a.txt"), stepDecision{Action: "done"})
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ctx, stop := context.WithCancel(ctx)
	var out, errOut bytes.Buffer
	runLoop(ctx, ollama.New(srv.URL), "m", "remove a.txt",
		func(string) bool { stop(); return true }, &out, &errOut, journal)

	if !fileExists(filepath.Join(dir, "a.txt")) || !strings.Contains(errOut.String(), "did not run") {
		t.Fatalf("setup: the command ran\n%s%s", out.String(), errOut.String())
	}
	if b, _ := os.ReadFile(journal); len(b) != 0 {
		t.Fatalf("journal = %q, want empty", b)
	}
}

// An entry cut off before anything changed is dropped, saying why.
func TestUndoDropsAStepThatChangedNothing(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(t.TempDir(), "undo.log")
	if err := undo.AppendJournal(journal, undo.Entry{Command: "sleep 9; touch x", Dir: dir, Created: []string{"x"}, Pending: true}); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	runUndo(func(string) bool { t.Fatal("asked about nothing"); return false }, true, &out, &errOut, journal, nil, "t")
	if !strings.Contains(out.String(), "stopped before it changed anything") {
		t.Errorf("output: %s%s", out.String(), errOut.String())
	}
	if _, ok, _ := undo.PeekLastJournal(journal); ok {
		t.Error("the entry is still in the journal")
	}
}

// While the writer is alive its command may still be running: undoing then
// would leave the history with an entry that cannot apply.
func TestUndoIsRefusedWhileTheStepRuns(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	journal := filepath.Join(t.TempDir(), "undo.log")
	writer := exec.Command("sleep", "30")
	if err := writer.Start(); err != nil {
		t.Fatal(err)
	}
	defer writer.Process.Kill()
	writeFile(t, filepath.Join(dir, "x"), "made")
	entry := undo.Entry{Command: "touch x; sleep 30", Dir: dir, Created: []string{"x"}, Pending: true, Writer: undo.WriterID(writer.Process.Pid)}
	if err := undo.AppendJournal(journal, entry); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := runUndo(func(string) bool { t.Fatal("asked while the step runs"); return false }, true, &out, &errOut, journal, nil, "t")
	if code == 0 || !strings.Contains(errOut.String(), "still running") || !fileExists(filepath.Join(dir, "x")) {
		t.Fatalf("code %d\n%s%s", code, out.String(), errOut.String())
	}

	writer.Process.Kill()
	writer.Wait()
	if code = runUndo(func(string) bool { return true }, true, &out, &errOut, journal, nil, "t"); code != 0 || fileExists(filepath.Join(dir, "x")) {
		t.Fatalf("after the writer ended: code %d\n%s%s", code, out.String(), errOut.String())
	}
}
