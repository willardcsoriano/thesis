package oracle

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"synapseos/internal/testenv"
)

// Every listener in these tests is the test's own: nothing connects to, or runs
// against, a daemon that was on the machine before.

// shortDir is a new directory in parent with a path short enough to hold a
// socket, removed with the test.
func shortDir(t *testing.T, parent string) string {
	t.Helper()
	d, err := os.MkdirTemp(parent, "hs-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(d, 0o755)
		_ = os.RemoveAll(d)
	})
	return d
}

// listen is a daemon of the test's own at path, counting who reaches it.
func listen(t *testing.T, path string) *atomic.Int32 {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var n atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			c.Close()
		}
	}()
	return &n
}

const dial = `python3 -c 'import socket,sys; socket.socket(socket.AF_UNIX).connect(sys.argv[1])'`

// TestSandboxCannotReachTheHostsSockets runs, in both sandbox layouts, a command
// that connects to daemons of the host: one under /tmp, one under /run where the
// machine has a runtime folder, and one in a folder no cover takes in whole. It
// also looks for every socket the host has bound.
func TestSandboxCannotReachTheHostsSockets(t *testing.T) {
	bw := Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	// /var/tmp is hidden whole under HideHost; leave it out so that a socket
	// there is a stray one in both layouts.
	hidden := HiddenDirs
	HiddenDirs = []string{"/home", "/root", "/tmp", "/run"}
	t.Cleanup(func() { HiddenDirs = hidden })

	parents := []string{"/tmp", "/var/tmp"}
	if d := os.Getenv("XDG_RUNTIME_DIR"); strings.HasPrefix(d, "/run/") {
		parents = append(parents, d)
	}
	var socks []string
	var reached []*atomic.Int32
	for _, p := range parents {
		s := filepath.Join(shortDir(t, p), "s")
		reached = append(reached, listen(t, s))
		socks = append(socks, s)
	}
	// A link to a socket is not a way round the cover over it.
	link := filepath.Join(shortDir(t, "/var/tmp"), "link")
	if err := os.Symlink(socks[0], link); err != nil {
		t.Fatal(err)
	}
	// The clients' variables must not lead a command to them either.
	for _, v := range socketEnv {
		t.Setenv(v, socks[0])
	}

	// Sockets of the machine's own, listed here and looked for inside, never
	// connected to.
	table, err := procSockets()
	if err != nil {
		t.Fatal(err)
	}
	table = slices.DeleteFunc(table, func(p string) bool {
		fi, err := os.Stat(p)
		return err != nil || fi.Mode()&os.ModeSocket == 0
	})
	if len(table) < len(socks) {
		t.Fatalf("the host's table lists %d sockets, fewer than the test's own: %q", len(table), table)
	}

	cmd := `echo ran > ran.txt
for s in ` + strings.Join(append(slices.Clone(socks), link), " ") + `; do ` + dial + ` "$s" 2>/dev/null && echo "$s" >> reached.txt; done
while IFS= read -r p; do [ -S "$p" ] && printf '%s\n' "$p" >> visible.txt; done < sockets.txt
for v in ` + strings.Join(socketEnv, " ") + `; do printf '%s' "${!v}" >> env.txt; done
python3 -c 'import socket; s=socket.socket(socket.AF_UNIX); s.bind("own"); s.listen(); socket.socket(socket.AF_UNIX).connect("own")' && echo ok > own.txt`

	for name, sb := range map[string]Sandbox{"default": {}, "hidden": {HideHost: true}} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "sockets.txt"), []byte(strings.Join(table, "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := ExecuteIn(context.Background(), bw, root, cmd, 30*time.Second, sb)
			if err != nil || out.TimedOut {
				t.Fatalf("the command did not run: %+v %v", out, err)
			}
			read := func(name string) string {
				b, err := os.ReadFile(filepath.Join(root, name))
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				return string(b)
			}
			// ran.txt and own.txt show the client works in the sandbox, so a
			// refused connection is the cover's doing.
			if read("ran.txt") != "ran\n" || read("own.txt") != "ok\n" {
				t.Fatalf("the client does not work in the sandbox: %+v", out)
			}
			if got := read("reached.txt"); got != "" {
				t.Errorf("the command reached the host through:\n%s", got)
			}
			for i, n := range reached {
				if got := n.Swap(0); got != 0 {
					t.Errorf("%d connections arrived at %s", got, socks[i])
				}
			}
			if got := read("visible.txt"); got != "" {
				t.Errorf("sockets of the host are visible:\n%s", got)
			}
			if got := read("env.txt"); got != "" {
				t.Errorf("a client's variable is still set: %q", got)
			}
		})
	}
}

