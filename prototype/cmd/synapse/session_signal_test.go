package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// signalWhen signals the running synapse once ready reports true, giving up
// after ten seconds so a broken setup fails instead of hanging.
func signalWhen(sig syscall.Signal, ready func() bool) func(*os.Process) {
	return func(p *os.Process) {
		go func() {
			for end := time.Now().Add(10 * time.Second); !ready() && time.Now().Before(end); {
				time.Sleep(20 * time.Millisecond)
			}
			p.Signal(sig)
		}()
	}
}

// SIGTERM or SIGHUP to synapse alone, as a service manager or a closing
// terminal sends it, stops the running command in a session too (#319).
func TestEndSignalStopsTheCommandInASession(t *testing.T) {
	for _, mode := range []string{"repl", "scratch"} {
		for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
			t.Run(mode+" "+sig.String(), func(t *testing.T) {
				dir, home := t.TempDir(), t.TempDir()
				started, late := filepath.Join(dir, "started.txt"), filepath.Join(dir, "late.txt")
				// Nothing here needs an OK, which a piped session cannot give.
				m := newFakeModel(t, runStep("touch started.txt; sleep 3; touch late.txt"))
				r := execSynapse(t, synapseRun{
					args: []string{mode}, env: m.env(), dir: dir, home: home,
					stdin: "make the files\n", holdStdin: true,
					started: signalWhen(sig, func() bool { return fileExists(started) }),
				})
				if !fileExists(started) {
					t.Fatalf("setup: the command did not run; stdout:\n%s\nstderr:\n%s", r.stdout, r.stderr)
				}
				if r.code != 128+int(sig) {
					t.Errorf("exit %d, want %d; stderr:\n%s", r.code, 128+int(sig), r.stderr)
				}
				time.Sleep(4 * time.Second) // past the command's own sleep
				if fileExists(late) {
					t.Fatal("late.txt appeared: the command went on after synapse was signalled")
				}
				undone := execSynapse(t, synapseRun{args: []string{"undo"}, env: m.env(), dir: dir, home: home, stdin: "y\n"})
				if fileExists(started) {
					t.Errorf("undo did not remove started.txt; exit %d, stdout:\n%s\nstderr:\n%s", undone.code, undone.stdout, undone.stderr)
				}
			})
		}
	}
}

// The TUI, on a pseudo-terminal through the real main, does the same, and ends
// on a SIGINT sent to it too.
func TestEndSignalStopsTheCommandInTheTUI(t *testing.T) {
	for _, mode := range [][]string{{"tui"}, {"tui", "scratch"}} {
		for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT} {
			t.Run(strings.Join(mode, " ")+" "+sig.String(), func(t *testing.T) {
				dir, home := t.TempDir(), t.TempDir()
				started, late := filepath.Join(dir, "started.txt"), filepath.Join(dir, "late.txt")
				// Twice: the request that warms the model up takes one.
				step := runStep("touch started.txt; sleep 3; touch late.txt")
				m := newFakeModel(t, step, step)
				master, slave := openPTY(t)
				signal := signalWhen(sig, func() bool { return fileExists(started) })
				r := execSynapse(t, synapseRun{
					args: mode, env: m.env(), dir: dir, home: home, stdinFile: slave,
					started: func(p *os.Process) {
						signal(p)
						go func() {
							// Typed once the program reads keys one at a time.
							time.Sleep(time.Second)
							master.WriteString("make the files\r")
						}()
					},
				})
				if !fileExists(started) {
					t.Fatalf("setup: the command did not run; exit %d, stderr:\n%s", r.code, r.stderr)
				}
				if r.code != 128+int(sig) {
					t.Errorf("exit %d, want %d; stderr:\n%s", r.code, 128+int(sig), r.stderr)
				}
				time.Sleep(4 * time.Second) // past the command's own sleep
				if fileExists(late) {
					t.Fatal("late.txt appeared: the command went on after synapse was signalled")
				}
				if len(journalEntries(t, home)) != 1 {
					t.Errorf("journal has %d entries, want the one command", len(journalEntries(t, home)))
				}
			})
		}
	}
}

// At the prompt, with nothing running, the same signals end the session.
func TestEndSignalEndsAnIdleSession(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			dir := t.TempDir()
			made := filepath.Join(dir, "made.txt")
			m := newFakeModel(t, runStep("touch made.txt"))
			done := time.Time{}
			r := execSynapse(t, synapseRun{
				args: []string{"repl"}, env: m.env(), dir: dir,
				stdin: "make a file\n", holdStdin: true,
				started: signalWhen(sig, func() bool {
					// A second after the file appears the task is over.
					if done.IsZero() && fileExists(made) {
						done = time.Now()
					}
					return !done.IsZero() && time.Since(done) > time.Second
				}),
			})
			if r.code != 128+int(sig) {
				t.Errorf("exit %d, want %d; stderr:\n%s", r.code, 128+int(sig), r.stderr)
			}
		})
	}
}
