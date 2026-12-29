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
