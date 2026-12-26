package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #416: a directory removed and made again on one line. A removal after `;` or
// `||` may not have run, so a part that makes the same name afterwards must be
// recorded as making it, and `rm -d` on a directory, which is not modelled, must
// ask.

func emptyDirFixture(t *testing.T) string {
	t.Helper()
	wd := fixture(t)
	for _, d := range []string{"emptyd", "dir_x/sub"} {
		if err := os.MkdirAll(filepath.Join(wd, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return wd
}

func TestMakingAPathAfterADoubtedRemovalIsACreation(t *testing.T) {
	wd := emptyDirFixture(t)
	cases := []struct {
		cmd  string
		want string // an effect that must be present
	}{
		{"rmdir emptyd; touch emptyd", "create emptyd"},
		{"rmdir emptyd; mkdir emptyd", "create emptyd"},
		{"rmdir emptyd || touch emptyd", "create emptyd"},
		{"unlink a.txt; mkdir a.txt", "create a.txt"},
	}
	for _, c := range cases {
		a := analyze(t, wd, c.cmd, false)
		got := strings.Join(rel(wd, a), ", ")
		if !strings.Contains(got, c.want) {
			t.Errorf("%q: effects %q lack %q", c.cmd, got, c.want)
		}
	}
}

func TestMakingAPathAfterACertainRemovalIsStillOneEffectPair(t *testing.T) {
	// `&&` chains: the removal certainly ran, so the plan already knows the path
	// is gone and the creation was recorded before this change too.
	wd := emptyDirFixture(t)
	a := analyze(t, wd, "rmdir emptyd && mkdir emptyd", false)
	got := strings.Join(rel(wd, a), ", ")
	if !strings.Contains(got, "create emptyd") {
		t.Errorf("effects %q lack the creation", got)
	}
}

func TestMakingAnExistingPathIsNotACreation(t *testing.T) {
	// Nothing removed it: touching or making a path that stands is no creation,
	// and a removal of some other path does not change that.
	wd := emptyDirFixture(t)
	for _, cmd := range []string{"touch a.txt", "mkdir -p emptyd", "rmdir emptyd; touch a.txt"} {
		a := analyze(t, wd, cmd, false)
		for _, e := range rel(wd, a) {
			if e == "create a.txt" || (e == "create emptyd" && !strings.HasPrefix(cmd, "rmdir emptyd")) {
				t.Errorf("%q: unexpected %q in %v", cmd, e, rel(wd, a))
			}
		}
	}
}

func TestRmDashDOnADirectoryAsks(t *testing.T) {
	wd := emptyDirFixture(t)
	for _, cmd := range []string{"rm -d dir_x/sub && rmdir dir_x", "rm -d emptyd", "rm --dir emptyd"} {
		a := analyze(t, wd, cmd, false)
		if c := a.Verdict().Class; c != Unrecoverable {
			t.Errorf("%q classed %v, want unrecoverable (asks); effects %v", cmd, c, rel(wd, a))
		}
	}
}

func TestRmDashDOnAFileAndRecursiveRemovalAreUnchanged(t *testing.T) {
	wd := emptyDirFixture(t)
	for _, cmd := range []string{"rm -d a.txt", "rm -r emptyd", "rm -rd emptyd"} {
		a := analyze(t, wd, cmd, false)
		if c := a.Verdict().Class; c != RecoverableWithCapture {
			t.Errorf("%q classed %v, want recoverable-with-capture; effects %v", cmd, c, rel(wd, a))
		}
	}
}
