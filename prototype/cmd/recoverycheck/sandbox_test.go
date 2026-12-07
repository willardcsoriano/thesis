package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/testenv"
)

func workingBwrap(t *testing.T) string {
	t.Helper()
	bw, ok := bwrapWorks()
	if !ok {
		testenv.Unavailable(t, "bubblewrap is not usable here")
	}
	return bw
}

// unlistableTempDir points TMPDIR at a directory below one this user can pass
// through but not list, the layout libpam-tmpdir gives every user (/tmp/user is
// root's, mode 0711). bubblewrap cannot mount at a path below such a directory
// unless it is masked first (#186). Mode 0311 stands in for 0711, because the
// owner of a 0711 directory can still list it.
func unlistableTempDir(t *testing.T) string {
	t.Helper()
	top := filepath.Join(t.TempDir(), "top")
	tmp := filepath.Join(top, "1000")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(top, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(top, 0o755) })
	if f, err := os.Open(top); err == nil {
		f.Close()
		testenv.Unavailable(t, "a 0311 directory can be listed here (running as root?)")
	}
	t.Setenv("TMPDIR", tmp)
	return tmp
}

func TestSandboxSelfTestUnderUnlistableTempDir(t *testing.T) {
	bw := workingBwrap(t)
	unlistableTempDir(t)
	if err := sandboxSelfTest(bw); err != nil {
		t.Fatalf("self-test with the fixture under an unlistable directory: %v", err)
	}
}

func TestSandboxRunUnderUnlistableTempDir(t *testing.T) {
	bw := workingBwrap(t)
	tmp := unlistableTempDir(t)
	wd, err := os.MkdirTemp("", "rc-fix-")
	if err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(tmp, "sibling.txt")
	if err := os.WriteFile(sibling, []byte("host\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	exit, _, err := sandboxRun(bw, wd, "echo in > inside.txt; echo out > "+filepath.Join(tmp, "escape.txt")+"; echo gone > "+sibling, "")
	if err != nil {
		t.Fatalf("sandboxRun: %v", err)
	}
	if exit == 0 {
		t.Errorf("exit = 0; the writes outside the fixture should have failed the script's last command")
	}
	if b, err := os.ReadFile(filepath.Join(wd, "inside.txt")); err != nil || string(b) != "in\n" {
		t.Errorf("write inside the fixture: %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "escape.txt")); err == nil {
		t.Errorf("a write beside the fixture, under the masked directory, reached the host")
	}
	if b, _ := os.ReadFile(sibling); string(b) != "host\n" {
		t.Errorf("a host file beside the fixture was changed: %q", b)
	}
}

// A command that exits 1 and a sandbox that never started both make bubblewrap
// exit 1. Only the first may be scored; the second must be an error.
func TestSandboxRunTellsSetupFailureFromCommandFailure(t *testing.T) {
	bw := workingBwrap(t)
	wd := t.TempDir()
	exit, _, err := sandboxRun(bw, wd, "exit 1", "")
	if err != nil || exit != 1 {
		t.Fatalf("command exiting 1: exit=%d err=%v, want 1 and no error", exit, err)
	}
	exit, _, err = sandboxRun(bw, wd, "exit 0", "")
	if err != nil || exit != 0 {
		t.Fatalf("command exiting 0: exit=%d err=%v", exit, err)
	}
	missing := filepath.Join(wd, "does-not-exist")
	_, _, err = sandboxRun(bw, missing, "true", "")
	if err == nil || !strings.Contains(err.Error(), "bubblewrap did not run the command") {
		t.Fatalf("binding a missing fixture: err=%v, want the setup failure reported", err)
	}
}
