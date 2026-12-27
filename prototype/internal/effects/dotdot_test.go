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

// Once an earlier part of the line has created, removed or moved something, the
// disk no longer shows the tree the rest of the line runs in, so a ".." after a
// link may lead somewhere the analysis cannot read from it. Such a path is
// unresolved and the line asks; the same path on a line that changes nothing is
// still resolved against the disk (#399, review of #455).
func TestDotDotAfterALineChangedTheTreeIsUnresolved(t *testing.T) {
	wd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"sub/deep", "dir_a/sub"} {
		if err := os.MkdirAll(filepath.Join(wd, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]string{"lk2": "sub/deep", "d2": "dir_a"} {
		if err := os.Symlink(target, filepath.Join(wd, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"z.txt", "sub/z.txt", "dir_a/item.txt"} {
		if err := os.WriteFile(filepath.Join(wd, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, cmd := range []string{
		"rm lk2 && mkdir lk2 && rm lk2/../z.txt",
		"mv lk2 old && mkdir lk2 && echo new > lk2/../z.txt",
		"mv d2/item.txt d2/x && rm d2/sub/../x",
		"rm lk2 && mkdir -p lk2/x && rm lk2/x/../../z.txt",
		"cd lk2 && cp ../z.txt . && rm ../z.txt",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: class %v, want a question", cmd, v.Class)
		}
	}
	// A line that changes nothing before the path is resolved against the disk.
	a := analyze(t, wd, "rm lk2/../z.txt", false)
	if got := rel(wd, a); len(got) != 1 || got[0] != "remove sub/z.txt" {
		t.Errorf("rm lk2/../z.txt: effects %v, want remove sub/z.txt", got)
	}
}
