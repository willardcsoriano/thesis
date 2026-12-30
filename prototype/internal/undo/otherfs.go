package undo

// Across filesystems rename(2) fails and mv copies the source, then removes it.
// The file at the destination is then a new one that cannot be moved back, so
// what was copied is saved before the line runs and restored from there (#632).

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// MayCopy reports that mv from src to dst may copy instead of renaming: they are
// on different mounts or devices, or on a filesystem where a rename within one
// mount can fail that way (FUSE unions; a directory on overlayfs). Where it
// cannot be told, it may. A folder not there yet counts as the nearest folder
// above it that is.
func MayCopy(src, dst string) bool {
	from, to := nearestFolder(filepath.Dir(src)), nearestFolder(filepath.Dir(dst))
	a, aok := mountOf(from)
	b, bok := mountOf(to)
	if !aok || !bok || a != b {
		return true
	}
	var fs unix.Statfs_t
	if unix.Statfs(from, &fs) != nil {
		return true
	}
	switch int64(fs.Type) {
	case unix.FUSE_SUPER_MAGIC:
		return true
	case unix.OVERLAYFS_SUPER_MAGIC:
		fi, err := os.Lstat(src)
		return err != nil || fi.IsDir()
	}
	return false
}

type mount struct {
	major, minor uint32
	id           uint64
}

func mountOf(dir string) (mount, bool) {
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, dir, 0, unix.STATX_MNT_ID, &st); err != nil || st.Mask&unix.STATX_MNT_ID == 0 {
		return mount{}, false
	}
	return mount{st.Dev_major, st.Dev_minor, st.Mnt_id}, true
}

func nearestFolder(dir string) string {
	for {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return dir
		}
		dir = up
	}
}

// removeCopy undoes a move that copied: what is at the destination goes, and
// what it was copied from comes back from the trash. Nothing is removed unless
// every saved copy it depends on is there.
func (e Entry) removeCopy(m Move) error {
	abs := filepath.Join(e.Dir, m.NewPath)
	if _, err := os.Lstat(abs); err != nil {
		return nil
	}
	// What was at the destination before comes back from its own capture,
	// except an empty folder, which has none.
	if m.NewExisted && m.Copy.EmptyDir == nil {
		return nil
	}
	for _, p := range m.Copy.Saved {
		if !e.holdsSaved(p) {
			return fmt.Errorf("%s was left as it is, since the saved copy of %s it was made from is missing", m.NewPath, p)
		}
	}
	removeTree(abs)
	if _, err := os.Lstat(abs); err == nil {
		return fmt.Errorf("removing %s: not all of it could be removed", m.NewPath)
	}
	mode := m.Copy.EmptyDir
	if mode == nil {
		return nil
	}
	if err := os.Mkdir(abs, mode.Perm()); err != nil {
		return err
	}
	return os.Chmod(abs, *mode)
}

// holdsSaved reports that the trash holds the whole of what was at p.
func (e Entry) holdsSaved(p string) bool {
	for _, item := range e.Trashed {
		if item.TrashPath == "" || item.Partial {
			continue
		}
		rel, err := filepath.Rel(item.OriginalPath, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			continue
		}
		if _, err := os.Lstat(filepath.Join(item.TrashPath, rel)); err == nil {
			return true
		}
	}
	return false
}

// accountedFor reports that the file e.Moves[i] carried can be had again without
// what stands at the move's destination: where it started is a path the line
// made, or one a capture restores. Without that, the destination may hold the
// only copy, as after a move onto another filesystem that was not foreseen.
func (e Entry) accountedFor(i int) bool {
	p := e.Moves[i].OldPath
	for j := i - 1; j >= 0; j-- {
		if m := e.Moves[j]; p == m.NewPath || strings.HasPrefix(p, m.NewPath+"/") {
			p = m.OldPath + strings.TrimPrefix(p, m.NewPath)
		}
	}
	for _, c := range e.Created {
		if p == c {
			return true
		}
		// Below a folder the line made, but not below a link it made: what is
		// reached through one was there before.
		if strings.HasPrefix(p, c+"/") {
			if fi, err := os.Lstat(filepath.Join(e.Dir, c)); err == nil && fi.IsDir() {
				return true
			}
		}
	}
	abs := filepath.Join(e.Dir, p)
	for _, cb := range e.ContentBackups {
		if cb.Path == abs || cb.LinkTarget == abs {
			return true
		}
	}
	return e.holdsSaved(abs)
}
