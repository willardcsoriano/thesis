package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/telemetry"
)

// studyRig is a prepared folder, a study folder and a session log, driven
// through the real program so that real commands run.
type studyRig struct{ work, study, log string }

func newStudyRig(t *testing.T) studyRig {
	t.Helper()
	r := studyRig{work: t.TempDir(), study: t.TempDir(), log: filepath.Join(t.TempDir(), "session.jsonl")}
	writeMode(t, filepath.Join(r.work, "a.txt"), "alpha", 0o640)
	writeMode(t, filepath.Join(r.work, "sub", "b.sh"), "#!/bin/sh\n", 0o755)
	if err := os.Symlink("a.txt", filepath.Join(r.work, "link")); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, p := range []string{"a.txt", "sub/b.sh", "sub"} {
		if err := os.Chtimes(filepath.Join(r.work, p), old, old); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func writeMode(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// env is the model's environment plus study capture.
func (r studyRig) env(m *fakeModel) []string {
	return append(m.env(), "SYNAPSE_STUDY_DIR="+r.study, "SYNAPSE_SESSION_LOG="+r.log, "SYNAPSE_PARTICIPANT=P01")
}

func (r studyRig) events(t *testing.T) []telemetry.Event {
	t.Helper()
	var evs []telemetry.Event
	for _, line := range strings.Split(strings.TrimSpace(readString(t, r.log)), "\n") {
		var e telemetry.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		evs = append(evs, e)
	}
	return evs
}

func ofType(evs []telemetry.Event, want telemetry.EventType) []telemetry.Event {
	var out []telemetry.Event
	for _, e := range evs {
		if e.Type == want {
			out = append(out, e)
		}
	}
	return out
}

func (r studyRig) snapshot(seq string) string { return filepath.Join(r.study, "snapshots", seq) }

func readString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestStudyCaptureSnapshotsTheFolderAsItWasBeforeEachCommand(t *testing.T) {
	r := newStudyRig(t)
	m := newFakeModel(t, runStep("touch new.txt"), runStep("cp a.txt copy.txt"), runStep("cp sub/b.sh a.txt"))
	res := execSynapse(t, synapseRun{args: []string{"run", "make two files"}, env: r.env(m), dir: r.work, stdin: "y\ny\ny\n"})
	if res.code != exitOK {
		t.Fatalf("exit %d; stderr:\n%s", res.code, res.stderr)
	}
	if got := readString(t, filepath.Join(r.work, "copy.txt")); got != "alpha" {
		t.Fatalf("the commands did not run: copy.txt = %q", got)
	}

	first, second := r.snapshot("0001"), r.snapshot("0002")
	for _, gone := range []string{"new.txt", "copy.txt"} {
		if _, err := os.Lstat(filepath.Join(first, gone)); !os.IsNotExist(err) {
			t.Errorf("0001 holds %s, which did not exist before the first command: %v", gone, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(second, "new.txt")); err != nil {
		t.Errorf("0002 lacks what the first command made: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(second, "copy.txt")); !os.IsNotExist(err) {
		t.Errorf("0002 holds what its own command made: %v", err)
	}
	if got := readString(t, filepath.Join(first, "a.txt")); got != "alpha" {
		t.Errorf("a.txt = %q", got)
	}
	if target, err := os.Readlink(filepath.Join(first, "link")); err != nil || target != "a.txt" {
		t.Errorf("link -> %q, %v", target, err)
	}
	for p, mode := range map[string]os.FileMode{"a.txt": 0o640, "sub/b.sh": 0o755} {
		fi, err := os.Stat(filepath.Join(first, p))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != mode || fi.ModTime().Year() != 2020 {
			t.Errorf("%s: mode %v mtime %v", p, fi.Mode().Perm(), fi.ModTime())
		}
	}
	if fi, err := os.Stat(filepath.Join(first, "sub")); err != nil || fi.ModTime().Year() != 2020 {
		t.Errorf("sub: %v, %v", fi, err)
	}

	evs := r.events(t)
	req := ofType(evs, telemetry.Request)
	if len(req) != 1 || req[0].Request != "make two files" {
		t.Errorf("request events: %+v", req)
	}
	issued := ofType(evs, telemetry.CommandIssued)
	// DONE is a proposal that never reaches run-or-ask: logged, not captured.
	if len(issued) != 4 || issued[3].Command != "DONE" || issued[3].Snapshot != "" {
		t.Fatalf("command_issued: %+v", issued)
	}
	wd, _ := filepath.EvalSymlinks(r.work)
	for i, want := range []string{"0001", "0002", "0003"} {
		e := issued[i]
		if e.Snapshot != want || e.Cwd != wd || e.Verdict == "" || e.Confident == nil {
			t.Errorf("command_issued %d: %+v", i, e)
		}
		if e.TaskID != req[0].TaskID {
			t.Errorf("command_issued %d belongs to task %q, the request to %q", i, e.TaskID, req[0].TaskID)
		}
	}
	// The overwrite's plan says what has to be saved.
	if !slices.ContainsFunc(issued[2].CapturePlan, func(p telemetry.PlannedCapture) bool {
		return p.Mechanism != "" && filepath.Base(p.Path) == "a.txt"
	}) {
		t.Errorf("capture plan of the overwrite: %+v", issued[2].CapturePlan)
	}
	if got := readString(t, filepath.Join(r.snapshot("0003"), "a.txt")); got != "alpha" {
		t.Errorf("0003 a.txt = %q, want it as it was before the overwrite", got)
	}
	// The order the log is read in: proposal before its result.
	var order []telemetry.EventType
	for _, e := range evs {
		if e.Step == 1 && (e.Type == telemetry.CommandIssued || e.Type == telemetry.CommandResult) {
			order = append(order, e.Type)
		}
	}
	if want := []telemetry.EventType{telemetry.CommandIssued, telemetry.CommandResult}; !slices.Equal(order, want) {
		t.Errorf("step 1 order %v, want %v", order, want)
	}
}

// A declined command is scored too, and a later session never reuses a number.
func TestStudyCaptureSnapshotsADeclinedCommandAndKeepsCounting(t *testing.T) {
	r := newStudyRig(t)
	for i, want := range []string{"0001", "0002"} {
		m := newFakeModel(t, runStep("find . -name a.txt -exec rm {} +"))
		res := execSynapse(t, synapseRun{args: []string{"run", "remove a.txt"}, env: r.env(m), dir: r.work, stdin: "n\n"})
		if res.code != exitDeclined {
			t.Fatalf("exit %d, want %d; stderr:\n%s", res.code, exitDeclined, res.stderr)
		}
		if got := readString(t, filepath.Join(r.work, "a.txt")); got != "alpha" {
			t.Fatalf("a declined command ran")
		}
		if got := readString(t, filepath.Join(r.snapshot(want), "a.txt")); got != "alpha" {
			t.Errorf("%s: a.txt = %q", want, got)
		}
		evs := r.events(t)
		issued := ofType(evs, telemetry.CommandIssued)
		if len(issued) != i+1 || issued[i].Snapshot != want {
			t.Fatalf("command_issued: %+v", issued)
		}
		entries, err := os.ReadDir(filepath.Join(r.study, "snapshots"))
		if err != nil || len(entries) != i+1 {
			t.Errorf("want one snapshot per command, got %v, %v", entries, err)
		}
		if len(ofType(evs, telemetry.ConfirmationTriggered)) != i+1 {
			t.Errorf("the prompt was not logged")
		}
	}
}

// What cannot be captured cannot be scored, so it is not run.
func TestStudyCaptureFailureStopsTheCommand(t *testing.T) {
	r := newStudyRig(t)
	writeMode(t, filepath.Join(r.work, "unreadable"), "x", 0)
	m := newFakeModel(t, runStep("touch new.txt"))
	res := execSynapse(t, synapseRun{args: []string{"run", "make a file"}, env: r.env(m), dir: r.work, stdin: "y\n"})
	if res.code == exitOK {
		t.Errorf("exit 0; stderr:\n%s", res.stderr)
	}
	if _, err := os.Lstat(filepath.Join(r.work, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("the command ran without a snapshot: %v", err)
	}
	if !strings.Contains(res.stderr, "study capture failed") {
		t.Errorf("stderr does not say why:\n%s", res.stderr)
	}
	issued := ofType(r.events(t), telemetry.CommandIssued)
	if len(issued) != 1 || issued[0].Snapshot != "" {
		t.Errorf("command_issued: %+v", issued)
	}
	if entries, _ := os.ReadDir(filepath.Join(r.study, "snapshots")); len(entries) != 0 {
		t.Errorf("a partial snapshot was left: %v", entries)
	}
}

func TestStudyFolderInsideTheWorkingFolderIsRefused(t *testing.T) {
	for _, via := range []string{"direct", "symlink", "same"} {
		t.Run(via, func(t *testing.T) {
			r := newStudyRig(t)
			inside := filepath.Join(r.work, "study")
			if err := os.Mkdir(inside, 0o755); err != nil {
				t.Fatal(err)
			}
			switch via {
			case "direct":
				r.study = inside
			case "symlink":
				r.study = filepath.Join(t.TempDir(), "elsewhere")
				if err := syscall.Symlink(inside, r.study); err != nil {
					t.Fatal(err)
				}
			case "same":
				r.study = r.work
			}
			m := newFakeModel(t, runStep("touch new.txt"))
			res := execSynapse(t, synapseRun{args: []string{"run", "make a file"}, env: r.env(m), dir: r.work, stdin: "y\n"})
			if res.code != exitUsage || m.steps.Load() != 0 {
				t.Errorf("exit %d after %d model steps; stderr:\n%s", res.code, m.steps.Load(), res.stderr)
			}
		})
	}
}

// The variable is checked at start-up, but cd can move into the study folder's
// parent later, so the copy itself refuses too.
func TestSnapshotRefusesAFolderHoldingTheStudyFolder(t *testing.T) {
	r := newStudyRig(t)
	inside := filepath.Join(r.work, "study")
	if err := os.Mkdir(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	if seq, err := snapshotFolder(inside, r.work); err == nil {
		t.Fatalf("copied a folder into itself as %s", seq)
	}
}

func TestWithoutStudyDirTheLogIsUnchanged(t *testing.T) {
	r := newStudyRig(t)
	m := newFakeModel(t, runStep("touch new.txt"))
	res := execSynapse(t, synapseRun{args: []string{"run", "make a file"}, dir: r.work, stdin: "y\n",
		env: append(m.env(), "SYNAPSE_SESSION_LOG="+r.log, "SYNAPSE_PARTICIPANT=P01")})
	if res.code != exitOK {
		t.Fatalf("exit %d; stderr:\n%s", res.code, res.stderr)
	}
	raw := readString(t, r.log)
	for _, field := range []string{`"event_type":"request"`, `"request"`, `"snapshot"`, `"cwd"`, `"verdict"`, `"confident"`, `"capture_plan"`, `"reasons"`} {
		if strings.Contains(raw, field) {
			t.Errorf("the log holds %s with study capture off:\n%s", field, raw)
		}
	}
}

func TestStudyDirWithoutASessionLogIsRefused(t *testing.T) {
	m := newFakeModel(t, runStep("touch new.txt"))
	res := execSynapse(t, synapseRun{args: []string{"run", "make a file"}, env: append(m.env(), "SYNAPSE_STUDY_DIR="+t.TempDir())})
	if res.code != exitUsage || m.steps.Load() != 0 || !strings.Contains(res.stderr, "SYNAPSE_SESSION_LOG") {
		t.Errorf("exit %d after %d model steps; stderr:\n%s", res.code, m.steps.Load(), res.stderr)
	}
}

// Step numbers restart with each request, so a second request in one session
// must still be captured.
func TestStudyCaptureCoversEveryRequestOfASession(t *testing.T) {
	r := newStudyRig(t)
	m := newFakeModel(t, runStep("touch one"), stepDecision{Action: "done"}, runStep("touch two"))
	res := execSynapse(t, synapseRun{args: []string{"repl"}, env: r.env(m), dir: r.work, stdin: "make one\nmake two\n"})
	if res.code != exitOK {
		t.Fatalf("exit %d; stderr:\n%s", res.code, res.stderr)
	}
	evs := r.events(t)
	if req := ofType(evs, telemetry.Request); len(req) != 2 || req[1].Request != "make two" {
		t.Errorf("request events: %+v", req)
	}
	var got []string
	for _, e := range ofType(evs, telemetry.CommandIssued) {
		if e.Snapshot != "" {
			got = append(got, e.Snapshot+" "+e.Command)
		}
	}
	if want := []string{"0001 touch one", "0002 touch two"}; !slices.Equal(got, want) {
		t.Errorf("captured %q, want %q", got, want)
	}
	if _, err := os.Lstat(filepath.Join(r.snapshot("0002"), "one")); err != nil {
		t.Errorf("0002 lacks the first request's file: %v", err)
	}
}
