package executor

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Cancelling a command stops everything it started, not only its bash (#319).
func TestCancelStopsTheWholeProcessTree(t *testing.T) {
	for name, script := range map[string]string{
		"subshell":       `(sleep 2; touch late); true`,
		"nested shell":   `bash -c 'sleep 2; touch late'; true`,
		"pipeline":       `true | { sleep 2; touch late; }`,
		"background job": `{ sleep 2; touch late; } & wait`,
		"two deep":       `bash -c 'bash -c "sleep 2; touch late"; true'; true`,
		"own group":      `set -m; { sleep 2; touch late; } & wait`,
		"own session":    `setsid --wait bash -c 'sleep 2; touch late'; true`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go func() {
				for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
					if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
						break
					}
				}
				time.Sleep(200 * time.Millisecond) // let the children start
				cancel()
			}()
			res := run(ctx, dir, "touch started; "+script, 0)
			if _, err := os.Stat(filepath.Join(dir, "started")); err != nil {
				t.Fatalf("setup: the command did not start: %+v", res)
			}
			if res.ExitCode == 0 {
				t.Errorf("a cancelled command reported success: %+v", res)
			}
			time.Sleep(2500 * time.Millisecond)
			if _, err := os.Stat(filepath.Join(dir, "late")); err == nil {
				t.Fatal("a child of the cancelled command went on running")
			}
		})
	}
}

// A process that cannot be stopped keeps forking while the tree is read, so
// each read finds a new child. killTree must still return, and kill what it
// found (#362). Not parallel: it replaces the package's process hooks.
func TestKillTreeReturnsWhileAChildKeepsForking(t *testing.T) {
	oldParents, oldSend, oldLimit := procParents, sendSignal, treeScanLimit
	defer func() { procParents, sendSignal, treeScanLimit = oldParents, oldSend, oldLimit }()

	treeScanLimit = 200 * time.Millisecond
	next := 1000
	forked := map[int]int{}
	procParents = func() map[int]int {
		next++
		forked[next] = 999 // a new child of the root on every read
		m := map[int]int{}
		for c, p := range forked {
			m[c] = p
		}
		return m
	}
	killed := map[int]bool{}
	sendSignal = func(pid int, sig syscall.Signal) error {
		if sig == syscall.SIGKILL {
			killed[pid] = true
		}
		return nil
	}

	done := make(chan error, 1)
	go func() { done <- killTree(999) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("killTree: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("killTree did not return while a child kept forking")
	}
	if !killed[999] || len(killed) < 2 {
		t.Errorf("killed %v, want the root and the children found before the limit", killed)
	}
}
