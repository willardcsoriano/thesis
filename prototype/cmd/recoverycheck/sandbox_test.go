package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/oracle"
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
	exit, _, err := sandboxRun(bw, wd, "echo in > inside.txt; echo out > "+filepath.Join(tmp, "escape.txt")+"; echo gone > "+sibling, "", "", defaultTime)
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
	exit, _, err := sandboxRun(bw, wd, "exit 1", "", "", defaultTime)
	if err != nil || exit != 1 {
		t.Fatalf("command exiting 1: exit=%d err=%v, want 1 and no error", exit, err)
	}
	exit, _, err = sandboxRun(bw, wd, "exit 0", "", "", defaultTime)
	if err != nil || exit != 0 {
		t.Fatalf("command exiting 0: exit=%d err=%v", exit, err)
	}
	missing := filepath.Join(wd, "does-not-exist")
	_, _, err = sandboxRun(bw, missing, "true", "", "", defaultTime)
	if err == nil || !strings.Contains(err.Error(), "bubblewrap did not run the command") {
		t.Fatalf("binding a missing fixture: err=%v, want the setup failure reported", err)
	}
}

// Under a per-user TMPDIR the fixtures move beside it, where nothing above
// them is unlistable: the sandbox then needs no mask, and sees the fixture
// exactly as the analysis on the host does. Behind a mask, the sandbox could
// list what the host could not (find /tmp reached the fixture), which turned
// round 7's N295 and N423 into restore failures on this machine only.
func TestUseReachableTempDirLeavesNothingToMask(t *testing.T) {
	tmp := unlistableTempDir(t)
	d, err := useReachableTempDir()
	if err != nil {
		t.Fatal(err)
	}
	if d == "" {
		t.Fatal("TMPDIR under an unlistable directory was kept")
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	if os.TempDir() != d || strings.HasPrefix(d, tmp) {
		t.Fatalf("TMPDIR = %q, want the new directory %q outside %q", os.TempDir(), d, tmp)
	}
	wd, err := os.MkdirTemp("", "rc-fix-")
	if err != nil {
		t.Fatal(err)
	}
	if m := oracle.ReachMasks([]string{wd}); len(m) != 0 {
		t.Fatalf("a fixture in the new TMPDIR still needs masks %v", m)
	}
	if fi, err := os.Stat(d); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("the new TMPDIR should be private (0700): %v %v", fi.Mode(), err)
	}
}

func TestUseReachableTempDirKeepsAReachableTMPDIR(t *testing.T) {
	dir := t.TempDir()
	if oracle.UnreachableAncestor(filepath.Join(dir, "x")) != "" {
		dir = "/var/tmp"
	}
	t.Setenv("TMPDIR", dir)
	if d, err := useReachableTempDir(); err != nil || d != "" || os.TempDir() != dir {
		t.Fatalf("got %q, %v, TMPDIR=%q; want TMPDIR left at %q", d, err, os.TempDir(), dir)
	}
}
