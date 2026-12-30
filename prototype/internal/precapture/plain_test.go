package precapture

import (
	"os"
	"path/filepath"
	"testing"
)

// #612: with the analysis off, Known says a line is a plain shape the off
// mode saves completely. Anything else asks, with the warning.
func TestKnownPlainShapes(t *testing.T) {
	wd := t.TempDir()
	for name, content := range map[string]string{"a": "a\n", "important": "keep\n", "b2": "b\n", "sub/a": "s\n"} {
		p := filepath.Join(wd, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A destination folder that is a filesystem of its own is compared as
	// itself, not as its parent. Known only looks; nothing is run.
	if !Known("mv none /proc", "/proc") {
		t.Error("a move within one filesystem was not read as one")
	}
	for line, want := range map[string]bool{
		"truncate -s0 important":         true,
		"sed -i d a":                     true,
		"rm a":                           true,
		"echo new > important":           true,
		"echo new | tee important":       true,
		"ls -la":                         true,
		"ls -la | tee important":         false, // the classifier reads ls's -a as tee's (#595),
		"tee -a important":               true,
		"sed -Ei d important":            false, // the classifier misses -Ei (#596),
		"sed -n p a":                     true,
		"sed -E d important":             true,
		"mv b2 new":                      true,
		"mkdir x && mv b2 x":             true,
		"mv b2 new/deeper/name":          true,
		"mv b2 /proc/x":                  false, // another filesystem: undo cannot move it back (#619),
		"mv b2 /proc":                    false,
		"mv /proc/version copy":          false,
		"truncate -s0 a important":       false,
		"sed -i d a important":           false,
		"sed -ri d important":            false,
		"gawk -i inplace '{}' important": false,
		"sed -e 'd;p' -i a":              false,
		"sed -i s/a/\\'/ a":              false,
		"truncate -s0 a \\\"":            false,
		"sed -i d a && mv b2 sub":        false,
		"truncate -s0 a && mv b2 sub":    false,
		"python3 -c 'pass'":              false,
		"frobnicate":                     false,
		"unlink b2":                      false,
		"find . -name b2 '-delete'":      false,
		"find . -name b2 -dele''te":      false,
		"find . -name b2 -print":         true,
		"sort b2 --out=a":                false,
		"sort b2 --o=a":                  false,
		"sort -r b2":                     true,
		"git log '--output=a'":           false,
		"git log --oneline":              true,
		"echo x 1<> a":                   false,
		"echo $(frobnicate)":             false,
	} {
		if got := Known(line, wd); got != want {
			t.Errorf("Known(%q) = %v, want %v", line, got, want)
		}
	}
	if Known("rm a", "") {
		t.Error("Known with no folder must be false")
	}
}

// A ".." after a symlink climbs from the link's target, not from where joining
// the text puts it, so a line naming a file that way is not known. One with no
// symlink on the way is read as before.
func TestKnownDotDotThroughASymlink(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wd := filepath.Join(root, "w")
	for _, name := range []string{"a", "b", "x", "real/x", "sub/s"} {
		p := filepath.Join(wd, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(wd, "real", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real/sub", filepath.Join(wd, "link")); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]bool{
		"mv a link/../x":            false,
		"mv a ./link/../x":          false,
		"mv a " + wd + "/link/../x": false,
		"mv -f a link/../x":         false,
		"mv a link/..":              false,
		"mv a 'link/..'/x":          false,
		"mv link/../x b":            false,
		"cp a link/../x":            false,
		"cp -f a link/../x":         false,
		"cp a link/..":              false,
		"cp link/../x b":            false,
		"ln -f a link/../x":         false,
		"ln -sf a link/../x":        false,
		"echo n > link/../x":        false,
		"truncate -s0 link/../x":    false,
		"echo n | tee link/../x":    false,
		"sed -i d link/../x":        false,
		"dd if=a of=link/../x":      false,
		"rm link/../x":              false,
		"rm -r link/..":             false,
		"echo $(cp a link/../x)":    false,
		"cp a gone/../x":            false, // cannot be looked up
		"cd sub && rm ../a":         false, // looked up from the wrong folder
		"ln -s real y && rm y/../a": false,
		"mv a ../moved":             true,
		"mv a sub/../c":             true,
		"cp a ../copy":              true,
		"cp ../w/a b":               true,
		"ln -s ../a sub/l":          true,
		"echo n > sub/../a":         true,
		"rm sub/../a":               true,
		"rm ../w/a":                 true,
		"cp a x..y":                 true,
		"mv a ..new":                true,
		"cp a link/new":             true, // a symlink with no ".." is as before
	} {
		if got := Known(line, wd); got != want {
			t.Errorf("Known(%q) = %v, want %v", line, got, want)
		}
	}
	// A starting folder named through a symlink: ".." climbs from the folder
	// itself, not from the link's name.
	if err := os.Symlink("w/real", filepath.Join(root, "r")); err != nil {
		t.Fatal(err)
	}
	if Known("cp "+filepath.Join(wd, "a")+" ../x", filepath.Join(root, "r")) {
		t.Error(`a ".." out of a starting folder reached by a symlink was taken as read`)
	}
}
