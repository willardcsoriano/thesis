package undo

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// remade builds what `rm -r name && mkdir name` leaves: name saved in the trash, the
// folder that was there gone, and a new empty one in its place. The old folder is
// moved aside, not removed, so the new one cannot be given its inode number, which
// ext4 does and tmpfs does not (#613).
func remade(t *testing.T, files map[string]string, folders ...string) (dir string, e Entry) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir = t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range folders {
		if err := os.MkdirAll(filepath.Join(sub, f), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range files {
		put(t, sub, name, text)
	}
	id, ok := IDOf(sub)
	if !ok {
		t.Fatal("no identity for sub")
	}
	items, errs := TrashPreserve([]string{sub})
	if len(errs) != 0 || len(items) != 1 {
		t.Fatalf("TrashPreserve: %+v %v", items, errs)
	}
	if err := os.Rename(sub, filepath.Join(t.TempDir(), "old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, Entry{Command: "rm -r sub && mkdir sub", Dir: dir, Created: []string{"sub"},
		Preexisting: map[string]FileID{"sub": id}, Trashed: items}
}

var applies = map[string]func(Entry) []error{
	"Apply":       Apply,
	"ApplySafely": func(e Entry) []error { return ApplySafely(e).Errs },
}

func TestRemadeFolderIsRestoredWithoutAnError(t *testing.T) {
	for name, apply := range applies {
		t.Run(name, func(t *testing.T) {
			dir, e := remade(t, map[string]string{"f": "f\n"})
			if errs := apply(e); len(errs) != 0 {
				t.Errorf("errors: %v", errs)
			}
			if got := body(dir, "sub/f"); got != "f\n" {
				t.Errorf("sub/f = %q", got)
			}
		})
	}
}

// An empty folder that was saved is as much the person's as a full one: the step
// that removes what the line made must not remove the folder just restored.
func TestRemadeEmptyFolderStays(t *testing.T) {
	for name, apply := range applies {
		t.Run(name, func(t *testing.T) {
			dir, e := remade(t, nil)
			if errs := apply(e); len(errs) != 0 {
				t.Errorf("errors: %v", errs)
			}
			if fi, err := os.Lstat(filepath.Join(dir, "sub")); err != nil || !fi.IsDir() {
				t.Errorf("sub is gone after undo: %v", err)
			}
		})
	}
}

// The same one level down: `mkdir sub/inner` after the folder was remade.
func TestRemadeInnerFolderStays(t *testing.T) {
	for name, apply := range applies {
		t.Run(name, func(t *testing.T) {
			dir, e := remade(t, nil, "inner")
			if err := os.Mkdir(filepath.Join(dir, "sub", "inner"), 0o755); err != nil {
				t.Fatal(err)
			}
			e.Created = append(e.Created, "sub/inner")
			if errs := apply(e); len(errs) != 0 {
				t.Errorf("errors: %v", errs)
			}
			if fi, err := os.Lstat(filepath.Join(dir, "sub", "inner")); err != nil || !fi.IsDir() {
				t.Errorf("sub/inner is gone after undo: %v", err)
			}
		})
	}
}

// What the line made inside the folder and the saved copy does not hold still goes.
func TestMadeInsideARemadeFolderIsRemoved(t *testing.T) {
	for name, apply := range applies {
		t.Run(name, func(t *testing.T) {
			dir, e := remade(t, map[string]string{"f": "f\n"})
			put(t, filepath.Join(dir, "sub"), "new", "n\n")
			if err := os.Mkdir(filepath.Join(dir, "sub", "newdir"), 0o755); err != nil {
				t.Fatal(err)
			}
			e.Created = append(e.Created, "sub/new", "sub/newdir")
			if errs := apply(e); len(errs) != 0 {
				t.Errorf("errors: %v", errs)
			}
			for _, made := range []string{"sub/new", "sub/newdir"} {
				if _, err := os.Lstat(filepath.Join(dir, made)); !os.IsNotExist(err) {
					t.Errorf("%s is still there: %v", made, err)
				}
			}
			if got := body(dir, "sub/f"); got != "f\n" {
				t.Errorf("sub/f = %q", got)
			}
		})
	}
}

// Across two filesystems the trash is copied back, so what comes back has other
// numbers than what was saved. A name the line had made again is still the restored one.
func TestRemadeFolderRestoredByCopyIsKept(t *testing.T) {
	for name, apply := range applies {
		t.Run(name, func(t *testing.T) {
			dir, e := remade(t, map[string]string{"f": "f\n"}, "inner")
			put(t, filepath.Join(dir, "sub"), "f", "")
			if err := os.Mkdir(filepath.Join(dir, "sub", "inner"), 0o755); err != nil {
				t.Fatal(err)
			}
			e.Created = append(e.Created, "sub/f", "sub/inner")
			orig := renameFunc
			t.Cleanup(func() { renameFunc = orig })
			renameFunc = func(src, dst string) error {
				if src == e.Trashed[0].TrashPath {
					return syscall.EXDEV
				}
				return orig(src, dst)
			}
			if errs := apply(e); len(errs) != 0 {
				t.Errorf("errors: %v", errs)
			}
			if got := body(dir, "sub/f"); got != "f\n" {
				t.Errorf("sub/f = %q", got)
			}
			if fi, err := os.Lstat(filepath.Join(dir, "sub", "inner")); err != nil || !fi.IsDir() {
				t.Errorf("sub/inner is gone after undo: %v", err)
			}
		})
	}
}

// `rm -r d/in && mv d e && mkdir e/in`: what the line made is looked for under the
// folder's old name once the move is undone, and what is there then is the restored
// folder, not the line's.
func TestRemadeFolderInAMovedOneStays(t *testing.T) {
	for name, apply := range applies {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir := t.TempDir()
			d, moved := filepath.Join(dir, "d"), filepath.Join(dir, "e")
			in := filepath.Join(d, "in")
			if err := os.MkdirAll(in, 0o755); err != nil {
				t.Fatal(err)
			}
			id, ok := IDOf(d)
			if !ok {
				t.Fatal("no identity for d")
			}
			items, errs := TrashPreserve([]string{in})
			if len(errs) != 0 || len(items) != 1 {
				t.Fatalf("TrashPreserve: %+v %v", items, errs)
			}
			if err := os.Rename(in, filepath.Join(t.TempDir(), "old")); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(d, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(moved, "in"), 0o755); err != nil {
				t.Fatal(err)
			}
			e := Entry{Command: "rm -r d/in && mv d e && mkdir e/in", Dir: dir, Created: []string{"e/in"},
				Moves: []Move{{OldPath: "d", NewPath: "e", ID: &id}}, Trashed: items}
			if errs := apply(e); len(errs) != 0 {
				t.Errorf("errors: %v", errs)
			}
			if fi, err := os.Lstat(in); err != nil || !fi.IsDir() {
				t.Errorf("d/in is gone: %v", err)
			}
		})
	}
}

// `rm -r sub && touch sub`: what stands where the folder was is the line's own file,
// which gives way to the folder.
func TestAFileMadeWhereAFolderWasGivesWay(t *testing.T) {
	for name, apply := range applies {
		t.Run(name, func(t *testing.T) {
			dir, e := remade(t, map[string]string{"f": "f\n"})
			if err := os.Remove(filepath.Join(dir, "sub")); err != nil {
				t.Fatal(err)
			}
			put(t, dir, "sub", "")
			if errs := apply(e); len(errs) != 0 {
				t.Errorf("errors: %v", errs)
			}
			if got := body(dir, "sub/f"); got != "f\n" {
				t.Errorf("sub/f = %q", got)
			}
		})
	}
}
