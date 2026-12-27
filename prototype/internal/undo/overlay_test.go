package undo

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// #383: on overlayfs, renaming a file that is still in the lower layer keeps
// its inode and gives it a new birth time. Undo read that as a created file and
// a lost one, and removed the only copy. The test runs itself again in a user
// namespace, where it can mount an overlay.
func TestUndoOfARenameOnOverlayKeepsTheFile(t *testing.T) {
	if dir := os.Getenv("SYNAPSE_OVERLAY_DIR"); dir != "" {
		overlayRename(t, dir)
		return
	}
	dir, err := os.MkdirTemp("/var/tmp", "undo-overlay-*")
	if err != nil {
		t.Fatal(err)
	}
	// The kernel leaves a work directory of mode 0 behind.
	t.Cleanup(func() {
		_ = os.Chmod(filepath.Join(dir, "work", "work"), 0o700)
		_ = os.RemoveAll(dir)
	})
	for _, d := range []string{"lower/d", "upper", "work", "merged"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"a", "d/x", "edited"} {
		if err := os.WriteFile(filepath.Join(dir, "lower", f), []byte("content of "+f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	probe := exec.Command("unshare", "-Urm", "mount", "-t", "overlay", "overlay", "-o",
		"lowerdir="+dir+"/lower,upperdir="+dir+"/upper,workdir="+dir+"/work", dir+"/merged")
	if out, err := probe.CombinedOutput(); err != nil {
		t.Skipf("a user namespace cannot mount an overlay here: %v: %s", err, out)
	}
	_ = os.Chmod(filepath.Join(dir, "work", "work"), 0o700)
	if err := os.RemoveAll(filepath.Join(dir, "work")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("unshare", "-Urm", os.Args[0], "-test.run=^TestUndoOfARenameOnOverlayKeepsTheFile$", "-test.v")
	cmd.Env = append(os.Environ(), "SYNAPSE_OVERLAY_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("in the namespace: %v\n%s", err, out)
	}
}

func overlayRename(t *testing.T, dir string) {
	step := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	merged := filepath.Join(dir, "merged")
	step(syscall.Mount("overlay", merged, "overlay", 0, "lowerdir="+dir+"/lower,upperdir="+dir+"/upper,workdir="+dir+"/work"))
	defer func() { step(syscall.Unmount(merged, 0)) }()
	// Where each move went, and whether undo can know it was one.
	for _, c := range []struct {
		from, to string
		edit     bool
	}{{"a", "b", false}, {"d/x", "d/z", false}, {"edited", "moved", true}} {
		wd := filepath.Join(merged, filepath.Dir(c.from))
		from, to := filepath.Base(c.from), filepath.Base(c.to)
		before, err := Snapshot(wd)
		step(err)
		beforeIDs, err := SnapshotIDs(wd)
		step(err)
		step(os.Rename(filepath.Join(wd, from), filepath.Join(wd, to)))
		if c.edit {
			step(os.WriteFile(filepath.Join(wd, to), []byte("edited after the move"), 0o644))
		}
		after, err := Snapshot(wd)
		step(err)
		afterIDs, err := SnapshotIDs(wd)
		step(err)
		e := BuildEntryIDs(wd, "mv", before, after, beforeIDs, afterIDs)
		if errs := Apply(e); len(errs) != 0 {
			t.Errorf("%s: undo errors: %v", c.from, errs)
		}
		where := from
		if c.edit {
			where = to // not provably the same file, so it stays where it is
			if len(e.Unhandled) != 2 {
				t.Errorf("%s: unhandled = %q, want both names", c.from, e.Unhandled)
			}
		}
		if _, err := os.ReadFile(filepath.Join(wd, where)); err != nil {
			t.Errorf("%s: the file is gone after undo: %v", c.from, err)
		}
	}
}
