//go:build race

// Package racetest reruns a test without the race detector, for the tests whose
// own limit the detector would otherwise be measured against.
package racetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Reran runs the calling test in a build of its package without the race
// detector, and reports true so the caller returns. The memory tests need it,
// because shadow memory is counted in a process's peak and Linux carries the
// parent's peak into a child's ru_maxrss, and so does a hang deadline on work
// the detector makes many times slower. env is added to the build's.
func Reran(t *testing.T, env ...string) bool {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "norace.test")
	build := exec.Command("go", "test", "-c", "-race=false", "-o", exe, ".") // false: GOFLAGS may hold -race
	build.Env = append(os.Environ(), env...)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the tests without -race: %v\n%s", err, out)
	}
	out, err := exec.Command(exe, "-test.run=^"+t.Name()+"$", "-test.v").CombinedOutput()
	// The PASS line, not the exit code alone: a skip or no match also exits 0.
	if err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()) {
		t.Fatalf("without -race: %v\n%s", err, out)
	}
	return true
}
