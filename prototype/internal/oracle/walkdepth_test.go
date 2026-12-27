package oracle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"synapseos/internal/testenv"
)

// #484: a walk of the directory that holds the temporary folders that is
// limited by depth or by path must label the same whether or not the machine
// has per-user temp directories (libpam-tmpdir's unlistable /tmp/user).
// TestWalkingTheTempDirLabelsTheSameInBothLayouts covers walks nothing limits.
// Here the fixture root sat two directories deeper under a per-user TMPDIR
// (/tmp/user/1000/oracle-X, not /tmp/oracle-X), so a walk that stops at depth 2,
// or names /tmp/oracle-*, missed it and a walk that starts at depth 3 found it.
//
// Real bubblewrap through Run, which makes its own root as the corpus
// generator does. BASE stands for /tmp: the plain layout puts TMPDIR at BASE,
// the per-user one below an unlistable directory in BASE. Each line must get
// the label it has on a plain machine, which is written out here (the fixture
// root is BASE/oracle-X, so its file is two levels below BASE), and must run
// clean there too, since a walk that exits 1 on "Permission denied" is dropped
// from the corpus.
func TestDepthAndPathLimitedWalksLabelTheSameInBothLayouts(t *testing.T) {
	bw := Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	walks := []struct{ line, plain string }{
		{`find BASE -maxdepth 2 -name zzcore | xargs -r rm`, "C"},
		{`find BASE -maxdepth 2 -name zzcore -delete`, "C"},
		{`find BASE -maxdepth 3 -name zzcore -delete`, "C"},
		{`rm -f BASE/*/zzcore`, "C"},
		{`rm -f BASE/oracle-*/zzcore`, "C"},
		{`find BASE -path 'BASE/oracle-*' -name zzcore -delete`, "C"},
		{`find BASE -mindepth 3 -name zzcore -delete`, "R"},
		{`rm -f BASE/*/*/*/zzcore`, "R"},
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
				cmd := strings.ReplaceAll(w.line, "BASE", base)
				v, o, err := Run(context.Background(), bw, fx, "", cmd, 10*time.Second)
				if err != nil || !o.Clean() {
					t.Errorf("%s: outcome %+v, err %v", w.line, o, err)
					continue
				}
				if v.Label != w.plain {
					t.Errorf("%s: label %s (%s), want %s as on a plain machine", w.line, v.Label, v.Reason, w.plain)
				}
			}
		})
	}
}

// Masks cover the directory like a reach mask does: an empty tmpfs before the
// binds, read-only after the last, and the plain command line is untouched
// when there are none (TestEmptySandboxArgvUnchanged).
func TestMasksAreCoveredBeforeTheBindsAndRemountedAfter(t *testing.T) {
	bin, out := fakeBwrap(t)
	root := reachableTempDir(t)
	mask := filepath.Join(reachableTempDir(t), "top")
	if _, err := ExecuteIn(context.Background(), bin, root, "true", 5*time.Second, Sandbox{Masks: []string{mask}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
	var tmpfs, remount, bind int = -1, -1, -1
	for i := 0; i+1 < len(argv); i++ {
		switch {
		case argv[i] == "--tmpfs" && argv[i+1] == mask:
			tmpfs = i
		case argv[i] == "--remount-ro" && argv[i+1] == mask:
			remount = i
		case argv[i] == "--bind":
			bind = i
		}
	}
	if tmpfs < 0 || remount < 0 || !(tmpfs < bind && bind < remount) {
		t.Errorf("want --tmpfs %s before the bind and --remount-ro after it, got %q", mask, argv)
	}
}

// With nowhere to write beside the unlistable directory the fixture is not
// put under it, where it would be labelled differently: Run says so.
func TestNoRoomBesideTheUnlistableDirectoryIsAnError(t *testing.T) {
	bw := Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	base := reachableTempDir(t)
	top := unlistable(t, base)
	mine := filepath.Join(top, "1000")
	if err := os.Mkdir(mine, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(base, 0o755) })
	if f, err := os.CreateTemp(base, "probe-"); err == nil {
		f.Close()
		os.Remove(f.Name())
		testenv.Unavailable(t, "a 0555 directory can be written here (running as root?)")
	}
	t.Setenv("TMPDIR", mine)
	_, _, err := Run(context.Background(), bw, nil, "", "true", 10*time.Second)
	if err == nil || !strings.Contains(err.Error(), "no place for the fixture beside "+top) {
		t.Errorf("Run error = %v, want one naming %s", err, top)
	}
	if ents, _ := os.ReadDir(mine); len(ents) != 0 {
		t.Errorf("a fixture was left under the unlistable directory: %v", ents)
	}
}
