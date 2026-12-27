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

// The same pairing with birth times set directly: an inode that matches under a
// new birth time is a rename only when kind, size and mtime match too, and is
// otherwise left where it is.
func TestPairingWhenBirthTimesDiffer(t *testing.T) {
	was := Seen{ID: FileID{Dev: 1, Ino: 2}, Born: 10, Size: 3, ModTime: 100}
	for name, c := range map[string]struct {
		change         func(*Seen)
		moves, created int
		unhandled      int
	}{
		"same birth time":   {func(s *Seen) { s.Size = 9 }, 1, 0, 0},
		"only born differs": {func(s *Seen) { s.Born = 20 }, 1, 0, 0},
		"size differs":      {func(s *Seen) { s.Born, s.Size = 20, 4 }, 0, 0, 2},
		"mtime differs":     {func(s *Seen) { s.Born, s.ModTime = 20, 101 }, 0, 0, 2},
		"kind differs":      {func(s *Seen) { s.Born, s.Type = 20, os.ModeSymlink }, 0, 0, 2},
		"another inode":     {func(s *Seen) { s.ID.Ino = 3 }, 0, 1, 1},
	} {
		now := was
		c.change(&now)
		e := BuildEntryIDs("/d", "mv a b", map[string]bool{"a": true}, map[string]bool{"b": true},
			map[string]Seen{"a": was}, map[string]Seen{"b": now})
		if len(e.Moves) != c.moves || len(e.Created) != c.created || len(e.Unhandled) != c.unhandled {
			t.Errorf("%s: moves %v created %q unhandled %q", name, e.Moves, e.Created, e.Unhandled)
		}
	}
}
