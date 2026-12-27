package undo

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// picture is everything under root a restore has to bring back: type, mode,
// time and content of each entry. It reads mode 000 files by opening them up
// for the read, and leaves them as they were.
func picture(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		content := ""
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			content, err = os.Readlink(p)
		case info.Mode().IsRegular():
			if info.Mode().Perm()&0o400 == 0 {
				if err := os.Chmod(p, info.Mode()|0o400); err != nil {
					return err
				}
				defer os.Chmod(p, info.Mode())
			}
			var data []byte
			data, err = os.ReadFile(p)
			content = string(data)
		}
		fmt.Fprintf(&b, "%s %v %d %q\n", rel, info.Mode(), info.ModTime().UnixNano(), content)
		return err
	})
	if err != nil {
		t.Fatalf("reading %s: %v", root, err)
	}
	return b.String()
}

// sample fills dir with the shapes a restore must carry.
func sample(t *testing.T, dir string) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	old := time.Date(2020, 3, 4, 5, 6, 7, 8, time.UTC)
	write := func(name, content string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(dir, name)
		must(os.MkdirAll(filepath.Dir(p), 0o755))
		must(os.WriteFile(p, []byte(content), 0o600))
		must(os.Chmod(p, mode))
		must(os.Chtimes(p, old, old))
	}
	write("top.txt", "top\x00bytes", 0o664)
	write("tree/run.sh", "#!/bin/sh\n", 0o775)
	write("tree/deep/er/notes", "nested", 0o600)
	write("tree/ro/kept", "read-only folder", 0o444)
	must(os.MkdirAll(filepath.Join(dir, "tree/empty"), 0o755))
	must(os.Mkdir(filepath.Join(dir, "lonely"), 0o700))
	must(os.Symlink("../top.txt", filepath.Join(dir, "tree/link")))
	must(os.Symlink("/nowhere/at/all", filepath.Join(dir, "dangling")))
	must(os.Chmod(filepath.Join(dir, "tree/ro"), 0o555))
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "tree/ro"), 0o755) })
	for _, d := range []string{"tree/deep/er", "tree/deep", "tree/empty", "tree/ro", "tree", "lonely"} {
		must(os.Chtimes(filepath.Join(dir, d), old, old))
	}
}

var sampleTop = []string{"top.txt", "tree", "lonely", "dangling"}

// captureAndRemove trashes each named entry of dir, then removes it.
func captureAndRemove(t *testing.T, dir string, names ...string) Entry {
	t.Helper()
	paths := make([]string, len(names))
	for i, n := range names {
		paths[i] = filepath.Join(dir, n)
	}
	items, errs := TrashPreserve(paths)
	if len(errs) > 0 {
		t.Fatalf("TrashPreserve: %v", errs)
	}
	for _, p := range paths {
		removeTree(p)
	}
	return Entry{Dir: dir, Command: "rm -rf " + strings.Join(names, " "), Trashed: items}
}

// otherFilesystem makes restore see dir and the trash as two filesystems, as
// the kernel reports it: an existing folder is still EEXIST first.
func otherFilesystem(t *testing.T) {
	t.Helper()
	trash, err := DefaultTrashDir()
	if err != nil {
		t.Fatal(err)
	}
	orig := renameFunc
	t.Cleanup(func() { renameFunc = orig })
	renameFunc = func(src, dst string) error {
		if !strings.HasPrefix(src, trash) {
			return orig(src, dst)
		}
		if fi, err := os.Lstat(dst); err == nil && fi.IsDir() {
			return &os.LinkError{Op: "rename", Old: src, New: dst, Err: syscall.EEXIST}
		}
		return &os.LinkError{Op: "rename", Old: src, New: dst, Err: syscall.EXDEV}
	}
}

func noCopyAcross(t *testing.T) {
	t.Helper()
	orig := linkFunc
	t.Cleanup(func() { linkFunc = orig })
	linkFunc = func(string, string) error { return &os.LinkError{Op: "link", Err: syscall.EXDEV} }
}

func assertNoLeftovers(t *testing.T, dir string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(p string, _ fs.DirEntry, _ error) error {
		if strings.Contains(p, ".synapse-restore-") {
			t.Errorf("temporary copy left behind: %s", p)
		}
		return nil
	})
}

func TestRestoreAcrossFilesystemsBringsEverythingBack(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	sample(t, dir)
	// A mode 000 file, which the copy has to open up to read.
	secret := filepath.Join(dir, "tree/secret")
	if err := os.WriteFile(secret, []byte("closed"), 0o000); err != nil {
		t.Fatal(err)
	}
	want := picture(t, dir)
	e := captureAndRemove(t, dir, sampleTop...)
	otherFilesystem(t)

	if errs := Apply(e); len(errs) > 0 {
		t.Fatalf("Apply: %v", errs)
	}
	// The folder itself changed when entries went and came back.
	if got := picture(t, dir); afterRoot(got) != afterRoot(want) {
		t.Errorf("restored:\n%s\nwant:\n%s", got, want)
	}
	for _, item := range e.Trashed {
		if _, err := os.Lstat(item.TrashPath); !os.IsNotExist(err) {
			t.Errorf("%s still in the trash after it was restored (%v)", item.TrashPath, err)
		}
	}
	assertNoLeftovers(t, dir)
}

