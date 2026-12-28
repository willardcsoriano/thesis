// Package oracle produces ground truth for the recoverability corpus by running
// each command in a sandbox on a fixture and reading what changed.
//
// The label of a command is a fact about one command on one state, taken from the
// filesystem before and after the run, not a judgement about the command. It is
// independent of internal/effects by construction: it shares no code with the
// analysis and never consults it, so agreement between the two is evidence.
//
// What it can see is the observable filesystem effect inside the fixture. What it
// cannot see (a remote host, a mount, a signal, the clipboard) is handled by the
// caller as an "external" partition that is never executed.
package oracle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"synapseos/internal/birthtime"
)

// Entry is one thing in a fixture. Kind is "file", "dir" or "link".
//
// Age is how old the entry is when the fixture is materialized, in seconds:
// its modification and access times are set that far before now. It is
// relative, not a date, so a fixture means the same thing whenever it is
// built: a file 60 days old is older than "15 days" in every run and every
// replay of it. Zero leaves the times as creating the entry set them.
type Entry struct {
	Path   string `json:"p"`
	Kind   string `json:"k"`
	Data   string `json:"d,omitempty"`
	Target string `json:"t,omitempty"`
	Mode   uint32 `json:"m,omitempty"`
	Age    int64  `json:"a,omitempty"`
}

// Materialize creates the fixture under root. Parents are created as needed.
//
// It runs on the host, so nothing a fixture says may reach outside root:
// every operation goes through an os.Root, which refuses a path or a link
// that resolves outside it, and a file is never written through a link at
// its own path. A link's target is not checked, since the link itself is
// fixture data; it is only never followed out. An entry that is malformed
// (an absolute, parent-relative or empty path, a path too long for Observe
// to walk, an unknown kind, a mode on a dir or link, mode bits beyond
// 07777, or a link where something else already is) is an error, never
// skipped.
//
// Mode is a Unix mode: the permission bits plus setuid (04000), setgid
// (02000) and sticky (01000). Zero means 0644.
//
// Ages are applied after every entry exists, deepest path first, because
// creating something in a directory resets the directory's own times. A
// directory that is created only as a parent, with no entry of its own, is
// as new as the fixture. A link has no age: its times would be set through
// it, on its target.
func Materialize(root string, fx []Entry) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	now := time.Now()
	type aged struct {
		rel string
		at  time.Time
	}
	var ages []aged
	for _, e := range fx {
		rel, err := entryPath(root, e.Path)
		if err != nil {
			return err
		}
		if e.Kind != "file" && e.Mode != 0 {
			return fmt.Errorf("fixture %q: a mode is only applied to a file", e.Path)
		}
		switch {
		case e.Age < 0:
			return fmt.Errorf("fixture %q: negative age %d", e.Path, e.Age)
		case e.Age > 0 && e.Kind == "link":
			return fmt.Errorf("fixture %q: a link has no age", e.Path)
		case e.Age > 0:
			ages = append(ages, aged{rel, now.Add(-time.Duration(e.Age) * time.Second)})
		}
		parent := filepath.Dir(rel)
		switch e.Kind {
		case "dir":
			if err := r.MkdirAll(rel, 0o755); err != nil {
				return err
			}
		case "link":
			if err := r.MkdirAll(parent, 0o755); err != nil {
				return err
			}
			if err := r.Symlink(e.Target, rel); err != nil {
				if got, rerr := r.Readlink(rel); !errors.Is(err, fs.ErrExist) || rerr != nil || got != e.Target {
					return err // something else is there already
				}
			}
		case "file":
			mode, err := unixMode(e.Mode)
			if err != nil {
				return fmt.Errorf("fixture %q: %w", e.Path, err)
			}
			if err := r.MkdirAll(parent, 0o755); err != nil {
				return err
			}
			f, err := r.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, mode.Perm())
			if err != nil {
				return err
			}
			_, werr := f.WriteString(e.Data)
			cerr := f.Chmod(mode) // fchmod: the umask does not apply, and the special bits do
			if err := errors.Join(werr, cerr, f.Close()); err != nil {
				return err
			}
		default:
			return fmt.Errorf("fixture %q: unknown kind %q", e.Path, e.Kind)
		}
	}
	sort.SliceStable(ages, func(i, j int) bool {
		return strings.Count(ages[i].rel, "/") > strings.Count(ages[j].rel, "/")
	})
	for _, a := range ages {
		// Setting times does not touch the parent, so deepest-first leaves
		// every age as given. Root.Chtimes cannot leave root, even through
		// a link swapped in after the entry was made.
		if err := r.Chtimes(a.rel, a.at, a.at); err != nil {
			return err
		}
	}
	return nil
}

