package undo

import (
	"os"
	"path/filepath"
	"testing"
)

// These are the undo-side regressions of #416: a directory a line removed and
// made again. The effects analysis can record a creation for a path that the same
// line also removed, and undo must neither delete the restored original nor leave
// behind what the line made inside a directory it moved.

func TestRestoredDirectoryIsNotRemovedAsStaleCreation(t *testing.T) {
	// `rmdir emptyd && mkdir emptyd && rmdir emptyd`: the plan keeps the creation
	// of ./emptyd after its last removal. The directory is trashed, the creation
	// is covered by that restore, and the path is absent when step 0 reaches it.
	// A directory is not an original by identity, so the late removal used to
	// delete what the restore had just put back.
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	emptyd := filepath.Join(dir, "emptyd")
	if err := os.Mkdir(emptyd, 0o750); err != nil {
		t.Fatal(err)
	}
	trashed, errs := TrashPreserve([]string{emptyd})
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if err := os.Remove(emptyd); err != nil { // the command's removal; trashing only copies
		t.Fatal(err)
	}
	e := Entry{Dir: dir, Command: "rmdir emptyd && mkdir emptyd && rmdir emptyd", Trashed: trashed, Created: []string{"emptyd"}}
	if errs := Apply(e); len(errs) != 0 {
		t.Fatalf("Apply: %v", errs)
	}
	fi, err := os.Lstat(emptyd)
	if err != nil || !fi.IsDir() {
		t.Fatalf("emptyd = %v, %v; want the directory restored", fi, err)
	}
	if fi.Mode().Perm() != 0o750 {
		t.Fatalf("emptyd mode = %v, want 0750", fi.Mode().Perm())
	}
}

func TestCreatedPathStillThereIsRemovedBeforeTheRestore(t *testing.T) {
	// `rmdir emptyd; touch emptyd`: a file stands where the directory was. The
	// creation is removed first, then the directory comes back from the trash.
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	emptyd := filepath.Join(dir, "emptyd")
	if err := os.Mkdir(emptyd, 0o755); err != nil {
		t.Fatal(err)
	}
	trashed, errs := TrashPreserve([]string{emptyd})
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if err := os.Remove(emptyd); err != nil { // the command's removal
		t.Fatal(err)
	}
	write(t, emptyd, "", 0o644)
	e := Entry{Dir: dir, Trashed: trashed, Created: []string{"emptyd"}}
	if errs := Apply(e); len(errs) != 0 {
		t.Fatalf("Apply: %v", errs)
	}
	fi, err := os.Lstat(emptyd)
	if err != nil || !fi.IsDir() {
		t.Fatalf("emptyd = %v, %v; want the directory back", fi, err)
	}
}

func TestPathMadeInsideAMovedDirectoryIsRemovedFromWhereItWas(t *testing.T) {
	// `mv emptyd emptyd2 && mkdir emptyd2/x`: the creation is recorded under the
	// new name. Undo moves the directory back first, so emptyd2/x is gone and the
	// directory made inside it is now at emptyd/x.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "emptyd"), 0o755); err != nil {
		t.Fatal(err)
	}
	mv := moveOf(t, dir, "emptyd", "emptyd2")
	if err := os.Rename(filepath.Join(dir, "emptyd"), filepath.Join(dir, "emptyd2")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "emptyd2", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	e := Entry{Dir: dir, Moves: []Move{mv}, Created: []string{"emptyd2/x"}}
	if errs := Apply(e); len(errs) != 0 {
		t.Fatalf("Apply: %v", errs)
	}
	if _, err := os.Lstat(filepath.Join(dir, "emptyd", "x")); !os.IsNotExist(err) {
		t.Fatalf("emptyd/x left behind: %v", err)
	}
	if fi, err := os.Lstat(filepath.Join(dir, "emptyd")); err != nil || !fi.IsDir() {
		t.Fatalf("emptyd = %v, %v; want the directory back", fi, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "emptyd2")); !os.IsNotExist(err) {
		t.Fatalf("emptyd2 left behind: %v", err)
	}
}

func TestMovedBackTranslatesOnlyPathsUnderAMove(t *testing.T) {
	e := Entry{Dir: "/w", Moves: []Move{{OldPath: "a", NewPath: "b"}, {OldPath: "b", NewPath: "c"}}}
	cases := []struct{ in, want string }{
		{"/w/c/x", "/w/a/x"},   // through the chain, newest move first
		{"/w/b/x", "/w/a/x"},   // under the first move's destination
		{"/w/c", "/w/c"},       // the moved directory itself is the move's business
		{"/w/cc/x", "/w/cc/x"}, // a sibling sharing a prefix is not under it
		{"/w/other", "/w/other"},
	}
	for _, c := range cases {
		if got := movedBack(e, c.in); got != c.want {
			t.Errorf("movedBack(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFileInTheInodeOfARemovedDirectoryIsNotItsOriginal(t *testing.T) {
	// `rmdir emptyd; touch emptyd` on ext4: the filesystem gives the file the
	// number of the directory just freed, and the recorded identity of the path
	// matches it. The tmpfs a test usually runs on never reuses a number so soon,
	// so the identity is set by hand. A file is never the directory the capture
	// holds, so it is removed and the directory comes back.
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	emptyd := filepath.Join(dir, "emptyd")
	if err := os.Mkdir(emptyd, 0o755); err != nil {
		t.Fatal(err)
	}
	trashed, errs := TrashPreserve([]string{emptyd})
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if err := os.Remove(emptyd); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(emptyd, nil, 0o644); err != nil { // touch emptyd
		t.Fatal(err)
	}
	id, ok := IDOf(emptyd)
	if !ok {
		t.Skip("no file identity on this platform")
	}
	e := Entry{Dir: dir, Command: "rmdir emptyd; touch emptyd", Trashed: trashed, Created: []string{"emptyd"}, Preexisting: map[string]FileID{"emptyd": id}}
	if errs := Apply(e); len(errs) != 0 {
		t.Fatalf("Apply: %v", errs)
	}
	if fi, err := os.Lstat(emptyd); err != nil || !fi.IsDir() {
		t.Fatalf("emptyd = %v, %v; want the directory restored", fi, err)
	}
}
