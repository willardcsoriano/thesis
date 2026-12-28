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
		case argv[i] == "--tmpfs" && !slices.Contains(socketDirs, argv[i+1]):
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

// Run from inside a git hook, GIT_DIR and GIT_WORK_TREE point at the repository the
// hook belongs to. A setup that commits must still commit to its own throwaway
// repository, and leave that one untouched.
func TestSetupIgnoresTheCallersGitEnvironment(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	outside := t.TempDir()
	git := func(args ...string) string {
		c := exec.Command("git", append([]string{"-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
		c.Dir = outside
		c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(outside, "x"), []byte("x\n"), 0o644)
	git("add", "-A")
	git("commit", "-qm", "outside")
	head := git("rev-parse", "HEAD")
	t.Setenv("GIT_DIR", filepath.Join(outside, ".git"))
	t.Setenv("GIT_WORK_TREE", outside)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(outside, ".git", "index"))
	dir := t.TempDir()
	script := "git init -q && echo a > a.txt && git add -A && git -c user.email=t@t -c user.name=t commit -qm init"
	if err := Setup(context.Background(), dir, script); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("GIT_DIR", "")
	os.Unsetenv("GIT_DIR")
	os.Unsetenv("GIT_WORK_TREE")
	os.Unsetenv("GIT_INDEX_FILE")
	if got := git("rev-parse", "HEAD"); got != head {
		t.Errorf("the outside repository moved from %s to %s", head, got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		t.Errorf("the fixture has no repository of its own: %v", err)
	}
}

// A commit in a setup must start no maintenance, which git runs in the
// background while the fixture is being snapshotted. The repository asks for it
// in its own config, so only Setup stops it.
func TestSetupStartsNoBackgroundMaintenance(t *testing.T) {
	dir := t.TempDir()
	script := "git init -q && git config maintenance.auto true && git config gc.auto 1 && " +
		"GIT_TRACE=\"$PWD/trace\" git -c user.email=t@t -c user.name=t commit -q --allow-empty -m init"
	if err := Setup(context.Background(), dir, script); err != nil {
		t.Fatal(err)
	}
	trace, err := os.ReadFile(filepath.Join(dir, "trace"))
	if err != nil || !strings.Contains(string(trace), "git commit") {
		t.Fatalf("no trace to read: %v\n%s", err, trace)
	}
	for _, started := range []string{"maintenance run", "gc --auto"} {
		if strings.Contains(string(trace), started) {
			t.Errorf("commit started %q:\n%s", started, trace)
		}
	}
}

// #226: the label of a command that walks the directory holding the temporary
// folders must not depend on whether the machine has per-user temp directories
// (libpam-tmpdir's unlistable /tmp/user). Real bubblewrap through Run, which
// makes its own root in TMPDIR as the corpus generator does, in both layouts:
// every unbounded destructive walk of /tmp gets the label it gets on a plain
// machine, C, and runs clean there too (a walk that exits 1 on "Permission denied" is dropped
// from the corpus, as a command the laptop labels C would be). The mask over
// the unlistable directory is the sandbox's own, empty and listable, with the
// root bound inside it; making it unlistable (--chmod 0311) hid the root from
// every such walk and flipped these labels from C to R. Walks that depend on
// depth or on a path through the per-user folder still differ between the
// layouts (find -maxdepth 2, rm -f /tmp/*/zzcore): that is #484, not pinned here.
func TestWalkingTheTempDirLabelsTheSameInBothLayouts(t *testing.T) {
	bw := Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	walks := []string{
		`find BASE -name zzcore -print | xargs rm -f`,
		`find BASE -name zzcore -print0 | xargs -0 rm -f`,
		`find BASE -name zzcore -delete; true`,
		`find BASE -name zzcore -type f -delete`,
		`find BASE -name zzcore -exec rm {} \; ; echo done`,
		`for f in $(find BASE -name zzcore); do rm "$f"; done`,
		`grep -rl keep BASE --include=zzcore | xargs -r rm`,
		`shopt -s globstar; rm -f BASE/**/zzcore`,
	}
	fx := []Entry{{Path: "zzcore", Kind: "file", Data: "keep"}}
	for _, layout := range []string{"plain", "per-user"} {
		t.Run(layout, func(t *testing.T) {
			base := reachableTempDir(t)
			if layout == "per-user" {
				top := unlistable(t, base)
				mine := filepath.Join(top, "1000")
				if err := os.Mkdir(mine, 0o700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("TMPDIR", mine)
			} else {
				t.Setenv("TMPDIR", base)
			}
			for _, w := range walks {
				cmd := strings.ReplaceAll(w, "BASE", base)
				v, o, err := Run(context.Background(), bw, fx, "", cmd, 10*time.Second)
				if err != nil || !o.Clean() {
					t.Errorf("%s: outcome %+v, err %v", w, o, err)
					continue
				}
				if v.Label != "C" {
					t.Errorf("%s: label %s (%s), want C as on a plain machine", w, v.Label, v.Reason)
				}
			}
		})
	}
}
