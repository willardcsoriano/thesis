package executor

import (
	"context"
	"os"
	"path/filepath"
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
