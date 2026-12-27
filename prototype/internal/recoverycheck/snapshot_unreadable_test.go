package recoverycheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A folder the process may not read (mode 000) used to abort the whole
// snapshot, so the harness could not even set such a case up. It is now
// recorded, marked unreadable, and its mode still takes part in the diff.
func TestSnapshotOfAnUnreadableFolderRecordsItAndItsMode(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	d := t.TempDir()
	dir := filepath.Join(d, "locked")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })

	tr, err := Snapshot(d)
	if err != nil {
		t.Fatalf("snapshot of an unreadable folder failed: %v", err)
	}
	n, ok := tr["locked"]
	if !ok {
		t.Fatalf("the unreadable folder is missing from the snapshot: %v", tr)
	}
	if !strings.HasPrefix(n.Sum, "unreadable") {
		t.Errorf("Sum = %q, want it marked unreadable", n.Sum)
	}

	// Its mode is compared: a restore that left it wider shows up.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	after, err := Snapshot(d)
	if err != nil {
		t.Fatal(err)
	}
	if diff := Diff(tr, after); len(diff) == 0 {
		t.Error("a folder whose mode changed from 000 to 755 showed no difference")
	}
}
