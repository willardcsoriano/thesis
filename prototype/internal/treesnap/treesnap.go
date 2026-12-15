// Package treesnap records a directory tree byte for byte, so a check can
// tell whether anything under it changed: a file's contents or mode, a
// directory's mode, a symlink's target, or a path added or removed.
package treesnap

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// Snapshot maps each path under root, relative to it, to its type, mode and
// content hash (a symlink's to its target; a symlink is not followed).
type Snapshot map[string]string

// Take records every path under root, root itself excluded.
func Take(root string) (Snapshot, error) {
	s := Snapshot{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			t, err := os.Readlink(p)
			if err != nil {
				return err
			}
			s[rel] = "symlink " + t
		case d.IsDir():
			s[rel] = fmt.Sprintf("dir %v", info.Mode())
		case d.Type().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			s[rel] = fmt.Sprintf("file %v %x", info.Mode(), sha256.Sum256(b))
		default:
			s[rel] = fmt.Sprintf("other %v", info.Mode())
		}
		return nil
	})
	return s, err
}

// Diff names, sorted, each path added, removed or changed from before to after.
func Diff(before, after Snapshot) []string {
	var out []string
	for p, b := range before {
		a, ok := after[p]
		switch {
		case !ok:
			out = append(out, "removed "+p)
		case a != b:
			out = append(out, "changed "+p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, "added "+p)
		}
	}
	sort.Strings(out)
	return out
}
