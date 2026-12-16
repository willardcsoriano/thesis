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

// A path that goes while the tree is being read (git's maintenance.lock) is
// left out, not an error, whichever read finds it gone; the paths beside it
// are still recorded, and Diff against an earlier snapshot names it removed.
func TestAPathThatVanishesMidWalkIsGone(t *testing.T) {
	for _, c := range []struct {
		name, step, path string
		want             []string
	}{
		{"file before lstat", "listed", "d/f", []string{"removed d/f"}},
		{"file before read", "statted", "d/f", []string{"removed d/f"}},
		{"symlink before lstat", "listed", "d/l", []string{"removed d/l"}},
		{"symlink before readlink", "statted", "d/l", []string{"removed d/l"}},
		{"dir before lstat", "listed", "d", []string{"removed d", "removed d/f", "removed d/l", "removed d/z"}},
		{"dir before listing", "statted", "d", []string{"removed d", "removed d/f", "removed d/l", "removed d/z"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, "d"), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, f := range []string{"d/f", "d/z", "z"} {
				if err := os.WriteFile(filepath.Join(root, f), []byte("x\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink("f", filepath.Join(root, "d", "l")); err != nil {
				t.Fatal(err)
			}
			before, err := Take(root)
			if err != nil {
				t.Fatal(err)
			}
			removed := false
			after, err := take(root, func(step, rel string) {
				if step == c.step && rel == c.path {
					removed = true
					if err := os.RemoveAll(filepath.Join(root, c.path)); err != nil {
						t.Fatal(err)
					}
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			if !removed {
				t.Fatalf("the walk never reached %s at %q", c.path, c.step)
			}
			if got := Diff(before, after); !slices.Equal(got, c.want) {
				t.Errorf("Diff = %q, want %q", got, c.want)
			}
		})
	}
}
