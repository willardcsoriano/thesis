package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #416: a directory removed and made again on one line. A removal after `;` or
// `||` may not have run, so a part that makes the same name afterwards must be
// recorded as making it. (`rm -d` on a directory was a placeholder that asked here
// until #425 modelled it.)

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

// #425: rm -d removes a directory that is empty by the time it runs, as rmdir does,
// so it is judged against what the line has done to the directory.
func TestRmDashDOnAnEmptyDirectoryIsARemoval(t *testing.T) {
	wd := emptyDirFixture(t)
	for _, tc := range []struct{ cmd, want string }{
		{"rm -d emptyd", "remove emptyd"},
		{"rm --dir emptyd", "remove emptyd"},
		{"rm -d dir_x/sub && rmdir dir_x", "remove dir_x"},
		{"rm -d dir_x/sub && rm -d dir_x", "remove dir_x"},
		{"mv emptyd emptyd2 && rm -d emptyd2", "remove emptyd"},
		{"mv emptyd emptyd2 && rmdir emptyd2", "remove emptyd"},
	} {
		a := analyze(t, wd, tc.cmd, false)
		if c := a.Verdict().Class; c != RecoverableWithCapture {
			t.Errorf("%q classed %v, want recoverable-with-capture; effects %v", tc.cmd, c, rel(wd, a))
		}
		if got := strings.Join(rel(wd, a), ", "); !strings.Contains(got, tc.want) {
			t.Errorf("%q: effects %q lack %q", tc.cmd, got, tc.want)
		}
	}
}

// A directory the line made and removes again nets out to nothing, so it is not a
// removal to record, but it must not ask either.
func TestRmDashDOnADirectoryTheLineMadeDoesNotAsk(t *testing.T) {
	wd := emptyDirFixture(t)
	a := analyze(t, wd, "mkdir n && rm -d n", false)
	if c := a.Verdict().Class; c == Unrecoverable {
		t.Errorf("classed %v; effects %v", c, rel(wd, a))
	}
}

func TestMovingAnEmptyDirectoryThenRemovingItIsARemoval(t *testing.T) {
	wd := emptyDirFixture(t)
	if err := os.WriteFile(filepath.Join(wd, "emptyd", "held"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// emptyd holds a file here, so moving it and removing it cannot be judged empty.
	a := analyze(t, wd, "mv emptyd emptyd2 && rmdir emptyd2", false)
	if c := a.Verdict().Class; c != Unrecoverable {
		t.Errorf("a moved folder holding a file classed %v, want unrecoverable; effects %v", c, rel(wd, a))
	}
}

func TestRmDashDOnADirectoryThatIsNotEmptyAsks(t *testing.T) {
	wd := emptyDirFixture(t)
	if err := os.WriteFile(filepath.Join(wd, "emptyd", "held"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"rm -d dir_x",                          // holds sub on disk
		"rm -d emptyd",                         // holds a file on disk
		"touch dir_x/sub/x && rm -d dir_x/sub", // filled by the line
		"mkdir dir_x/sub/y && rm -d dir_x/sub", // a directory made inside
		"mv a.txt dir_x/sub && rm -d dir_x/sub",
		"rm -d dir_x/sub; touch dir_x/sub/x; rm -d dir_x", // a removal that may not have run
		"rm -d dir_x/sub || rm -d dir_x",
	} {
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

// #439: a line that removes a directory with rm -d and then gives its name to a file
// cannot be undone once a part that may have failed sits between, because the name is
// the directory if the removal did not run and the file if it did. It must ask, not
// promise an undo that fails or destroys the file.
func TestARemovedDirectoryNameReusedAfterADoubtAsks(t *testing.T) {
	wd := emptyDirFixture(t)
	if err := os.MkdirAll(filepath.Join(wd, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "x", "k"), []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"rm -d emptyd ; mv a.txt emptyd",
		"rm -d emptyd ; mv a.txt emptyd ; rm -f emptyd",
		"rm -d emptyd ; mv x/k emptyd ; truncate -s 0 emptyd",
		"rm -d emptyd ; cp a.txt emptyd",
		"rm -d emptyd ; ln -s a.txt emptyd",
		"false || rm -d emptyd && mv a.txt emptyd",
		"false || rm -d emptyd && mv -T a.txt emptyd",
		"rm -d emptyd && mv a.txt emptyd ; rm -f emptyd",
		"rm -d emptyd && mv a.txt emptyd ; rm emptyd",
		"rm -d emptyd && mv x/k emptyd ; truncate -s 0 emptyd",
		"rm -d emptyd && mv a.txt emptyd ; cp x/k emptyd",
		"rm -d emptyd && mv a.txt emptyd ; mv x/k emptyd",
	} {
		a := analyze(t, wd, cmd, false)
		if c := a.Verdict().Class; c != Unrecoverable {
			t.Errorf("%q classed %v, want unrecoverable (asks); effects %v", cmd, c, rel(wd, a))
		}
	}
	// A removal that certainly ran, with nothing in doubt after it, still restores.
	for _, cmd := range []string{"rm -d emptyd && mv a.txt emptyd", "rm -d emptyd && echo y > emptyd"} {
		a := analyze(t, wd, cmd, false)
		if c := a.Verdict().Class; c != RecoverableWithCapture {
			t.Errorf("%q classed %v, want recoverable-with-capture; effects %v", cmd, c, rel(wd, a))
		}
	}
}
