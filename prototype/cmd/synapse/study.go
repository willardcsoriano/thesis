package main

// Study capture (#302). With SYNAPSE_STUDY_DIR set, every command the loop is
// about to run or to ask about is preceded by a copy of the working folder in
// <dir>/snapshots/<seq>/, and the session log says which copy belongs to which
// command, so each one can be replayed and scored afterwards.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"synapseos/internal/gate"
	"synapseos/internal/telemetry"
)

// studyCapture snapshots wd for this step and writes the step's command_issued
// with the snapshot and the analysis's decision. It does nothing when study
// capture is off or the step was already captured. On error the event is still
// written, without a snapshot, and the caller must not run the command.
func (c *loopConfig) studyCapture(step int, wd string, gd *gate.Decision) error {
	if c.studyDir == "" || c.capturedStep == step {
		return nil
	}
	c.capturedStep = step
	info := telemetry.StudyCapture{Cwd: wd}
	verdict := ""
	if gd != nil {
		verdict = gd.Verdict.Class.String()
		confident := gd.Confident
		info.Confident, info.Reasons = &confident, gd.Verdict.Reasons
		for _, p := range gd.Plan.Captures {
			info.CapturePlan = append(info.CapturePlan, telemetry.PlannedCapture{
				Mechanism: string(p.Mechanism), Path: p.Path, Bytes: p.Bytes, Inverse: p.Inverse, Sudo: p.Sudo,
			})
		}
	}
	seq, err := snapshotFolder(c.studyDir, wd)
	info.Snapshot = seq
	_ = c.telemetry.ReleaseCommandIssued(verdict, info) // reported through OnError
	return err
}

// studyCaptureFailed says why a command was not run: a study command with no
// snapshot cannot be scored.
func (c *loopConfig) studyCaptureFailed(errOut io.Writer, err error) {
	detail := err.Error()
	if len(detail) > 300 {
		detail = detail[:300] + "…"
	}
	c.problem(errOut, "I couldn't save the study copy of this folder, so I did not run the command. Please tell the facilitator.", detail,
		"error: study capture failed, so the command was not run: "+detail+"\n")
}

// snapshotFolder copies wd to the next free <studyDir>/snapshots/<seq> with
// cp -a, which keeps modes, symlinks and mtimes, and returns seq. A copy that
// fails is removed, so a snapshot that exists is a complete one.
func snapshotFolder(studyDir, wd string) (string, error) {
	if wd == "" {
		return "", errors.New("the working folder is unknown")
	}
	if err := outsideFolder(studyDir, wd); err != nil {
		return "", err
	}
	root := filepath.Join(studyDir, "snapshots")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	// Numbered after the highest there, so sessions sharing a study folder
	// never reuse or overwrite one.
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	last := 0
	for _, e := range entries {
		if n, err := strconv.Atoi(e.Name()); err == nil && n > last {
			last = n
		}
	}
	var seq, dest string
	for n := last + 1; ; n++ {
		seq = fmt.Sprintf("%04d", n)
		dest = filepath.Join(root, seq)
		err := os.Mkdir(dest, 0o700)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	if out, err := exec.Command("cp", "-a", "--", wd+"/.", dest).CombinedOutput(); err != nil {
		_ = os.RemoveAll(dest)
		return "", fmt.Errorf("copy %s: %w: %s", wd, err, strings.TrimSpace(string(out)))
	}
	return seq, nil
}

// outsideFolder refuses a study folder inside the folder being copied, which
// would copy every earlier snapshot into the next one.
func outsideFolder(studyDir, wd string) error {
	d, err := filepath.EvalSymlinks(studyDir)
	if err != nil {
		return fmt.Errorf("study folder: %w", err)
	}
	if d, err = filepath.Abs(d); err != nil {
		return err
	}
	w, err := filepath.EvalSymlinks(wd)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(w, d)
	if err != nil {
		return err
	}
	if rel == "." || rel != ".." && !strings.HasPrefix(rel, "../") {
		return fmt.Errorf("the study folder %s is inside the folder being copied (%s); put it somewhere else", d, w)
	}
	return nil
}

// checkStudyDir accepts an existing, writable folder outside the current one.
func checkStudyDir(v string) error {
	fi, err := os.Stat(v)
	if err != nil || !fi.IsDir() {
		return errors.New("is not an existing folder")
	}
	if syscall.Access(v, 2) != nil { // W_OK
		return errors.New("is not writable")
	}
	wd, err := os.Getwd()
	if err != nil {
		return nil // the loop reports a missing working folder itself
	}
	return outsideFolder(v, wd)
}