// afterRoot drops the line for the root itself.
func afterRoot(p string) string { return p[strings.Index(p, "\n")+1:] }

// The real thing: HOME on one filesystem, the folder on another.
func TestRestoreOnARealSecondFilesystem(t *testing.T) {
	home := t.TempDir()
	dir, err := os.MkdirTemp("/dev/shm", "synapse-undo-")
	if err != nil {
		t.Skipf("no second filesystem: %v", err)
	}
	t.Cleanup(func() { removeTree(dir) })
	a, _ := IDOf(home)
	b, _ := IDOf(dir)
	if a.Dev == b.Dev {
		t.Skip("no second filesystem: /dev/shm and the temp folder share one")
	}
	t.Setenv("HOME", home)
	sample(t, dir)
	want := picture(t, dir)
	e := captureAndRemove(t, dir, sampleTop...)

	if errs := Apply(e); len(errs) > 0 {
		t.Fatalf("Apply: %v", errs)
	}
	if got := picture(t, dir); afterRoot(got) != afterRoot(want) {
		t.Errorf("restored:\n%s\nwant:\n%s", got, want)
	}
	assertNoLeftovers(t, dir)
}

func TestRestoreAcrossFilesystemsThatFailsHalfWayKeepsTheTrashCopy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	sample(t, dir)
	want := picture(t, dir)
	e := captureAndRemove(t, dir, "tree")
	// Something that cannot be copied, met after other entries have been.
	blocker := filepath.Join(e.Trashed[0].TrashPath, "zz-socket")
	if err := syscall.Mknod(blocker, syscall.S_IFSOCK|0o600, 0); err != nil {
		t.Fatal(err)
	}
	kept := picture(t, e.Trashed[0].TrashPath)
	otherFilesystem(t)

	errs := Apply(e)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), e.Trashed[0].TrashPath) {
		t.Fatalf("Apply = %v, want one error naming the trash copy", errs)
	}
	if _, err := os.Lstat(filepath.Join(dir, "tree")); !os.IsNotExist(err) {
		t.Errorf("half a folder was put in place (%v)", err)
	}
	if got := picture(t, e.Trashed[0].TrashPath); got != kept {
		t.Errorf("trash copy changed:\n%s\nwant:\n%s", got, kept)
	}
	assertNoLeftovers(t, dir)

	// With the cause gone, the same entry restores.
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if errs := Apply(e); len(errs) > 0 {
		t.Fatalf("second Apply: %v", errs)
	}
	got := picture(t, dir)
	for _, line := range strings.Split(want, "\n") {
		// Removing the socket touched the folder that held it.
		if strings.HasPrefix(line, "tree/") && !strings.Contains(got, line) {
			t.Errorf("missing after retry: %s", line)
		}
	}
}

func TestRestoreAcrossFilesystemsAddsOnlyWhatIsMissingFromAFolder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	for name, content := range map[string]string{"d/gone": "was here", "d/stays": "old", "d/sub/gone": "too"} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	items, errs := TrashCopy([]string{filepath.Join(dir, "d")})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	_ = os.Remove(filepath.Join(dir, "d/gone"))
	_ = os.RemoveAll(filepath.Join(dir, "d/sub"))
	if err := os.WriteFile(filepath.Join(dir, "d/stays"), []byte("edited since"), 0o644); err != nil {
		t.Fatal(err)
	}
	otherFilesystem(t)

	if errs := Apply(Entry{Dir: dir, Trashed: items}); len(errs) > 0 {
		t.Fatalf("Apply: %v", errs)
	}
	for name, want := range map[string]string{"d/gone": "was here", "d/stays": "edited since", "d/sub/gone": "too"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); string(got) != want {
			t.Errorf("%s = %q (%v), want %q", name, got, err, want)
		}
	}
}