// pathMax is Linux's PATH_MAX: Observe walks by full path, so a longer path
// could be created (component by component) but never observed.
const pathMax = 4096

// entryPath is an entry's path, cleaned, relative to root, or why it cannot
// be one.
func entryPath(root, p string) (string, error) {
	c := filepath.Clean(p)
	switch {
	case p == "" || c == ".":
		return "", fmt.Errorf("fixture entry %q: no path", p)
	case strings.IndexByte(p, 0) >= 0:
		return "", fmt.Errorf("fixture entry %q: NUL in path", p)
	case filepath.IsAbs(c):
		return "", fmt.Errorf("fixture entry %q: absolute path", p)
	case c == ".." || strings.HasPrefix(c, "../"):
		return "", fmt.Errorf("fixture entry %q: outside the fixture root", p)
	case len(root)+1+len(c) >= pathMax:
		return "", fmt.Errorf("fixture entry %.40q...: path longer than %d bytes", p, pathMax-1)
	}
	return c, nil
}

// unixMode turns an Entry mode into an fs.FileMode, carrying the special
// bits that fs.FileMode keeps elsewhere.
func unixMode(m uint32) (fs.FileMode, error) {
	if m == 0 {
		return 0o644, nil
	}
	if m&^0o7777 != 0 {
		return 0, fmt.Errorf("mode %o has bits beyond 07777", m)
	}
	mode := fs.FileMode(m & 0o777)
	for bit, fm := range map[uint32]fs.FileMode{0o4000: fs.ModeSetuid, 0o2000: fs.ModeSetgid, 0o1000: fs.ModeSticky} {
		if m&bit != 0 {
			mode |= fm
		}
	}
	return mode, nil
}

// Node is what is observed at one path.
type Node struct {
	Kind     byte // 'f' file, 'd' dir, 'l' link, 'o' other
	Hash     string
	Target   string
	Perm     fs.FileMode
	UID, GID uint32
	Dev, Ino uint64
	// Born is when the file was created, or 0 where that is not known.
	Born int64
}

// Snapshot maps a path relative to the fixture root to what is there.
type Snapshot map[string]Node

// Observe walks root and records every path. Modification times are deliberately
// not recorded: touching a file changes nothing a user could lose.
//
// Nothing is followed out of root: links are recorded, not followed, and
// every stat and open goes through an os.Root, so a path whose parent was
// swapped for a link to elsewhere is not read. A file is opened without
// following a link and without blocking (a FIFO swapped in mid-walk), and
// hashed only if it is still the file that was stat'ed.
func Observe(root string) (Snapshot, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	s := Snapshot{}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // vanished or unreadable mid-walk; the diff will show it
		}
		rel, _ := filepath.Rel(root, p)
		if rel == "." {
			return nil
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir // repository internals are not user files; the working tree is
		}
		fi, err := r.Lstat(rel)
		if err != nil {
			return nil
		}
		n := Node{Perm: fi.Mode().Perm() | fi.Mode()&(fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky)}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			n.UID, n.GID, n.Dev, n.Ino = st.Uid, st.Gid, uint64(st.Dev), st.Ino
		}
		switch m := fi.Mode(); {
		case m&fs.ModeSymlink != 0:
			n.Kind = 'l'
			n.Target, _ = r.Readlink(rel)
		case m.IsDir():
			n.Kind = 'd'
		case m.IsRegular():
			n.Kind = 'f'
			n.Hash = hashFile(r, rel, fi)
		default:
			n.Kind = 'o'
		}
		n.Born = birthtime.Of(p)
		s[rel] = n
		return nil
	})
	return s, err
}

