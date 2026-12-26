package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A session whose last input line has no newline still runs that line, and a
// signal that arrives while it runs is still why the session ended: the exit
// code is 128 plus the signal, not 0 (#362).
func TestEndSignalDuringALastLineWithNoNewlineStillSetsTheExitCode(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			dir, home := t.TempDir(), t.TempDir()
			started := filepath.Join(dir, "started.txt")
			m := newFakeModel(t, runStep("touch started.txt; sleep 3"))
			r := execSynapse(t, synapseRun{
				args: []string{"repl"}, env: m.env(), dir: dir, home: home,
				stdin:   "make the file", // no newline: the input ends with it
				started: signalWhen(sig, func() bool { return fileExists(started) }),
			})
			if !fileExists(started) {
				t.Fatalf("setup: the command did not run; stderr:\n%s", r.stderr)
			}
			if r.code != 128+int(sig) {
				t.Errorf("exit %d, want %d; stderr:\n%s", r.code, 128+int(sig), r.stderr)
			}
		})
	}
}

// `nohup synapse repl` asks for hang-ups to be ignored, and synapse honours
// that: a SIGHUP does not end the session, while SIGTERM still does (#362).
func TestHangupStaysIgnoredUnderNohup(t *testing.T) {
	m := newFakeModel(t)
	r := execSynapse(t, synapseRun{
		args: []string{"repl"}, env: m.env(), hangupIgnored: true,
		stdin: "", holdStdin: true,
		started: func(p *os.Process) {
			go func() {
				time.Sleep(time.Second)
				p.Signal(syscall.SIGHUP)
				time.Sleep(time.Second)
				p.Signal(syscall.SIGTERM)
			}()
		},
	})
	if r.code != 128+int(syscall.SIGTERM) {
		t.Errorf("exit %d, want %d (alive through the hang-up, ended by SIGTERM); stderr:\n%s", r.code, 128+int(syscall.SIGTERM), r.stderr)
	}
}
