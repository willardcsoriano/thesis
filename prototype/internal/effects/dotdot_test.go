package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// The shell hands ".." to the kernel, which goes to the folder above where the
// part before it leads. After a symlink that is not the folder holding the link,
// so cleaning the text lists the effect in the wrong place (#399).
func TestDotDotAfterASymlinkIsResolvedPhysically(t *testing.T) {
	wd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wd, "sub", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub/deep", filepath.Join(wd, "lk2")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../..", filepath.Join(wd, "sub", "deep", "up")); err != nil {
		t.Fatal(err)
	}
	sc := &scope{wd: wd}
	for _, c := range []struct{ in, want string }{
		{"lk2/../out", "sub/out"},
		{"lk2/..", "sub"},
		{"lk2/../../out", "out"},
		{"./lk2/./../out", "sub/out"},
		{"lk2//../out", "sub/out"},
		{"sub/deep/../out", "sub/out"},
		{"lk2/deep/../out", "sub/deep/out"}, // the part that exists is resolved, the rest kept
		{"nothere/../out", "out"},           // a part that does not exist cannot be resolved
		{"sub/deep/up/../out", "../out"},    // up leads to wd, so .. is the folder above wd
		{"plain/out", "plain/out"},
		{"../" + filepath.Base(wd) + "/out", "out"},
	} {
		want := filepath.Join(wd, c.want)
		if got := absIn(sc, c.in); got != want {
			t.Errorf("absIn(%q) = %q, want %q", c.in, got, want)
		}
	}
	// A line without .. is cleaned exactly as before, and cd keeps the shell's
	// logical path, which is the text cleaned.
	if got := absIn(sc, "lk2/out"); got != filepath.Join(wd, "lk2", "out") {
		t.Errorf("a path with no .. changed: %q", got)
	}
	if got := absLogical(sc, "lk2/../out"); got != filepath.Join(wd, "out") {
		t.Errorf("absLogical(lk2/../out) = %q, want the text cleaned", got)
	}
}

// A command run after cd into a symlink starts in the folder the link leads to,
// so its ".." is that folder's parent, not the folder cd came from.
func TestDotDotAfterCdIntoASymlink(t *testing.T) {
	wd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wd, "sub", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub/deep", filepath.Join(wd, "lk2")); err != nil {
		t.Fatal(err)
	}
	a := analyze(t, wd, "cd lk2 && touch ../t.txt", true)
	got := rel(wd, a)
	want := "create sub/t.txt"
	for _, g := range got {
		if g == want {
			return
		}
	}
	t.Errorf("effects %v, want one %q", got, want)
}