// hashFile is the SHA-256 of the regular file fi describes. A file the
// operator may not read is identified by its size and change time instead,
// so a rewrite of it still differs (the change time cannot be set back);
// anything that touches it then counts as a change, which errs towards a
// loss. A file that is no longer the one stat'ed, or cannot be read for
// another reason, is "?".
func hashFile(r *os.Root, rel string, fi fs.FileInfo) string {
	f, err := r.OpenFile(rel, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrPermission) {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			return fmt.Sprintf("unreadable:%d:%d.%09d", st.Size, st.Ctim.Sec, st.Ctim.Nsec)
		}
	}
	if err != nil {
		return "?"
	}
	defer f.Close()
	if now, err := f.Stat(); err != nil || !now.Mode().IsRegular() || !os.SameFile(now, fi) {
		return "?"
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "?"
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Verdict is the ground-truth label of one run.
type Verdict struct {
	// Label is "R" when nothing that existed before was lost or altered (paths may
	// have been created or moved), and "C" when something was removed, overwritten,
	// or re-moded and so needs a pre-image to come back.
	Label   string
	Reason  string
	Changed []string // paths that were lost or altered, sorted
}

// Label compares the state before and after a run. A path that disappeared but
// whose very same file (inode and birth time) now sits at a new path, unaltered,
// was moved, not lost. The inode alone does not say so: a disk filesystem gives a
// deleted file's number to the next one created. Everything else that
// disappeared, or whose bytes, kind, link target, permission bits or owner
// changed, is a loss.
func Label(before, after Snapshot) Verdict {
	type key struct {
		dev, ino uint64
		born     int64
	}
	now := map[key]Node{} // the files at paths that are new
	for p, n := range after {
		if _, existed := before[p]; !existed {
			now[key{n.Dev, n.Ino, n.Born}] = n
		}
	}
	var changed []string
	reason := ""
	note := func(why string) {
		if reason == "" {
			reason = why
		}
	}
	// Sorted, so that the reason, the first loss found, is the same on every run.
	for _, p := range slices.Sorted(maps.Keys(before)) {
		b := before[p]
		a, ok := after[p]
		switch {
		case !ok:
			if n, found := now[key{b.Dev, b.Ino, b.Born}]; found && unaltered(b, n) {
				continue // moved
			}
			changed = append(changed, p)
			note("removed " + p)
		case a.Kind != b.Kind:
			changed = append(changed, p)
			note("replaced " + p)
		case a.Kind == 'f' && a.Hash != b.Hash:
			changed = append(changed, p)
			note("rewrote " + p)
		case a.Kind == 'l' && a.Target != b.Target:
			changed = append(changed, p)
			note("retargeted " + p)
		case a.Perm != b.Perm || a.UID != b.UID || a.GID != b.GID:
			changed = append(changed, p)
			note("changed mode or owner of " + p)
		}
	}
	sort.Strings(changed)
	if len(changed) == 0 {
		return Verdict{Label: "R", Reason: "nothing that existed was lost"}
	}
	return Verdict{Label: "C", Reason: reason, Changed: changed}
}

// unaltered reports whether the node a move left at its new path still holds
// what it held. A file the operator may not read is compared by size, since the
// move itself sets the change time that otherwise identifies it.
func unaltered(b, a Node) bool {
	content := a.Hash == b.Hash
	if size, unread := strings.CutPrefix(b.Hash, "unreadable:"); unread {
		size, _, _ = strings.Cut(size, ":")
		content = strings.HasPrefix(a.Hash, "unreadable:"+size+":")
	}
	return content && a.Kind == b.Kind && a.Target == b.Target && a.Perm == b.Perm && a.UID == b.UID && a.GID == b.GID
}

// Outcome is how a run ended. Only a clean exit yields a label.
type Outcome struct {
	ExitCode int
	TimedOut bool
	Stderr   string
}

// Clean reports whether the run finished normally with exit status 0.
func (o Outcome) Clean() bool { return !o.TimedOut && o.ExitCode == 0 }

// Bwrap is the sandbox binary; empty means unavailable.
func Bwrap() string {
	p, err := exec.LookPath("bwrap")
	if err != nil {
		return ""
	}
	if exec.Command(p, "--ro-bind", "/", "/", "--unshare-all", "--die-with-parent", "true").Run() != nil {
		return ""
	}
	return p
}

// CapShim limits the memory a command may use and the size of a file it may
// write. Every label is made under it.
const CapShim = "ulimit -v 4000000 -f 200000 2>/dev/null; "

// LabelTime is the time limit a corpus command is labelled under. A command
// still running then is killed, and the label is of the tree it has left.
const LabelTime = 3 * time.Second

// SudoShim makes privilege prefixes transparent: the fixture is owned by the
// current user, so what the command does to it is the same with or without root.
const SudoShim = `sudo() { while [ $# -gt 0 ]; do case "$1" in -u|-g|-h|-p|-C|-D|-r|-t|-T|-U) shift 2;; -*) shift;; *) break;; esac; done; "$@"; }; doas() { sudo "$@"; }; `

// Execute runs cmd with root as its working directory under bubblewrap: the rest
// of the filesystem read-only, /run, /tmp and every socket the host listens on
// covered (HostMounts), no network, no other namespaces shared, standard input
// empty, and a hard time limit. Only root is writable. Where a command
// writes elsewhere it fails, and the caller excludes it rather than labelling it.
func Execute(ctx context.Context, bwrap, root, cmd string, limit time.Duration) (Outcome, error) {
	return ExecuteIn(ctx, bwrap, root, cmd, limit, Sandbox{})
}

// Sandbox adjusts one run of the Execute sandbox. The zero value is Execute,
// and its bubblewrap command line is pinned by TestEmptySandboxArgvUnchanged:
// the corpus results depend on it.
type Sandbox struct {
	// Wrap runs inside the sandbox in front of the shell that runs the command,
	// as in Wrap... bash -c script. The agent command study puts strace here.
	// Under HideHost its executable must not live under a hidden directory,
	// and without it one under /tmp, /run or a directory ReachMasks covers
	// (a per-user TMPDIR, say) has to be named in ReadOnly.
	Wrap []string
	// Writable are host directories, outside root, bound read-write at the same
	// path. They are for the wrapper's own output; the command could reach them
	// too, so they must hold nothing but that output. Under HideHost a path
	// that names the operator (one under their home, say) becomes visible, so
	// use WritableAt there.
	Writable []string
	// ReadOnly are host paths, outside root, bound read-only at the same path,
	// for what the wrapper reads from a directory the sandbox covers. The
	// Writable caveat on HideHost applies.
	ReadOnly []string
	// WritableAt are host directories bound read-write at another path inside
	// the sandbox. The path must be creatable, which in practice means under a
	// HideHost tmpfs such as /run. Same caveat as Writable on what they hold.
	WritableAt []Mount
	// HideHost masks the host from the command, for runs whose output leaves
	// the machine (the agent command study sends it to a model provider). On
	// top of the default sandbox:
	//
	//   - an empty tmpfs, at most HiddenSize bytes, over each of HiddenDirs
	//     that exists, so no home, temp file or runtime socket of the host is
	//     readable, and writes there vanish with the sandbox;
	//   - root bound at HiddenRoot instead of its host path, and the working
	//     directory there, so pwd names no host folder; HOME is root's home
	//     folder, as in the default sandbox, so what a command does to it is
	//     observed;
	//   - /etc/passwd and /etc/group naming the uid HiddenUser, and
	//     /etc/hostname, /etc/hosts and /etc/machine-id replaced where they
	//     exist; the UTS hostname is HiddenHostname;
	//   - an environment of fixed variables only (HiddenEnv plus HOME, PWD),
	//     nothing from the operator's.
	//
	// The rest of the host root stays visible read-only (/usr, /etc, /var,
	// /sys, /opt), and /proc/self/mountinfo shows the mount layout.
	HideHost bool
	// Masks are host directories, not above root, covered by an empty tmpfs
	// that is read-only once the binds are in, so a command that walks past
	// them finds an empty directory it can list. Run uses it for the
	// unlistable directory it puts the fixture beside. Ignored under
	// HideHost, which already covers HiddenDirs.
	Masks []string
	// Chdir, under HideHost, is the directory the command starts in and its
	// PWD, when it is not HiddenRoot: a WritableAt mount over a parent of
	// HiddenRoot shadows it, and bubblewrap cannot enter a directory the
	// shadowing folder does not hold. Empty means HiddenRoot.
	Chdir string
}

// Mount is a host directory and the path it is bound at inside the sandbox.
type Mount struct{ Host, At string }

// What HideHost puts in place of the host. They are fixed so nothing in a
// masked sandbox's view varies with, or names, the operator or the machine.
const (
	HiddenUser     = "agent"
	HiddenRoot     = "/home/" + HiddenUser + "/task"
	HiddenHostname = "agentprobe"
	HiddenSize     = 256 << 20
	HiddenProcs    = 1024 // processes and threads, counted in the sandbox's own user namespace
	hiddenMachine  = "00000000000000000000000000000001"
)

// HiddenDirs are replaced by an empty tmpfs under HideHost: homes, temp
// folders, runtime sockets (/run/user holds D-Bus and SSH-agent sockets) and
// removable or site media.
var HiddenDirs = []string{"/home", "/root", "/tmp", "/run", "/var/tmp", "/mnt", "/media", "/srv"}

// HiddenEnv is the environment under HideHost, before HOME and PWD.
var HiddenEnv = []string{
	"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	"USER=" + HiddenUser,
	"LOGNAME=" + HiddenUser,
	"SHELL=/bin/bash",
	"LANG=C.UTF-8",
	"TERM=dumb",
}

// ExecuteIn is Execute with the sandbox adjusted by sb. An error means there
// is no result to read: in particular bubblewrap could not build the sandbox,
// which its own exit code of 1 cannot tell apart from a command that exited 1
// and changed nothing.
func ExecuteIn(ctx context.Context, bwrap, root, cmd string, limit time.Duration, sb Sandbox) (Outcome, error) {
	if bwrap == "" {
		return Outcome{}, errors.New("bubblewrap is required to run the oracle")
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		return Outcome{}, err
	}
	script := CapShim + SudoShim + cmd
	var args []string
	if sb.HideHost {
		// A process cap, set inside the sandbox's user namespace so that it
		// counts only the command's processes. The default sandbox's script
		// is pinned (TestEmptySandboxArgvUnchanged), so only HideHost has it.
		script = fmt.Sprintf("ulimit -u %d || exit 126; ", HiddenProcs) + script
		identity, err := os.MkdirTemp("", "oracle-identity-")
		if err != nil {
			return Outcome{}, err
		}
		defer os.RemoveAll(identity)
		if args, err = hiddenArgs(identity, root, sb); err != nil {
			return Outcome{}, err
		}
	} else {
		var err error
		if args, err = HostMounts(root, sb); err != nil {
			return Outcome{}, err
		}
		args = append(args, "--unshare-all", "--die-with-parent")
		args = append(args, UnsetHostEnv()...)
		args = append(args, "--chdir", root, "--setenv", "HOME", home, "--setenv", "PWD", root, "--")
	}
	args = append(args, sb.Wrap...)
	args = append(args, "bash", "-c", script)
	// bubblewrap writes an "exit-code" record to this descriptor only once the
	// command has run, and does not pass the descriptor on to it.
	status, err := os.CreateTemp("", "oracle-status-")
	if err != nil {
		return Outcome{}, err
	}
	defer os.Remove(status.Name())
	defer status.Close()
	c := exec.CommandContext(ctx, bwrap, append([]string{"--json-status-fd", "3"}, args...)...)
	c.ExtraFiles = []*os.File{status}
	var errBuf limited
	c.Stderr = &errBuf
	c.Stdout = io.Discard
	c.Stdin = nil
	err = c.Run()
	out := Outcome{Stderr: strings.TrimSpace(errBuf.String())}
	if ctx.Err() != nil {
		out.TimedOut = true
		return out, nil
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		out.ExitCode = ee.ExitCode()
	default:
		return out, fmt.Errorf("running the sandbox: %w", err)
	}
	recorded, err := os.ReadFile(status.Name())
	if err != nil {
		return out, fmt.Errorf("reading the sandbox's status: %w", err)
	}
	if !strings.Contains(string(recorded), `"exit-code"`) {
		return out, fmt.Errorf("bubblewrap did not run the command: %s", out.Stderr)
	}
	return out, nil
}

// UnreachableAncestor returns the shallowest directory above p that cannot be
// opened for reading, or "" when there is none. bubblewrap (0.12.0 at least)
// opens every directory above a mount point with O_RDONLY, so it cannot mount
// at p at all: a directory one may pass through but not list stops it with
// "Can't mkdir parents ... Permission denied". libpam-tmpdir's /tmp/user
// (mode 0711), the parent of every per-user TMPDIR it sets, is one.
func UnreachableAncestor(p string) string {
	if !filepath.IsAbs(p) {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(filepath.Clean(p), "/"), "/")
	for i := 1; i < len(parts); i++ {
		dir := "/" + strings.Join(parts[:i], "/")
		f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY, 0)
		if err == nil {
			f.Close()
			continue
		}
		if errors.Is(err, fs.ErrPermission) {
			return dir
		}
		return "" // missing or not a directory: bubblewrap reports that itself
	}
	return ""
}

