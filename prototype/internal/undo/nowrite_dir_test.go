package undo

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A folder without write permission cannot be renamed into another parent (the
// kernel rewrites its ".." entry), so moving it back out of the trash failed
// with "permission denied" (#489). The undo grants itself write for the move
// and puts the mode back, so the folder ends exactly as it was.
func TestRemovedFolderWithoutWriteComesBackWithItsMode(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root renames a folder of any mode")
	}
	for _, mode := range []os.FileMode{0o555, 0o500, 0o550} {
		for _, withFile := range []bool{false, true} {
			name := mode.String()
			if withFile {
				name += "/with a file"
			}
			t.Run(name, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				root := t.TempDir()
				dir := filepath.Join(root, "dir_w")
				if err := os.Mkdir(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if withFile {
					if err := os.WriteFile(filepath.Join(dir, "f"), []byte("kept"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Chmod(dir, mode); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(dir, 0o755) })
				items, errs := TrashPreserve([]string{dir})
				if len(errs) != 0 {
					t.Fatalf("saving: %v", errs)
				}
				// The line removes it. A folder with no write permission cannot have
				// its files removed, so a full folder is removed after being opened up.
				os.Chmod(dir, 0o755)
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
				e := Entry{Dir: root, Trashed: items}
				if errs := Apply(e); len(errs) != 0 {
					t.Fatalf("undo: %v", errs)
				}
				fi, err := os.Lstat(dir)
				if err != nil {
					t.Fatalf("the folder did not come back: %v", err)
				}
				if got := fi.Mode().Perm(); got != mode {
					t.Errorf("mode after undo = %v, want %v", got, mode)
				}
				if withFile {
					os.Chmod(dir, 0o755)
					if b, err := os.ReadFile(filepath.Join(dir, "f")); err != nil || string(b) != "kept" {
						t.Errorf("file inside = %q, %v", b, err)
					}
				}
			})
		}
	}
}

// The grant is temporary: when the move fails for another reason, the folder in
// the trash is left with the mode it had.
func TestGrantedWriteIsTakenBackWhenTheMoveFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root renames a folder of any mode")
	}
	root := t.TempDir()
	src := filepath.Join(root, "src")
	dst := filepath.Join(root, "dst")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(src, 0o555); err != nil { // the umask does not apply to a chmod
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(src, 0o755) })
	old := renameFunc
	t.Cleanup(func() { renameFunc = old })
	calls := 0
	renameFunc = func(a, b string) error {
		calls++
		if calls == 1 {
			return &os.LinkError{Op: "rename", Old: a, New: b, Err: syscall.EACCES}
		}
		return errors.New("disk on fire")
	}
	if err := putBack(src, dst, func(string) {}); err == nil {
		t.Fatal("want the second failure reported")
	}
	if fi, err := os.Lstat(src); err != nil || fi.Mode().Perm() != 0o555 {
		t.Errorf("source mode = %v (%v), want 0555 as it was", fi.Mode().Perm(), err)
	}
}