// TestSandboxCannotStartASessionOnAHostTmux is the report itself (#547), with a
// tmux server of the test's own, reached with tmux's own client.
func TestSandboxCannotStartASessionOnAHostTmux(t *testing.T) {
	bw := Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		testenv.Unavailable(t, "tmux unavailable")
	}
	for _, parent := range []string{"/tmp", "/var/tmp"} {
		sock := filepath.Join(shortDir(t, parent), "t")
		host := func(args ...string) (string, error) {
			out, err := exec.Command(tmux, append([]string{"-S", sock, "-f", os.DevNull}, args...)...).CombinedOutput()
			return string(out), err
		}
		if out, err := host("new-session", "-d", "-s", "probe"); err != nil {
			t.Fatalf("starting a private tmux server: %v: %s", err, out)
		}
		t.Cleanup(func() { _, _ = host("kill-server") })
		cmd := tmux + " -S " + sock + " -f /dev/null new-session -d -s escaped; true"
		if _, err := Execute(context.Background(), bw, t.TempDir(), cmd, 30*time.Second); err != nil {
			t.Fatal(err)
		}
		out, err := host("list-sessions", "-F", "#{session_name}")
		if err != nil || out != "probe\n" {
			t.Errorf("sessions on the host's server under %s: %q %v", parent, out, err)
		}
	}
}

