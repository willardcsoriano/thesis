package effects

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shell hands ".." to the kernel, which goes to the folder above where the
// part before it leads. After a symlink that is not the folder holding the link,
// so cleaning the text lists the effect in the wrong place: such a line asks
// (#399). A ".." that leads where the text says does not.
func TestDotDotPastASymlinkAsks(t *testing.T) {
	wd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"sub/deep", "dir_a"} {
		if err := os.MkdirAll(filepath.Join(wd, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]string{"lk2": "sub/deep", "near": "dir_a", "dangling": "nothere/x"} {
		if err := os.Symlink(target, filepath.Join(wd, name)); err != nil {
			t.Fatal(err)
		}
	}
	writeTar(t, filepath.Join(wd, "o.tar"), "f")
	for line, want := range map[string]bool{
		"tar --one-top-level=lk2/../dir -xf o.tar":     true,
		"tar --one-top-level=dir -xf o.tar":            false,
		"mkdir sub/new && git -C lk2/../new clean -fd": true, // -C is not on disk yet
		"rm lk2/../z.txt":                              true,
		"rm ./lk2/./..//z.txt":                         true,
		"rm sub/deep/../../lk2/../z.txt":               true,
		"rm " + wd + "/lk2/../z.txt":                   true,
		"echo x > lk2/../r.txt":                        true,
		"cd lk2 && touch ../t.txt":                     true,
		"cd -P lk2/.. && touch t.txt":                  true,
		"env -C lk2/.. touch t.txt":                    true,
		"touch dangling/../t.txt":                      true,
		"cd lk2 && git rm ../z.txt":                    true,
		"tar -cf o.tar --remove-files -C lk2 ../z.txt": true,

		"rm lk2/z.txt":                   false, // no ".."
		"touch near/../t.txt":            false, // the target is beside the link
		"touch sub/deep/../t.txt":        false, // real folders
		"touch nothere/../t.txt":         false, // cannot be resolved: the command fails there
		"cd lk2/.. && touch t.txt":       false, // cd moves on the logical path
		"cd lk2 && cd .. && touch t.txt": false,
		"git log HEAD~1..HEAD > log":     false,
		"git -C lk2/.. clean -fd":        false, // -C is resolved as the kernel does
	} {
		asked := false
		for _, is := range analyze(t, wd, line, true).Issues {
			asked = asked || strings.Contains(is.Reason, "goes back with `..` past a symlink")
		}
		if asked != want {
			t.Errorf("%q: asked for the `..` = %v, want %v", line, asked, want)
		}
	}
}

// The disk does not show a link the line itself took away or made, which is what
// a ".." after one would be resolved against: it asks, under git's -C too.
func TestDotDotPastALinkTheLineChangesAsks(t *testing.T) {
	wd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"sub/deep", "dir_a"} {
		if err := os.MkdirAll(filepath.Join(wd, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]string{"lk2": "sub/deep", "near": "dir_a"} {
		if err := os.Symlink(target, filepath.Join(wd, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, line := range []string{
		// The target is beside the link, so only the line's own removal shows.
		"rm near && touch near/../t.txt",
		"rm lk2 && mkdir lk2 && git -C lk2/.. clean -fd",
		"mv lk2 kept && git -C lk2/.. clean -fd",
		"ln -s sub/deep made && git -C made/.. clean -fd",
	} {
		asked := false
		for _, is := range analyze(t, wd, line, true).Issues {
			asked = asked || strings.Contains(is.Reason, "a link an earlier part of the line")
		}
		if !asked {
			t.Errorf("%q: did not ask about the link the line changes", line)
		}
	}
}

// writeTar writes an archive holding one empty file called name.
func writeTar(t *testing.T, path, name string) {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o644}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
