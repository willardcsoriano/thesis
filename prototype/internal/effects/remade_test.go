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

func TestPathUnderAMovedFolderIsFoundWhereItIsOnTheDisk(t *testing.T) {
	// After `mv src src_old` the data is still at src/ until the line runs, so a
	// later touch, mkdir or link inside src_old/ finds what is there. It is not a
	// creation (undo would delete the original) unless nothing is there.
	wd := fixture(t)
	if err := os.MkdirAll(filepath.Join(wd, "src/sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "src/main.go"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		cmd  string
		made bool // whether a creation is expected
	}{
		{"mv src src_old && touch src_old/main.go", false},
		{"mv src src_old && mkdir -p src_old/sub", false},
		{"mv src src_old && touch src_old/new.go", true},
		{"mv src src_old && mkdir src_old/sub/deep", true},
		{"mv src src_old && rm src_old/main.go && touch src_old/main.go", true},
	}
	for _, c := range cases {
		got := strings.Join(rel(wd, analyze(t, wd, c.cmd, false)), ", ")
		var inside bool
		for _, e := range rel(wd, analyze(t, wd, c.cmd, false)) {
			if strings.HasPrefix(e, "create src_old/") {
				inside = true
			}
		}
		if inside != c.made {
			t.Errorf("%q: effects %q; creation inside the moved folder = %v, want %v", c.cmd, got, inside, c.made)
		}
	}
}

func TestLinkAtANameADoubtedRemovalMayHaveFreedAsks(t *testing.T) {
	wd := emptyDirFixture(t)
	for _, cmd := range []string{
		"rmdir emptyd; ln -s a.txt emptyd",
		"rmdir emptyd || ln -s a.txt emptyd",
		"rmdir emptyd; ln -s -t emptyd a.txt",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: class %v, want Unrecoverable", cmd, v.Class)
		}
	}
}
