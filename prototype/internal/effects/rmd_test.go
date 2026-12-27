package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// rm -d removes an empty folder; the analysis recorded nothing for it (#505). It
// records the removal of an empty one, in every spelling of the option, and asks
// when the folder holds something or cannot be read.
func TestRmDirOfAnEmptyFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any folder")
	}
	dir := t.TempDir()
	for _, d := range []string{"empty", "full", "d000"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "full", "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "d000"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(dir, "d000"), 0o755) })

	removed := func(line string) (bool, int) {
		a := analyze(t, dir, line, true)
		for _, e := range a.Effects {
			if e.Kind == Remove && filepath.Base(e.Path) == lastWord(line) {
				return true, len(a.Issues)
			}
		}
		return false, len(a.Issues)
	}
	for _, line := range []string{"rm -d empty", "rm --dir empty", "rm --di empty", "rm --d empty", "rm -fd empty", "rm -df empty", "rm -rd empty", "rm -d -- empty"} {
		if ok, n := removed(line); !ok || n != 0 {
			t.Errorf("%s: removal listed %v, issues %d", line, ok, n)
		}
	}
	// Without the option rm leaves a folder alone, as before.
	if ok, n := removed("rm empty"); ok || n != 0 {
		t.Errorf("rm empty: removal listed %v, issues %d", ok, n)
	}
	for _, line := range []string{"rm -d full", "rm --dir full", "rm -fd full", "rm -d d000", "rm --dir d000", "rm full/f && rm -d full", "mkdir made && rm -d made"} {
		if _, n := removed(line); n == 0 {
			t.Errorf("%s: no issue, so it reads as safe", line)
		}
	}
	// A file is removed as before, with or without -d.
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"rm file", "rm -d file"} {
		if ok, n := removed(line); !ok || n != 0 {
			t.Errorf("%s: removal listed %v, issues %d", line, ok, n)
		}
	}
}

func lastWord(s string) string {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == ' ' {
			return s[i+1:]
		}
	}
	return s
}
