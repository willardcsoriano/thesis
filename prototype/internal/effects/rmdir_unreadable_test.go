package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// rmdir removes an empty folder whatever its mode, so one that cannot be read
// may be removed and cannot be shown empty: the line asks, rather than reading as
// a harmless one that listed nothing (#489). Folders that can be read, whatever
// their write permission, are listed as before.
func TestRmdirOfAFolderThatCannotBeReadAsks(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any folder")
	}
	dir := t.TempDir()
	for name, mode := range map[string]os.FileMode{"d000": 0o000, "d100": 0o100, "d300": 0o300, "d555": 0o555, "d500": 0o500} {
		p := filepath.Join(dir, name)
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(p, 0o755) })
	}
	for _, name := range []string{"d000", "d100", "d300"} {
		if a := analyze(t, dir, "rmdir "+name, true); len(a.Issues) == 0 {
			t.Errorf("rmdir %s: no issue, so it reads as safe: %v", name, rel(dir, a))
		}
	}
	for _, name := range []string{"d555", "d500"} {
		a := analyze(t, dir, "rmdir "+name, true)
		if len(a.Issues) != 0 {
			t.Errorf("rmdir %s asked: %+v", name, a.Issues)
		}
		found := false
		for _, e := range a.Effects {
			if e.Kind == Remove && filepath.Base(e.Path) == name {
				found = true
			}
		}
		if !found {
			t.Errorf("rmdir %s did not list its removal: %v", name, rel(dir, a))
		}
	}
}
