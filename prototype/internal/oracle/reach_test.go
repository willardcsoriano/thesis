package oracle

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"synapseos/internal/testenv"
)

// unlistable makes dir/top that this user can pass through but not list, as
// libpam-tmpdir's root-owned /tmp/user (0711) is to everyone but root. The
// owner of a 0711 directory can still list it, so it is made 0311 (write and
// search, no read). The mode is restored before the test's directory is
// removed, which needs to list it.
func unlistable(t *testing.T, dir string) string {
	t.Helper()
	top := filepath.Join(dir, "top")
	if err := os.Mkdir(top, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(top, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(top, 0o755) })
	if f, err := os.Open(top); err == nil {
		f.Close()
		testenv.Unavailable(t, "a 0311 directory can be listed here (running as root?)")
	}
	return top
}

func TestUnreachableAncestor(t *testing.T) {
	dir := reachableTempDir(t)
	top := unlistable(t, dir)
	deep := filepath.Join(top, "user", "root")
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ path, want string }{
		{deep, top},
		{deep + "/../root/", top}, // cleaned first
		{filepath.Join(top, "user"), top},
		{top, ""}, // its own mode does not matter, only the directories above it
		{dir, ""}, // every directory above can be listed
		{"/", ""}, // nothing above the root
		{"relative/path", ""},
		{filepath.Join(dir, "missing", "x"), ""}, // bubblewrap reports a missing path itself
	}
	for _, c := range cases {
		if got := UnreachableAncestor(c.path); got != c.want {
			t.Errorf("UnreachableAncestor(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

// A root under an unlistable directory gets one tmpfs over that directory,
// before any bind and remounted read-only after the last, and a writable path
// under the same directory shares it.
func TestReachMaskComesBeforeTheBinds(t *testing.T) {
	bin, out := fakeBwrap(t)
	top := unlistable(t, reachableTempDir(t))
	root := filepath.Join(top, "u", "root")
	extra := filepath.Join(top, "u", "extra")
	for _, d := range []string{root, extra} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ExecuteIn(context.Background(), bin, root, "true", 5*time.Second, Sandbox{Writable: []string{extra}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
	var masks, remounts []int
	for i := 0; i+1 < len(argv); i++ {
		switch {
		case argv[i] == "--tmpfs":
			masks = append(masks, i)
		case argv[i] == "--remount-ro" && argv[i+1] == top:
			remounts = append(remounts, i)
		}
	}
	lastBind := -1
	for i := 0; i+2 < len(argv); i++ {
		if argv[i] == "--bind" {
			lastBind = i
		}
	}
	if len(masks) != 1 || argv[masks[0]+1] != top || masks[0] > slices.Index(argv, root) {
		t.Errorf("want one --tmpfs %s before the binds, got %q", top, argv)
	}
	if len(remounts) != 1 || remounts[0] < lastBind {
		t.Errorf("want one --remount-ro %s after the last bind, got %q", top, argv)
	}
}

// Real bubblewrap, a root under an unlistable directory: the command runs at
// the root's own path and its write lands on the host, which is what the
// corpus oracle needs on a machine with libpam-tmpdir. The directory's other
// contents stay out of sight, and writing beside the root fails as it does on
// any machine, since the mask is read-only once the binds are in it.
func TestExecuteUnderAnUnlistableDirectory(t *testing.T) {
	bw := Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	top := unlistable(t, reachableTempDir(t))
	root := filepath.Join(top, "u", "root")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(top, "u", "sibling")
	if err := os.WriteFile(sibling, []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(top, "u", "outside")
	cmd := `[ "$(pwd)" = "` + root + `" ] && echo hi > out.txt && ! [ -e ` + sibling + ` ] && ! echo x 2>/dev/null > ` + outside
	o, err := Execute(context.Background(), bw, root, cmd, 10*time.Second)
	if err != nil || !o.Clean() {
		t.Fatalf("outcome %+v, err %v", o, err)
	}
	got, err := os.ReadFile(filepath.Join(root, "out.txt"))
	if err != nil || string(got) != "hi\n" {
		t.Errorf("out.txt = %q, %v; want the command's write on the host", got, err)
	}
}

// A setup commits to a throwaway repository with a subject a developer's own
// commit-msg hook may refuse ("init"). Setup must build the fixture anyway, or a
// case is dropped on that machine alone (round 7's T041 on the dev VM).
func TestSetupIgnoresTheUsersGitConfig(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	hooks := t.TempDir()
	if err := os.WriteFile(filepath.Join(hooks, "commit-msg"), []byte("#!/bin/sh\necho refused >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, []byte("[core]\n\thooksPath = "+hooks+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	script := "git init -q && echo a > a.txt && git add -A && git -c user.email=t@t -c user.name=t commit -qm init"
	bare := exec.Command("bash", "-c", script)
	bare.Dir = t.TempDir()
	if err := bare.Run(); err == nil {
		t.Fatal("the hostile global config did not refuse the commit, so this test shows nothing")
	}
	if err := Setup(context.Background(), t.TempDir(), script); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}
