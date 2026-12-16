//go:build race

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ranWithoutRace runs the calling test in a build of this package without the
// race detector, and reports true so the caller returns. The memory tests need
// it: shadow memory is counted in a process's peak, and Linux carries the
// parent's peak into a child's ru_maxrss, so both must be uninstrumented.
func ranWithoutRace(t *testing.T) bool {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "synapse.test")
	build := exec.Command("go", "test", "-c", "-o", exe, ".")
	build.Env = append(os.Environ(), "HOME="+realHome) // for the build cache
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
