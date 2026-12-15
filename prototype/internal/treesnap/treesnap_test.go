package treesnap

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Each change to a tree, made for real on disk, is named by Diff; an
// untouched tree, and a file rewritten with the same bytes, show nothing.
func TestDiffNamesEveryKindOfChange(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(root string) error
		want   []string
	}{
		{"nothing", func(string) error { return nil }, nil},
		{"same bytes rewritten", func(r string) error { return os.WriteFile(filepath.Join(r, "d", "f"), []byte("f\n"), 0o644) }, nil},
		{"contents", func(r string) error { return os.WriteFile(filepath.Join(r, "d", "f"), []byte("g\n"), 0o644) }, []string{"changed d/f"}},
		{"file mode", func(r string) error { return os.Chmod(filepath.Join(r, "d", "f"), 0o755) }, []string{"changed d/f"}},
		{"dir mode", func(r string) error { return os.Chmod(filepath.Join(r, "d"), 0o700) }, []string{"changed d"}},
		{"symlink target", func(r string) error {
			l := filepath.Join(r, "l")
			if err := os.Remove(l); err != nil {
				return err
			}
			return os.Symlink("elsewhere", l)
		}, []string{"changed l"}},
		{"removed", func(r string) error { return os.Remove(filepath.Join(r, "d", "f")) }, []string{"removed d/f"}},
		{"added dir", func(r string) error { return os.Mkdir(filepath.Join(r, "e"), 0o755) }, []string{"added e"}},
		{"empty dir removed", func(r string) error { return os.Remove(filepath.Join(r, "empty")) }, []string{"removed empty"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "d"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(root, "empty"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "d", "f"), []byte("f\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("d/f", filepath.Join(root, "l")); err != nil {
				t.Fatal(err)
			}
			before, err := Take(root)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.change(root); err != nil {
				t.Fatal(err)
			}
			after, err := Take(root)
			if err != nil {
				t.Fatal(err)
			}
			if got := Diff(before, after); !slices.Equal(got, c.want) {
				t.Errorf("Diff = %q, want %q", got, c.want)
			}
		})
	}
}

func TestTakeFailsOnAMissingRoot(t *testing.T) {
	if _, err := Take(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("Take of a missing root succeeded, so a check could compare two empty snapshots")
	}
}
