package oracle

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A read-only root does not keep a command from the programs listening on the
// host: connecting to a Unix socket is not a write, and --unshare-all cuts off
// the network and abstract sockets but not sockets that have a path. A command
// that runs `tmux new -d` or `docker rm` through one acts on the host (#547).
// So every sandbox over the host root covers what listens there.

// socketDirs are where Linux daemons put their sockets: D-Bus, Docker, systemd
// and the key agents under /run (/var/run links to it), tmux, X and SSH under
// /tmp. They are covered whole, so a server that starts during a run is covered
// too.
var socketDirs = []string{"/run", "/tmp"}

// socketEnv are the variables that tell a client where a host daemon listens.
var socketEnv = []string{"DBUS_SESSION_BUS_ADDRESS", "DBUS_SYSTEM_BUS_ADDRESS", "DOCKER_HOST", "SSH_AUTH_SOCK", "TMUX", "TMUX_TMPDIR"}

// UnsetHostEnv is the bubblewrap arguments that take socketEnv out of a sandbox
// that otherwise keeps the operator's environment.
func UnsetHostEnv() []string {
	var args []string
	for _, v := range socketEnv {
		args = append(args, "--unsetenv", v)
	}
	return args
}

// boundSockets lists the paths of the sockets bound on the host.
var boundSockets = procSockets

func procSockets() ([]string, error) {
	b, err := os.ReadFile("/proc/net/unix")
	if err != nil {
		return nil, fmt.Errorf("listing the host's sockets: %w", err)
	}
	return socketPaths(string(b)), nil
}

// socketPaths reads the path column of /proc/net/unix. It is the last column,
// absent for an unbound socket and "@name" for an abstract one, and no column
// before it holds a slash.
func socketPaths(table string) []string {
	var paths []string
	for line := range strings.Lines(table) {
		if i := strings.Index(line, " /"); i >= 0 {
			paths = append(paths, strings.TrimSuffix(line[i+1:], "\n"))
		}
	}
	return paths
}

func under(p string, dirs []string) bool {
	return slices.ContainsFunc(dirs, func(d string) bool { return p == d || strings.HasPrefix(p, d+"/") })
}

// strayCovers covers the sockets bound outside covered, wherever a daemon was
// told to listen: binds puts /dev/null over each, and dirs are folders to hide
// whole, where bubblewrap cannot mount on the socket itself. Two kinds are not
// covered: a socket bound under a relative name, which cannot be located from
// the table, and one whose listener is in another network namespace, which the
// table does not list.
func strayCovers(covered []string) (binds, dirs []string, err error) {
	paths, err := boundSockets()
	if err != nil {
		return nil, nil, err
	}
	slices.Sort(paths)
	for _, p := range slices.Compact(paths) {
		// A path that cannot be resolved cannot be connected to either.
		real, err := filepath.EvalSymlinks(p)
		if err != nil || under(real, covered) {
			continue
		}
		if fi, err := os.Lstat(real); err != nil || fi.Mode()&fs.ModeSocket == 0 {
			continue
		}
		if a := UnreachableAncestor(real); a != "" {
			dirs = append(dirs, a)
		} else {
			binds = append(binds, "--ro-bind", "/dev/null", real)
		}
	}
	return binds, dirs, nil
}

// HostMounts is the start of the bubblewrap command line of a sandbox over the
// host's root: the root read-only with /dev and /proc of its own, what listens
// on the host covered, root and sb's paths bound back, and the covers made
// read-only like the rest. A command line built on it also takes --unshare-all,
// for abstract sockets and the network, and UnsetHostEnv.
func HostMounts(root string, sb Sandbox) ([]string, error) {
	dsts := append([]string{root}, sb.Writable...)
	dsts = append(dsts, sb.ReadOnly...)
	for _, m := range sb.WritableAt {
		dsts = append(dsts, m.At)
	}
	covers := append(ReachMasks(dsts), sb.Masks...)
	for _, d := range socketDirs {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			covers = append(covers, d)
		}
	}
	strays, strayDirs, err := strayCovers(covers)
	if err != nil {
		return nil, err
	}
	// Sorted, a folder comes before the folders in it, so no cover shadows
	// another that was mounted first.
	covers = append(covers, strayDirs...)
	slices.Sort(covers)
	covers = slices.Compact(covers)

	args := []string{"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"}
	for _, m := range covers {
		args = append(args, "--tmpfs", m)
	}
	args = append(args, "--bind", root, root)
	args = appendBinds(args, sb)
	// After the binds, so a socket inside one of them is covered too.
	args = append(args, strays...)
	for _, m := range covers {
		// Read-only again once the binds are in it, like the rest of the
		// host: a write outside root must fail here as it does on a machine
		// that needs no cover, or the labels would differ.
		args = append(args, "--remount-ro", m)
	}
	return args, nil
}

// appendBinds binds sb's paths back over the covers. A writable path inside a
// readable one stays writable.
func appendBinds(args []string, sb Sandbox) []string {
	for _, r := range sb.ReadOnly {
		args = append(args, "--ro-bind", r, r)
	}
	for _, w := range sb.Writable {
		args = append(args, "--bind", w, w)
	}
	for _, m := range sb.WritableAt {
		args = append(args, "--bind", m.Host, m.At)
	}
	return args
}
