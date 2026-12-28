package oracle

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeBwrap is an executable that records its arguments, NUL-separated, in the
// file named by $ORACLE_ARGV_OUT, reports an exit status of 0 on descriptor 3
// as bubblewrap would, so a test can read the exact
// command line ExecuteIn hands to bubblewrap without bubblewrap installed.
func fakeBwrap(t *testing.T) (bin, out string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "bwrap")
	out = filepath.Join(dir, "argv")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\0' \"$@\" > \"$ORACLE_ARGV_OUT\"\necho '{ \"exit-code\": 0 }' >&3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORACLE_ARGV_OUT", out)
	return bin, out
}

// reachableTempDir is a temporary directory with no unlistable directory above
// it, so the command lines recorded here are the ones such a machine produces.
// Under libpam-tmpdir, t.TempDir() is not one (its parent /tmp/user is 0711), so
// the user's cache directory is used instead; reach_test.go covers that case.
func reachableTempDir(t *testing.T) string {
	t.Helper()
	if d := t.TempDir(); UnreachableAncestor(d) == "" {
		return d
	}
	base, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := os.MkdirTemp(base, "oracle-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	if a := UnreachableAncestor(d); a != "" {
		t.Fatalf("no reachable temporary directory: %s cannot be listed", a)
	}
	return d
}

func recordedArgv(t *testing.T, sb Sandbox, cmd string) (root string, argv []string) {
	t.Helper()
	bin, out := fakeBwrap(t)
	root = reachableTempDir(t)
	noStraySockets(t)
	if _, err := ExecuteIn(context.Background(), bin, root, cmd, 5*time.Second, sb); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return root, strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
}

// noStraySockets makes the recorded command line independent of what listens on
// this machine outside the folders the sandbox covers.
func noStraySockets(t *testing.T) {
	t.Helper()
	real := boundSockets
	boundSockets = func() ([]string, error) { return nil, nil }
	t.Cleanup(func() { boundSockets = real })
}

// goldenArgv is the command line of a sandbox over the host root for root, with
// binds bound back after it and tail after the sandbox's own arguments.
func goldenArgv(root string, binds []string, tail ...string) []string {
	argv := []string{"--json-status-fd", "3", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--tmpfs", "/run", "--tmpfs", "/tmp", "--bind", root, root}
	argv = append(argv, binds...)
	argv = append(argv, "--remount-ro", "/run", "--remount-ro", "/tmp",
		"--unshare-all", "--die-with-parent",
		"--unsetenv", "DBUS_SESSION_BUS_ADDRESS", "--unsetenv", "DBUS_SYSTEM_BUS_ADDRESS",
		"--unsetenv", "DOCKER_HOST", "--unsetenv", "SSH_AUTH_SOCK",
		"--unsetenv", "TMUX", "--unsetenv", "TMUX_TMPDIR",
		"--chdir", root, "--setenv", "HOME", root+"/home", "--setenv", "PWD", root, "--")
	return append(argv, tail...)
}

// goldenScript is the shell script the corpus pipelines ran when the paper's
// numbers were produced. It is spelled out rather than built from SudoShim so
// that a change to either is caught here.
const goldenScript = `ulimit -v 4000000 -f 200000 2>/dev/null; sudo() { while [ $# -gt 0 ]; do case "$1" in -u|-g|-h|-p|-C|-D|-r|-t|-T|-U) shift 2;; -*) shift;; *) break;; esac; done; "$@"; }; doas() { sudo "$@"; }; rm -f a.txt`

// TestEmptySandboxArgvUnchanged pins the bubblewrap command line of Execute
// (the zero Sandbox). The recoverability corpus, listpilot, corpusgen and
// composecheck all run through it, so a difference can make their results
// irreproducible. It is the one recorded before HideHost existed, plus the
// covers over the host's sockets and the descriptor bubblewrap reports the
// command's exit on, neither of which the command sees (#547).
func TestEmptySandboxArgvUnchanged(t *testing.T) {
	root, got := recordedArgv(t, Sandbox{}, "rm -f a.txt")
	want := goldenArgv(root, nil, "bash", "-c", goldenScript)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("argv changed:\n got %q\nwant %q", got, want)
	}
}

// TestHideHostMountOrder checks that every mask comes before the binds that
// must stay reachable: bubblewrap applies mounts in order, so a tmpfs placed
// after a bind would shadow it.
func TestHideHostMountOrder(t *testing.T) {
	_, got := recordedArgv(t, Sandbox{HideHost: true, WritableAt: []Mount{{Host: t.TempDir(), At: "/run/x"}}}, "true")
	at := func(flag, val string) int {
		for i := 0; i+1 < len(got); i++ {
			if got[i] == flag && got[i+1] == val {
				return i
			}
		}
		return -1
	}
	lastMask := -1
	for _, d := range HiddenDirs {
		if i := at("--tmpfs", d); i > lastMask {
			lastMask = i
		}
	}
	if at("--tmpfs", "/tmp") < 0 || at("--tmpfs", "/home") < 0 {
		t.Fatalf("no tmpfs over /tmp or /home: %q", got)
	}
	bindRoot := slices.Index(got, HiddenRoot)
	bindOut := slices.Index(got, "/run/x")
	if bindRoot < lastMask || bindOut < lastMask {
		t.Errorf("a bind precedes a mask and would be shadowed: %q", got)
	}
	if at("--hostname", HiddenHostname) < 0 || !slices.Contains(got, "--clearenv") || at("--chdir", HiddenRoot) < 0 {
		t.Errorf("hostname, clearenv or chdir missing: %q", got)
	}
}

// TestWrapWritableArgvUnchanged pins Wrap and Writable without HideHost.
func TestWrapWritableArgvUnchanged(t *testing.T) {
	w := reachableTempDir(t)
	root, got := recordedArgv(t, Sandbox{Wrap: []string{"/usr/bin/env", "-u", "X"}, Writable: []string{w}}, "rm -f a.txt")
	want := goldenArgv(root, []string{"--bind", w, w}, "/usr/bin/env", "-u", "X", "bash", "-c", goldenScript)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("argv changed:\n got %q\nwant %q", got, want)
	}
}