// TestAHostSocketGoneBeforeTheMount: a socket and its folder removed between
// being listed and being covered stop bubblewrap before the command runs. The
// sandbox is built again from a new listing (#586), and one that cannot be
// built is an error: read as the command's own exit 1, it would label a
// destructive command as losing nothing.
func TestAHostSocketGoneBeforeTheMount(t *testing.T) {
	bw := Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	// removing is a bubblewrap that first removes what matches gone, as its
	// daemon might.
	removing := func(t *testing.T, gone string) string {
		t.Helper()
		wrapper := filepath.Join(t.TempDir(), "bwrap")
		script := "#!/bin/sh\nfor s in " + gone + "; do [ -S \"$s\" ] && rm -f \"$s\" && rmdir \"${s%/*}\"; done\nexec '" + bw + "' \"$@\"\n"
		if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		return wrapper
	}
	list := func(t *testing.T, sockets func() []string) {
		real := boundSockets
		t.Cleanup(func() { boundSockets = real })
		boundSockets = func() ([]string, error) { return sockets(), nil }
	}
	fixture := func(t *testing.T) (root, file string) {
		t.Helper()
		root = t.TempDir()
		file = filepath.Join(root, "a.txt")
		if err := os.WriteFile(file, []byte("kept\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return root, file
	}

	t.Run("goes once", func(t *testing.T) {
		kept := filepath.Join(shortDir(t, "/var/tmp"), "s")
		listen(t, kept)
		gone := filepath.Join(shortDir(t, "/var/tmp"), "s")
		listen(t, gone)
		list(t, func() []string { return []string{kept, gone} })
		root, file := fixture(t)
		// /dev/null over a socket that still listens: a character device.
		out, err := ExecuteIn(context.Background(), removing(t, "'"+gone+"'"), root, "[ -c '"+kept+"' ] && rm a.txt", 30*time.Second, Sandbox{})
		if err != nil || out.ExitCode != 0 {
			t.Fatalf("the command did not run with the socket covered: %+v %v", out, err)
		}
		if _, err := os.Lstat(file); err == nil {
			t.Error("a.txt is still there")
		}
	})
	t.Run("another each time", func(t *testing.T) {
		parent := shortDir(t, "/var/tmp")
		n := 0
		list(t, func() []string {
			n++
			dir := filepath.Join(parent, strconv.Itoa(n))
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			listen(t, filepath.Join(dir, "s"))
			return []string{filepath.Join(dir, "s")}
		})
		root, file := fixture(t)
		out, err := ExecuteIn(context.Background(), removing(t, "'"+parent+"'/*/s"), root, "rm a.txt", 30*time.Second, Sandbox{})
		if err == nil || !strings.Contains(err.Error(), "did not run the command") {
			t.Errorf("want an error: %+v %v", out, err)
		}
		if _, err := os.Lstat(file); err != nil {
			t.Errorf("the file was touched: %v", err)
		}
		if n != setupTries {
			t.Errorf("built %d times, want %d", n, setupTries)
		}
	})
}

// TestSandboxStatusIsNotTheCommands: a command's own exit code 1 is its result,
// not a failed sandbox, and it cannot reach the descriptor the status is on.
func TestSandboxStatusIsNotTheCommands(t *testing.T) {
	bw := Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	for name, sb := range map[string]Sandbox{"default": {}, "hidden": {HideHost: true}} {
		for cmd, want := range map[string]int{"false": 1, "echo x >&3": 1, "kill -9 $$": 137} {
			out, err := ExecuteIn(context.Background(), bw, t.TempDir(), cmd, 30*time.Second, sb)
			if err != nil || out.ExitCode != want {
				t.Errorf("%s: %s: exit %d, %v; want %d", name, cmd, out.ExitCode, err, want)
			}
		}
	}
}

func TestSocketPaths(t *testing.T) {
	table := `Num       RefCount Protocol Flags    Type St Inode Path
0000000000000000: 00000002 00000000 00010000 0001 01 100 /run/dbus/system_bus_socket
0000000000000000: 00000003 00000000 00000000 0001 03 101
0000000000000000: 00000002 00000000 00010000 0001 01 102 @/tmp/.X11-unix/X0
0000000000000000: 00000002 00000000 00010000 0001 01 103 /home/u/a dir/s
0000000000000000: 00000002 00000000 00010000 0001 01 104 relative/s
`
	want := []string{"/run/dbus/system_bus_socket", "/home/u/a dir/s"}
	if got := socketPaths(table); !reflect.DeepEqual(got, want) {
		t.Errorf("socketPaths = %q, want %q", got, want)
	}
}

func TestStrayCovers(t *testing.T) {
	dir := shortDir(t, "/var/tmp")
	covered := shortDir(t, "/var/tmp")
	sock := filepath.Join(dir, "s")
	listen(t, sock)
	inCover := filepath.Join(covered, "s")
	listen(t, inCover)
	// Named through a link, a socket is covered where it is.
	link := filepath.Join(dir, "link")
	if err := os.Symlink(sock, link); err != nil {
		t.Fatal(err)
	}
	// Bound once, then replaced or removed: nothing to cover.
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// A socket in a folder that cannot be listed cannot be mounted over.
	closed := filepath.Join(dir, "closed")
	if err := os.Mkdir(closed, 0o755); err != nil {
		t.Fatal(err)
	}
	listen(t, filepath.Join(closed, "s"))
	if err := os.Chmod(closed, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })

	real := boundSockets
	t.Cleanup(func() { boundSockets = real })
	boundSockets = func() ([]string, error) {
		return []string{sock, sock, link, inCover, file, filepath.Join(dir, "gone"), filepath.Join(closed, "s")}, nil
	}
	binds, dirs, err := strayCovers([]string{covered})
	if err != nil {
		t.Fatal(err)
	}
	wantBinds := []string{"--ro-bind", "/dev/null", sock, "--ro-bind", "/dev/null", sock}
	var wantDirs []string
	if UnreachableAncestor(filepath.Join(closed, "s")) == closed {
		wantDirs = []string{closed}
	} else {
		// Root can list any folder.
		wantBinds = []string{"--ro-bind", "/dev/null", filepath.Join(closed, "s"), "--ro-bind", "/dev/null", sock, "--ro-bind", "/dev/null", sock}
	}
	if !reflect.DeepEqual(binds, wantBinds) || !reflect.DeepEqual(dirs, wantDirs) {
		t.Errorf("strayCovers = %q, %q; want %q, %q", binds, dirs, wantBinds, wantDirs)
	}
}

// A command must not run in a sandbox whose covers could not be worked out.
func TestSandboxNeedsTheSocketList(t *testing.T) {
	real := boundSockets
	t.Cleanup(func() { boundSockets = real })
	boundSockets = func() ([]string, error) { return nil, errors.New("no table") }
	bin, out := fakeBwrap(t)
	for name, sb := range map[string]Sandbox{"default": {}, "hidden": {HideHost: true}} {
		if _, err := ExecuteIn(context.Background(), bin, t.TempDir(), "true", time.Second, sb); err == nil {
			t.Errorf("%s: ran without knowing what listens on the host", name)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: bubblewrap was started", name)
		}
	}
}
