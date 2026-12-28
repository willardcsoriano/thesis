package main

import (
	"os"
	"path/filepath"
	"strings"

	"synapseos/internal/undo"
)

// backedUpPaths are the paths one line's content backups are saved from, as
// named and as they resolve.
func backedUpPaths(backups []undo.ContentBackup) []string {
	var paths []string
	for _, b := range backups {
		for _, p := range []string{b.Path, b.LinkTarget} {
			if p == "" {
				continue
			}
			paths = append(paths, filepath.Clean(p))
			if real, err := filepath.EvalSymlinks(p); err == nil {
				paths = append(paths, real)
			}
		}
	}
	return paths
}

// keptLayoutMoves are what a line whose in-place edit comes after another
// command (sed -n p a; sed -i d a && mv b2 sub) keeps of the moves in the
// folder's listings. Such a line is saved by content only since #589; before
// that nothing was saved and the moves were recorded, and undo put them back.
// A move is kept only where undo can reverse it without a loss: not one of a
// file the line also saved by content (undo would put the old bytes over what
// the move carried), not one into or out of a folder that is a link now (undo
// would follow it out of the folder). What the line created is not removed: a
// name made or taken over by a later part of the line may hold a moved file's
// data. A move is also kept only where the file at the new name is the one that
// was at the old name, by identity.
func keptLayoutMoves(wd string, moves []undo.Move, beforeIDs, afterIDs map[string]undo.Seen, backedUp []string) []undo.Move {
	roots := []string{filepath.Clean(wd)}
	if real, err := filepath.EvalSymlinks(wd); err == nil && real != roots[0] {
		roots = append(roots, real)
	}
	holdsBackedUp := func(rel string) bool {
		for _, root := range roots {
			abs := filepath.Join(root, rel)
			for _, b := range backedUp {
				if b == abs || strings.HasPrefix(b, abs+string(filepath.Separator)) {
					return true
				}
			}
		}
		return false
	}
	// A folder the move came from or went into that is a link now, or is not a
	// folder, is not the one the move was seen in.
	inRealFolder := func(rel string) bool {
		parent := filepath.Dir(rel)
		if parent == "." {
			return true
		}
		fi, err := os.Lstat(filepath.Join(wd, parent))
		if os.IsNotExist(err) {
			return true
		}
		return err == nil && fi.Mode().IsDir()
	}
	var kept []undo.Move
	for _, m := range moves {
		was, ok1 := beforeIDs[m.OldPath]
		now, ok2 := afterIDs[m.NewPath]
		if !ok1 || !ok2 || was.ID != now.ID {
			continue
		}
		if holdsBackedUp(m.OldPath) || holdsBackedUp(m.NewPath) {
			continue
		}
		if !inRealFolder(m.OldPath) || !inRealFolder(m.NewPath) {
			continue
		}
		kept = append(kept, m)
	}
	return kept
}