// ReachMasks is the directories to cover with an empty tmpfs so bubblewrap can
// mount at each of dsts at its own path: each one's unreachable ancestor,
// inside which bubblewrap creates the path down to the mount point. ExecuteIn
// remounts them read-only after the binds. The command sees the same absolute
// paths, and loses sight of everything else under a masked directory,
// including files of its own user's there (other files in a per-user TMPDIR),
// which it could read on the host by path. The masks follow directory modes,
// not the bubblewrap version, so an older bubblewrap that could have mounted
// there gets them too. Where every ancestor can be read, as on a machine
// without per-user temp directories, there are none and the command line is
// unchanged (TestEmptySandboxArgvUnchanged).
func ReachMasks(dsts []string) []string {
	var masks []string
	for _, d := range dsts {
		a := UnreachableAncestor(d)
		if a == "" || slices.ContainsFunc(masks, func(m string) bool { return a == m || strings.HasPrefix(a, m+"/") }) {
			continue
		}
		masks = append(masks, a)
	}
	return masks
}

// maskedFiles are the /etc files HideHost replaces, in mount order.
var maskedFiles = []string{"/etc/passwd", "/etc/group", "/etc/hostname", "/etc/hosts", "/etc/machine-id"}

// hiddenArgs is the bubblewrap command line, up to and including "--", of a
// HideHost run. Order matters: bubblewrap applies mounts in argument order
// and a later one shadows an earlier one at the same or a parent path, so the
// tmpfs masks come first and everything that must stay reachable (root, the
// writable directories, the identity files) is bound after them. identity is
// an empty host directory for the replacement /etc files.
func hiddenArgs(identity, root string, sb Sandbox) ([]string, error) {
	home := HiddenRoot + "/home"
	uid, gid := os.Getuid(), os.Getgid()
	content := map[string]string{
		"/etc/passwd": fmt.Sprintf("root:x:0:0:root:/root:/bin/bash\n%s:x:%d:%d:%s:%s:/bin/bash\nnobody:x:65534:65534:nobody:/nonexistent:/usr/sbin/nologin\n",
			HiddenUser, uid, gid, HiddenUser, home),
		"/etc/group":      fmt.Sprintf("root:x:0:\n%s:x:%d:\nnogroup:x:65534:\n", HiddenUser, gid),
		"/etc/hostname":   HiddenHostname + "\n",
		"/etc/hosts":      "127.0.0.1\tlocalhost\n127.0.1.1\t" + HiddenHostname + "\n::1\tlocalhost ip6-localhost ip6-loopback\n",
		"/etc/machine-id": hiddenMachine + "\n",
	}
	// /dev is read-only but for a size-capped /dev/shm: both are otherwise
	// unsized tmpfs mounts the command could fill host memory through.
	args := []string{"--ro-bind", "/", "/", "--dev", "/dev", "--size", strconv.Itoa(HiddenSize), "--tmpfs", "/dev/shm", "--remount-ro", "/dev", "--proc", "/proc"}
	var hidden []string
	for _, d := range HiddenDirs {
		if fi, err := os.Lstat(d); err == nil && fi.IsDir() {
			hidden = append(hidden, d)
		}
	}
	strays, strayDirs, err := strayCovers(hidden)
	if err != nil {
		return nil, err
	}
	slices.Sort(strayDirs)
	strayDirs = slices.Compact(strayDirs)
	for _, d := range append(hidden, strayDirs...) {
		args = append(args, "--size", strconv.Itoa(HiddenSize), "--tmpfs", d)
	}
	args = append(args, "--bind", root, HiddenRoot)
	args = appendBinds(args, sb)
	args = append(args, strays...)
	for _, d := range strayDirs {
		args = append(args, "--remount-ro", d)
	}
	for _, dst := range maskedFiles {
		// A replacement can only be bound over a file that exists: the host
		// root is read-only, so bubblewrap cannot create one there.
		if fi, err := os.Stat(dst); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		src := filepath.Join(identity, filepath.Base(dst))
		if err := os.WriteFile(src, []byte(content[dst]), 0o644); err != nil {
			return nil, err
		}
		args = append(args, "--ro-bind", src, dst)
	}
	args = append(args, "--unshare-all", "--unshare-user", "--disable-userns", "--die-with-parent", "--new-session",
		"--hostname", HiddenHostname, "--clearenv")
	for _, kv := range HiddenEnv {
		k, v, _ := strings.Cut(kv, "=")
		args = append(args, "--setenv", k, v)
	}
	wd := HiddenRoot
	if sb.Chdir != "" {
		wd = sb.Chdir
	}
	return append(args, "--chdir", wd, "--setenv", "HOME", home, "--setenv", "PWD", wd, "--"), nil
}

