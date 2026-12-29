package undo

import (
	"path/filepath"
	"strings"
	"time"
)

// MoveWatch follows the one file a move names, by identity, so that undo can
// put it back wherever in the tree it went. The folder listings reach one level
// down, so a move deeper than that, or out of the folder, reads there as a file
// gone or a file made (#619).
type MoveWatch struct {
	dir, cmd, src string
	was           Seen
	cands         []string // the source's name inside the destination, then the destination
}

// WatchMove is taken before the command: src and dst are the two names a move
// in cmd was given, as full paths. It is nil when there is nothing at src.
func WatchMove(dir, cmd, src, dst string) *MoveWatch {
	was, ok := seenAt(src)
	if !ok {
		return nil
	}
	w := &MoveWatch{dir: dir, cmd: cmd, src: src, was: was}
	// A name the file already has there (a hard link) would read as a move that
	// never ran, and undo would rename that name away.
	for _, c := range []string{filepath.Join(dst, filepath.Base(src)), dst} {
		if now, ok := seenAt(c); !ok || !now.sameBirth(was) {
			w.cands = append(w.cands, c)
		}
	}
	return w
}

// moved is the move seen to have happened, read after the command. It is only
// read where the very same file is seen to be, so undo never removes something
// else it finds there.
func (w *MoveWatch) moved() (Move, bool) {
	if now, ok := seenAt(w.src); ok && now.sameBirth(w.was) {
		return Move{}, false
	}
	for _, c := range w.cands {
		now, ok := seenAt(c)
		if !ok || !now.sameBirth(w.was) {
			continue
		}
		from, errFrom := filepath.Rel(w.dir, w.src)
		to, errTo := filepath.Rel(w.dir, c)
		if errFrom != nil || errTo != nil {
			break
		}
		return Move{OldPath: from, NewPath: to, ID: &now.ID, NewExisted: true}, true
	}
	return Move{}, false
}

// Record returns e with the watched move in it, in place of what the listings
// made of the same files. Where the listings recorded this move and nothing else
// about those files, e is returned as it is. e may be nil; it stays so when
// nothing moved.
//
// An entry that resets a repository is returned as it is: undo runs the reset
// after the moves, so a file moved back first would be written over, along with
// any edit it holds.
func (w *MoveWatch) Record(e *Entry) *Entry {
	if w == nil || e != nil && len(e.GitResets()) > 0 {
		return e
	}
	m, ok := w.moved()
	if !ok {
		return e
	}
	if e == nil {
		e = &Entry{Timestamp: time.Now(), Command: w.cmd, Dir: w.dir}
	}
	under := func(p, root string) bool {
		return p == root || strings.HasPrefix(p, root+string(filepath.Separator))
	}
	out := *e
	out.Moves, out.Created, out.Unhandled = nil, nil, nil
	listed := false
	for _, o := range e.Moves {
		if o.OldPath == m.OldPath && o.NewPath == m.NewPath {
			listed = true
		}
		if !under(o.OldPath, m.OldPath) && !under(o.NewPath, m.NewPath) {
			out.Moves = append(out.Moves, o)
		}
	}
	out.Moves = append(out.Moves, m)
	for _, c := range e.Created {
		if !under(c, m.NewPath) {
			out.Created = append(out.Created, c)
		}
	}
	for _, u := range e.Unhandled {
		if !under(u, m.OldPath) && !under(u, m.NewPath) {
			out.Unhandled = append(out.Unhandled, u)
		}
	}
	// out holds the watched move where e may hold it too, so equal lengths
	// mean the move itself was all that was replaced.
	if listed && len(out.Moves) == len(e.Moves) && len(out.Created) == len(e.Created) && len(out.Unhandled) == len(e.Unhandled) {
		return e
	}
	return &out
}
