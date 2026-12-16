// Package treesnap records a directory tree byte for byte, so a check can
// tell whether anything under it changed: a file's contents or mode, a
// directory's mode, a symlink's target, or a path added or removed. A path
// that vanishes while the tree is being read is left out, as if it had never
// been listed, so Diff names it as removed if an earlier snapshot has it.
package treesnap

import (
	"crypto/sha256"
	"errors"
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
	return take(root, func(string, string) {})
}

// take is Take with a hook for tests, called where a path can vanish: at
// "listed", before its lstat, and at "statted", before its content is read.
func take(root string, at func(step, rel string)) (Snapshot, error) {
	s := Snapshot{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if p == root {
			return err // a missing root is an error, never an empty snapshot
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return relErr
		}
		// gone drops p. SkipDir only for a directory: on a file it would
		// skip the rest of the file's directory.
		gone := func(err error) error {
			if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			delete(s, rel)
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if err != nil { // a directory that could not be listed
			return gone(err)
		}
		at("listed", rel)
		info, err := d.Info()
		if err != nil {
			return gone(err)
		}
		at("statted", rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			t, err := os.Readlink(p)
			if err != nil {
				return gone(err)
			}
			s[rel] = "symlink " + t
		case d.IsDir():
			s[rel] = fmt.Sprintf("dir %v", info.Mode())
		case d.Type().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return gone(err)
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