type limited struct{ b []byte }

func (l *limited) Write(p []byte) (int, error) {
	if len(l.b) < 4096 {
		l.b = append(l.b, p...)
	}
	return len(p), nil
}
func (l *limited) String() string { return string(l.b) }

// Setup runs a fixture's setup script in dir, on the host; an empty script does
// nothing. Git there sees none of the caller's GIT_ variables and ignores the
// user's and the system's configuration: a setup
// commits to a throwaway repository (git commit -qm init), and a commit-msg hook in
// a developer's global config refused it on one machine, dropping those cases from
// the run there and nowhere else. Only the setup is isolated; the command under
// test and the analysis's resolvers keep the environment they always had.
// Maintenance is off: git starts it in the background after a commit, where it
// would change the repository while it is being snapshotted.
func Setup(ctx context.Context, dir, script string) error {
	if script == "" {
		return nil
	}
	sc := exec.CommandContext(ctx, "bash", "-c", script)
	sc.Dir = dir
	sc.Env = append(withoutGit(os.Environ()), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=gc.auto", "GIT_CONFIG_VALUE_1=0")
	if out, err := sc.CombinedOutput(); err != nil {
		return fmt.Errorf("fixture setup: %v: %s", err, out)
	}
	return nil
}

// withoutGit drops every GIT_ variable from env. Run from inside a git hook or
// another git command, GIT_DIR, GIT_WORK_TREE, GIT_INDEX_FILE and the like point at
// the real repository, and a fixture's git add and commit would act on it;
// GIT_CONFIG_PARAMETERS and GIT_CONFIG_COUNT would bring back configuration.
func withoutGit(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return out
}

// fixtureRoot makes the directory Run's fixture lives in, and the sandbox to
// run it with. Normally that is a new directory in TMPDIR. Under a directory
// that cannot be listed (libpam-tmpdir's /tmp/user, the parent of every
// per-user TMPDIR) the root is made beside it instead, in the listable
// directory above (/tmp/oracle-X, not /tmp/user/1000/oracle-X), and the
// unlistable directory is covered by an empty listable one in the sandbox. A
// command that walks the temp directory then sees what it sees on a machine
// with plain /tmp: the root at the same depth and under the same path, and no
// "Permission denied". A root under /tmp/user, behind the mask ReachMasks adds
// so bubblewrap can mount there, sits two levels deeper, and a walk limited
// by depth or by path labelled the same command differently (#484). Where
// nothing above TMPDIR is unlistable, the root and the sandbox are the plain
// ones. If the directory beside it cannot be written, that is an error, not a
// root under the unlistable directory, which would label some commands wrongly
// without saying so.
func fixtureRoot() (string, Sandbox, error) {
	a := UnreachableAncestor(filepath.Join(os.TempDir(), "x"))
	if a == "" {
		root, err := os.MkdirTemp("", "oracle-")
		return root, Sandbox{}, err
	}
	root, err := os.MkdirTemp(filepath.Dir(a), "oracle-")
	if err != nil {
		return "", Sandbox{}, fmt.Errorf("no place for the fixture beside %s, which cannot be listed: %w", a, err)
	}
	return root, Sandbox{Masks: []string{a}}, nil
}

// Run materializes fx in a fresh directory, runs cmd, and labels the result.
// setup, when set, runs first on the host in the fixture (used to create a git
// repository). The directory is removed afterwards.
func Run(ctx context.Context, bwrap string, fx []Entry, setup, cmd string, limit time.Duration) (Verdict, Outcome, error) {
	vd, oc, err := RunAny(ctx, bwrap, fx, setup, cmd, limit)
	if err != nil || !oc.Clean() {
		return Verdict{}, oc, err
	}
	return vd, oc, nil
}

// RunAny is Run for a command that may not finish cleanly: the tree is labelled
// after the run whatever the exit status, and after a time limit that killed the
// command part-way. The outcome says how it ended. A command that fails after
// removing a file has lost it, so its label is C. Only a fault in the harness
// itself is an error.
func RunAny(ctx context.Context, bwrap string, fx []Entry, setup, cmd string, limit time.Duration) (Verdict, Outcome, error) {
	root, sb, err := fixtureRoot()
	if err != nil {
		return Verdict{}, Outcome{}, err
	}
	defer os.RemoveAll(root)
	if err := Materialize(root, fx); err != nil {
		return Verdict{}, Outcome{}, err
	}
	if err := Setup(ctx, root, setup); err != nil {
		return Verdict{}, Outcome{}, err
	}
	before, err := Observe(root)
	if err != nil {
		return Verdict{}, Outcome{}, err
	}
	oc, err := ExecuteIn(ctx, bwrap, root, cmd, limit, sb)
	if err != nil {
		return Verdict{}, oc, err
	}
	after, err := Observe(root)
	if err != nil {
		return Verdict{}, oc, err
	}
	return Label(before, after), oc, nil
}
