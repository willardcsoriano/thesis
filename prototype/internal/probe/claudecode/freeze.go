package claudecode

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// The frozen copies live in one folder under the operator's cache, each in a
// directory of its own whose name starts with frozenPrefix. ownerLock, inside
// a copy, is locked by the process that made it for as long as it runs;
// makeLock, beside the copies, is held while a copy is created or the
// leftovers are removed, so the two never see each other half done.
const (
	frozenPrefix = "cli-"
	ownerLock    = "owner.lock"
	makeLock     = ".lock"
)

// Freeze copies a CLI to a private folder under the operator's cache and
// returns the copy of pkgDir, with a function that deletes it. A batch
// mounts the copy, so nothing that updates or reinstalls the CLI on the host
// while the batch runs (an auto-update, npm, another session) can change or
// break the instrument between tasks: on 2026-10-24 a reinstall of the live
// package during batch2 made 24 of its 60 task runs fail to start the CLI.
//
// only names the one file of pkgDir to copy, relative to it, for an install
// that is a lone executable in a directory it shares with other things (the
// native installer keeps every version there, about 320 MB each); "" copies
// the whole directory, which is right for a package. The copy is made with
// cp -a, so modes and links are kept.
//
// Before copying, Freeze removes the copies that earlier runs left behind:
// a run that is killed cannot delete its own. A copy is removed only when
// the process that made it is shown to be gone, which is when the lock that
// process held on it can be taken; a copy with no such lock file is left
// alone and named on notes, which may be nil.
func Freeze(pkgDir, only string, notes io.Writer) (string, func(), error) {
	if only != "" && !filepath.IsLocal(only) {
		return "", nil, fmt.Errorf("freezing %s: %q is not a file inside it", pkgDir, only)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", nil, err
	}
	base := filepath.Join(cache, "agentprobe")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", nil, err
	}
	mk, err := lockFile(filepath.Join(base, makeLock), true, true)
	if err != nil {
		return "", nil, err
	}
	sweepFrozen(base, notes)
	dir, owner, err := newFrozenDir(base)
	mk.Close() // the copy is ours from here: its lock is held
	if err != nil {
		return "", nil, err
	}
	// The directory goes before its lock is let go, and under makeLock, so
	// no other run ever finds it unlocked or half removed.
	done := func() {
		if mk, err := lockFile(filepath.Join(base, makeLock), true, true); err == nil {
			defer mk.Close()
		}
		removeTree(dir)
		owner.Close()
	}
	dst := filepath.Join(dir, "pkg")
	src, to := pkgDir, dst
	if only != "" {
		src, to = filepath.Join(pkgDir, only), filepath.Join(dst, only)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			done()
			return "", nil, err
		}
	}
	if out, err := exec.Command("cp", "-a", "--", src, to).CombinedOutput(); err != nil {
		done()
		return "", nil, fmt.Errorf("freezing %s: %v: %s", src, err, bytes.TrimSpace(out))
	}
	return dst, done, nil
}

// newFrozenDir makes an empty copy directory in base and locks it for this
// process. The caller holds makeLock.
func newFrozenDir(base string) (string, *os.File, error) {
	dir, err := os.MkdirTemp(base, frozenPrefix)
	if err != nil {
		return "", nil, err
	}
	owner, err := lockFile(filepath.Join(dir, ownerLock), true, false)
	if err != nil {
		removeTree(dir)
		return "", nil, err
	}
	return dir, owner, nil
}

// sweepFrozen removes every copy in base whose owner is gone. The caller
// holds makeLock, so no copy seen here is one another process is still
// creating: a copy without its lock file was not made by this code, and
// whether its maker is alive cannot be told, so it stays.
func sweepFrozen(base string, notes io.Writer) {
	if notes == nil {
		notes = io.Discard
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		fmt.Fprintf(notes, "agentprobe: old frozen CLI copies not looked for: %v\n", err)
		return
	}
	for _, e := range entries {
		// A directory itself, never a link to one: what is removed is
		// only ever inside base.
		if !strings.HasPrefix(e.Name(), frozenPrefix) || e.Type()&fs.ModeType != fs.ModeDir {
			continue
		}
		dir := filepath.Join(base, e.Name())
		owner, err := lockFile(filepath.Join(dir, ownerLock), false, false)
		switch {
		case errors.Is(err, errLocked):
			continue // its run is alive
		case err != nil:
			fmt.Fprintf(notes, "agentprobe: frozen CLI copy %s has no owner lock, so it is left; delete it if no agentprobe is running\n", dir)
			continue
		}
		removeTree(dir)
		owner.Close()
		if _, err := os.Lstat(dir); err == nil {
			fmt.Fprintf(notes, "agentprobe: could not remove the frozen CLI copy a dead run left at %s\n", dir)
		} else {
			fmt.Fprintf(notes, "agentprobe: removed the frozen CLI copy a dead run left at %s\n", dir)
		}
	}
}

// errLocked says another process holds the lock.
var errLocked = errors.New("locked by another process")

// lockFile opens path and takes an exclusive lock on it, which lasts until
// the file is closed or the process ends, however it ends. create makes the
// file if it is missing; wait blocks for the lock instead of failing with
// errLocked. The file is never followed through a link, and the descriptor
// is close-on-exec, so no child keeps the lock.
func lockFile(path string, create, wait bool) (*os.File, error) {
	flag := os.O_RDWR | syscall.O_NOFOLLOW
	if create {
		flag |= os.O_CREATE
	}
	f, err := os.OpenFile(path, flag, 0o600)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	for {
		err = syscall.Flock(int(f.Fd()), how)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errLocked
		}
		return nil, err
	}
	return f, nil
}

// removeTree deletes dir and everything in it. A copy keeps its source's
// modes, and a directory without the write bit cannot be emptied, so the
// directories are given it first.
func removeTree(dir string) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	_ = os.RemoveAll(dir)
}
