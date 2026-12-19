package undo

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// relinkUntouched replaces each saved copy of a file that is still in place and
// unchanged with a hardlink to it. A copy is needed only for what a line wrote
// into: kept for a file the line never touched (a removal that did not run),
// it would put the old content over an edit made later. The hardlink follows
// such an edit, and still holds the file if something removes it afterwards.
// Whatever cannot be compared or linked keeps its copy.
func relinkUntouched(items []TrashedItem) {
	for _, item := range items {
		_ = filepath.WalkDir(item.TrashPath, func(saved string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(item.TrashPath, saved)
			if err != nil {
				return nil
			}
			relink(filepath.Join(item.OriginalPath, rel), saved)
			return nil
		})
	}
}

func relink(original, saved string) {
	o, err := os.Lstat(original)
	if err != nil || !o.Mode().IsRegular() {
		return
	}
	s, err := os.Lstat(saved)
	if err != nil || os.SameFile(o, s) || o.Mode() != s.Mode() || o.Size() != s.Size() || !sameContent(original, saved) {
		return
	}
	next := saved + ".link"
	if os.Link(original, next) != nil {
		return
	}
	if os.Rename(next, saved) != nil {
		_ = os.Remove(next)
	}
}

func sameContent(a, b string) bool {
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer fb.Close()
	ba, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		na, ea := io.ReadFull(fa, ba)
		nb, eb := io.ReadFull(fb, bb)
		if !bytes.Equal(ba[:na], bb[:nb]) {
			return false
		}
		if ea == io.EOF || ea == io.ErrUnexpectedEOF {
			return eb == io.EOF || eb == io.ErrUnexpectedEOF
		}
		if ea != nil || eb != nil {
			return false
		}
	}
}
