package undo

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// #383: a file created after a deletion may be given its inode. Reading that as
// a rename made undo move the new file over the old name. /var/tmp is a disk
// filesystem, where the number is reused.
func TestAReusedInodeIsNotARename(t *testing.T) {
	dir, err := os.MkdirTemp("/var/tmp", "undo-inode-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	step := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() (map[string]bool, map[string]Seen) {
		t.Helper()
		names, err := Snapshot(dir)
		step(err)
		ids, err := SnapshotIDs(dir)
		step(err)
		return names, ids
	}
	step(os.WriteFile(filepath.Join(dir, "a"), []byte("a"), 0o644))
	before, beforeIDs := snapshot()
	time.Sleep(50 * time.Millisecond) // birth times move in kernel ticks
	step(os.Remove(filepath.Join(dir, "a")))
	step(os.WriteFile(filepath.Join(dir, "b"), []byte("b"), 0o644))
	after, afterIDs := snapshot()

	e := BuildEntryIDs(dir, "rm a; echo b > b", before, after, beforeIDs, afterIDs)
	if len(e.Moves) != 0 {
		t.Errorf("moves = %v, want none", e.Moves)
	}

	before, beforeIDs = after, afterIDs
	step(os.Rename(filepath.Join(dir, "b"), filepath.Join(dir, "c")))
	after, afterIDs = snapshot()
	if e := BuildEntryIDs(dir, "mv b c", before, after, beforeIDs, afterIDs); len(e.Moves) != 1 {
		t.Errorf("a real rename gave moves %v, want one", e.Moves)
	}
}