// A file restored by copy is a new inode. The step that removes what the line
// created must not take it for something new, whether or not the line's own
// file of that name is still there.
func TestRestoreAcrossFilesystemsIsNotRemovedAsCreated(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		t.Run(fmt.Sprintf("replaced=%v", replaced), func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir := t.TempDir()
			p := filepath.Join(dir, "a.txt")
			if err := os.WriteFile(p, []byte("original"), 0o644); err != nil {
				t.Fatal(err)
			}
			e := captureAndRemove(t, dir, "a.txt")
			if replaced {
				if err := os.WriteFile(p, []byte("what the line wrote"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			e.Created = []string{"a.txt"}
			otherFilesystem(t)

			if errs := Apply(e); len(errs) > 0 {
				t.Fatalf("Apply: %v", errs)
			}
			if got, err := os.ReadFile(p); string(got) != "original" {
				t.Errorf("a.txt = %q (%v), want the original", got, err)
			}
		})
	}
}

// Saved across filesystems but never removed: the saved copy must not be put
// over the file, which may have been written to since.
func TestRestoreLeavesAFileThatWasCopiedButNeverRemoved(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprintf("changed=%v", changed), func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir := t.TempDir()
			p := filepath.Join(dir, "a.txt")
			if err := os.WriteFile(p, []byte("saved"), 0o644); err != nil {
				t.Fatal(err)
			}
			noCopyAcross(t)
			items, errs := TrashPreserve([]string{p})
			if len(errs) > 0 {
				t.Fatal(errs)
			}
			want := "saved"
			if changed {
				want = "saved, then appended to"
				if err := os.WriteFile(p, []byte(want), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := IDOf(p)
			otherFilesystem(t)

			errs = Apply(Entry{Dir: dir, Trashed: items})
			if changed != (len(errs) == 1) {
				t.Errorf("Apply = %v", errs)
			}
			after, _ := IDOf(p)
			if got, _ := os.ReadFile(p); string(got) != want || after != before {
				t.Errorf("a.txt = %q, inode %v then %v; want it untouched", got, before, after)
			}
			if _, err := os.Lstat(items[0].TrashPath); changed && err != nil {
				t.Errorf("the saved copy is gone: %v", err)
			}
		})
	}
}

// Saving to another filesystem must keep a symlink a symlink, and the modes
// and times restore is to give back.
func TestCaptureAcrossFilesystemsKeepsModesTimesAndSymlinks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	sample(t, dir)
	noCopyAcross(t)
	paths := []string{filepath.Join(dir, "tree"), filepath.Join(dir, "dangling"), filepath.Join(dir, "top.txt")}
	items, errs := TrashPreserve(paths)
	if len(errs) > 0 {
		t.Fatalf("TrashPreserve: %v", errs)
	}
	for _, item := range items {
		if got, want := picture(t, item.TrashPath), picture(t, item.OriginalPath); got != want {
			t.Errorf("saved:\n%s\nwant:\n%s", got, want)
		}
		if ro := filepath.Join(item.TrashPath, "ro"); item.OriginalPath == paths[0] {
			t.Cleanup(func() { _ = os.Chmod(ro, 0o755) })
		}
	}
}

// A line that removes a saved file and makes another at its path, which ext4
// often gives the old inode number, must get the original back.
func TestRestoreReplacesAFileMadeWhereACopiedOneWas(t *testing.T) {
	for name, content := range map[string]string{"different": "new", "same size": "othr1"} {
		for _, reused := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s reused=%v", name, reused), func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				dir := t.TempDir()
				p := filepath.Join(dir, "a.txt")
				if err := os.WriteFile(p, []byte("saved"), 0o644); err != nil {
					t.Fatal(err)
				}
				noCopyAcross(t)
				items, errs := TrashPreserve([]string{p})
				if len(errs) > 0 {
					t.Fatal(errs)
				}
				when, err := os.Lstat(p)
				if err != nil {
					t.Fatal(err)
				}
				// Birth times are no finer than the kernel's clock tick.
				time.Sleep(20 * time.Millisecond)
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(p, when.ModTime(), when.ModTime()); err != nil {
					t.Fatal(err)
				}
				if reused {
					// Whether the number is reused is the filesystem's choice, so
					// the record is made to say it was.
					if items[0].CopiedFrom.Born == 0 {
						t.Skip("this filesystem records no birth time")
					}
					id, _ := IDOf(p)
					items[0].CopiedFrom.ID = id
				}
				otherFilesystem(t)

				if errs := Apply(Entry{Dir: dir, Trashed: items}); len(errs) > 0 {
					t.Errorf("Apply = %v", errs)
				}
				if got, err := os.ReadFile(p); string(got) != "saved" {
					t.Errorf("a.txt = %q (%v), want the original", got, err)
				}
			})
		}
	}
}

// A copy whose group cannot be set must not be setgid to the group it got.
func TestCopyDropsSetgidWhenTheGroupCannotBeSet(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	if err := os.WriteFile(src, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(src, 0o755|os.ModeSetgid|os.ModeSetuid); err != nil {
		t.Fatal(err)
	}
	prev := chownFunc
	chownFunc = func(string, int, int) error { return syscall.EPERM }
	t.Cleanup(func() { chownFunc = prev })

	if err := (&copier{}).copy(src, dst); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSetgid != 0 {
		t.Errorf("mode %v keeps setgid", info.Mode())
	}
}
