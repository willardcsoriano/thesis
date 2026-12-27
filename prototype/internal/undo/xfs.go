package undo

// The trash is under HOME and the files it holds may not be: between two
// filesystems neither a hardlink nor a rename works, so what is kept there and
// what is put back are real copies (#308).

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// renameFunc is os.Rename, indirected so tests can simulate EXDEV on restore.
var renameFunc = os.Rename

// chownFunc is os.Lchown, indirected so tests can refuse a change of owner.
var chownFunc = os.Lchown

// putBack moves src, in the trash, to dst. Across filesystems it builds a copy
// beside dst and renames that into place, so dst is replaced, or refused,
// exactly as by a rename, and never holds half a copy; src goes only after
// that. restored is told every path a copy created.
func putBack(src, dst string, restored func(string)) error {
	err := renameGranting(renameFunc, src, dst)
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	tmp := filepath.Join(filepath.Dir(dst), fmt.Sprintf(".synapse-restore-%d-%d", os.Getpid(), time.Now().UnixNano()))
	c := copier{unlock: true}
	if err := c.copy(src, tmp); err != nil {
		removeTree(tmp)
		return fmt.Errorf("copying from the trash (the copy there is kept, at %s): %w", src, err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		removeTree(tmp)
		return err
	}
	for _, p := range c.made {
		rel, err := filepath.Rel(tmp, p)
		if err == nil {
			restored(filepath.Join(dst, rel))
		}
	}
	removeTree(src) // a leftover copy in the trash loses nothing
	return nil
}

// renameGranting is rename, except that a folder without write permission is
// moved too. Moving a folder into another parent rewrites its ".." entry, which
// needs write permission on the folder itself, so a mode-555 folder (a line can
// remove one: rmdir needs write on the parent only) was refused with "permission
// denied" and could not be put back (#489). The folder is given owner write for
// the move and gets exactly the mode it had straight after, also when the move
// fails; a SIGINT or SIGTERM in between waits until it has, so an interrupted
// undo never leaves the folder wider than it was. SIGKILL or a power cut in that
// window cannot be caught and leaves it with the owner's write permission.
func renameGranting(rename func(src, dst string) error, src, dst string) error {
	err := rename(src, dst)
	if err == nil || !(errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)) {
		return err
	}
	info, lerr := os.Lstat(src)
	if lerr != nil || !info.IsDir() || info.Mode().Perm()&0o200 != 0 {
		return err
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	if cerr := os.Chmod(src, info.Mode()|0o200); cerr != nil {
		return err
	}
	if rerr := rename(src, dst); rerr != nil {
		os.Chmod(src, info.Mode())
		return rerr
	}
	if cerr := os.Chmod(dst, info.Mode()); cerr != nil {
		return fmt.Errorf("restoring the mode of %s after moving it: %w", dst, cerr)
	}
	return nil
}

// copier copies a file, symlink, FIFO or tree to a path that does not exist,
// with its mode, times, hardlinks within the tree and, where permitted, owner.
type copier struct {
	// unlock lets the source be made readable while it is read. Only for
	// sources in the trash: a person's own files are never changed to be saved.
	unlock bool
	links  map[FileID]string
	made   []string
}

func (c *copier) copy(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch mode := info.Mode(); {
	case mode&os.ModeSymlink != 0:
		text, err := os.Readlink(src)
		if err != nil {
			return err
		}
		if err := os.Symlink(text, dst); err != nil {
			return err
		}
	case mode.IsDir():
		if c.unlock && mode.Perm()&0o700 != 0o700 {
			if err := os.Chmod(src, mode|0o700); err != nil {
				return err
			}
			defer os.Chmod(src, mode)
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		if err := os.Mkdir(dst, 0o700); err != nil {
			return err
		}
		for _, en := range entries {
			if err := c.copy(filepath.Join(src, en.Name()), filepath.Join(dst, en.Name())); err != nil {
				return err
			}
		}
	case mode.IsRegular():
		id, ok := IDOf(src)
		if first, seen := c.links[id]; ok && seen {
			if err := os.Link(first, dst); err != nil {
				return err
			}
			c.made = append(c.made, dst)
			return nil
		}
		if c.unlock && mode.Perm()&0o400 == 0 {
			if err := os.Chmod(src, mode|0o400); err != nil {
				return err
			}
			defer os.Chmod(src, mode)
		}
		if err := copyNew(src, dst); err != nil {
			return err
		}
		if c.links == nil {
			c.links = map[FileID]string{}
		}
		c.links[id] = dst
	case mode&os.ModeNamedPipe != 0:
		if err := syscall.Mkfifo(dst, uint32(mode.Perm())); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%s: cannot copy a %v to another filesystem", src, mode.Type())
	}
	c.made = append(c.made, dst)
	return copyMeta(dst, info)
}

func copyNew(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("copy %s to %s: %w", src, dst, err)
	}
	return nil
}

// copyMeta gives dst the owner, mode and times info records.
func copyMeta(dst string, info os.FileInfo) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("could not read the metadata for %s", dst)
	}
	mode := info.Mode() & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
	if err := chownFunc(dst, int(st.Uid), int(st.Gid)); err != nil {
		// Only root can give a file away. A copy that stays ours must not keep
		// the bits that would run it as us.
		if gerr := chownFunc(dst, -1, int(st.Gid)); gerr != nil {
			mode &^= os.ModeSetgid // the group is ours, not the source's
		}
		if int(st.Uid) != os.Geteuid() {
			mode &^= os.ModeSetuid | os.ModeSetgid
		}
	}
	if info.Mode()&os.ModeSymlink == 0 {
		if err := os.Chmod(dst, mode); err != nil {
			return err
		}
	}
	times := []unix.Timespec{unix.NsecToTimespec(st.Atim.Nano()), unix.NsecToTimespec(info.ModTime().UnixNano())}
	return unix.UtimesNanoAt(unix.AT_FDCWD, dst, times, unix.AT_SYMLINK_NOFOLLOW)
}

// removeTree removes a tree of ours, read-only directories included.
func removeTree(path string) {
	_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			if info, ierr := d.Info(); ierr == nil && info.Mode().Perm()&0o700 != 0o700 {
				_ = os.Chmod(p, info.Mode()|0o700)
			}
		}
		return nil
	})
	_ = os.RemoveAll(path)
}
