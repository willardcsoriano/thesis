package undo

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A save that lacks something must never undo as a success (#308).
func TestUndoOfAPartialSaveReportsIt(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of any mode")
	}
	for name, paths := range map[string][]string{
		"one file of a tree": {"dir"},
		"one path of two":    {"dir/locked", "other"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			// The trash on another filesystem: every file has to be copied.
			old := linkFunc
			t.Cleanup(func() { linkFunc = old })
			linkFunc = func(string, string) error { return syscall.EXDEV }
			root := t.TempDir()
			for _, f := range []string{"dir/a", "dir/locked", "other"} {
				p := filepath.Join(root, f)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(f), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Chmod(filepath.Join(root, "dir/locked"), 0); err != nil {
				t.Fatal(err)
			}
			var targets []string
			for _, p := range paths {
				targets = append(targets, filepath.Join(root, p))
			}
			items, errs := TrashPreserve(targets)
			if len(errs) == 0 {
				t.Fatal("the unreadable file was not reported")
			}
			for _, p := range targets {
				if err := os.RemoveAll(p); err != nil {
					t.Fatal(err)
				}
			}
			res := ApplySafely(Entry{Dir: root, Trashed: items})
			if res.Aborted || len(res.Errs) == 0 {
				t.Errorf("aborted=%v errs=%v, want what was saved restored and the rest reported", res.Aborted, res.Errs)
			}
			saved := "dir/a"
			if len(paths) == 2 {
				saved = "other"
			}
			if got, err := os.ReadFile(filepath.Join(root, saved)); err != nil || string(got) != saved {
				t.Errorf("%s after undo = %q (%v)", saved, got, err)
			}
			if _, err := os.Lstat(filepath.Join(root, "dir/locked")); err == nil {
				t.Error("an unsaved file came back")
			}
		})
	}
}
