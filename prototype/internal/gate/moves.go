package gate

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"synapseos/internal/birthtime"
	"synapseos/internal/effects"
	"synapseos/internal/undo"
)

// carried is what a line has moved, at the path it is at now.
type carried struct {
	origin string // the path it had before the line ran
	// copied: a move may have copied it, so it is a new file, and saved holds
	// the paths it can be had again from, none for one the line made.
	copied bool
	saved  []string
}

// moves returns the renames the line is expected to make, and the paths to save
// first because mv may copy them: onto another filesystem it copies and then
// removes, and the file that arrives cannot be moved back (#632). What is moved
// below a folder the line makes is saved the same way.
func moves(dir string, efs []effects.Effect) (out []undo.Move, save []string) {
	at := map[string]carried{}
	// Each move records the identity of the file it moves, so undo moves back
	// only what actually moved. In a chain (mv a b; mv b c) the second move
	// carries the first one's file, so its identity is followed along.
	ids := map[string]undo.FileID{}
	made, madeFolders := map[string]bool{}, map[string]bool{}
	// filled are the folders the line puts something in.
	filled := map[string]bool{}
	// maybeLinks are paths the line makes that need not be folders: a move to
	// somewhere below one may go wherever a link there points.
	maybeLinks := map[string]bool{}
	for _, ef := range efs {
		if ef.Kind == effects.Create || ef.Kind == effects.Write {
			made[ef.Path] = true
			filled[filepath.Dir(ef.Path)] = true
			switch {
			case ef.Kind == effects.Create && ef.Dir:
				madeFolders[ef.Path] = true
			case ef.Kind == effects.Create:
				maybeLinks[ef.Path] = true
			}
			continue
		}
		if ef.Kind != effects.Remove || ef.MovedTo == "" {
			continue
		}
		src, dst := ef.Path, ef.MovedTo
		m := undo.Move{OldPath: rel(dir, src), NewPath: rel(dir, dst)}
		id, ok := ids[src]
		if !ok {
			id, ok = undo.IDOf(src)
		}
		if ok {
			m.ID = &id
			ids[dst] = id
		}
		there, derr := os.Lstat(dst)
		m.NewExisted = derr == nil

		root, under := take(at, src)
		if m.ID != nil {
			m.Born = birthtime.Of(root.origin)
		}
		// A folder the line is to make may not get made: the command that makes it
		// can be refused for a reason nothing here models (an option value, a
		// redirect, a wrapper). A move "into" it then renames the file to that name,
		// and the next move or copy there writes over it. So what goes below such a
		// folder is saved first, as what a move may copy is.
		intoMade := below(madeFolders, filepath.Dir(dst))
		if root.copied || undo.MayCopy(root.origin, dst) || below(maybeLinks, filepath.Dir(dst)) || intoMade {
			if !root.copied {
				switch {
				case exists(root.origin):
					root.copied, root.saved = true, []string{root.origin}
				// Below a folder the line makes, but not below a link it
				// makes: what is reached through one was there before.
				case made[root.origin] || below(madeFolders, root.origin):
					root.copied = true
				}
				// Otherwise it is reached by a path that does not exist yet,
				// such as through a link the line makes: nothing can be saved.
			}
			if root.copied {
				all := slices.Clone(root.saved)
				for _, p := range sortedKeys(under) {
					c := under[p]
					if !c.copied && exists(c.origin) {
						c.copied, c.saved = true, []string{c.origin}
						under[p] = c
					}
					all = append(all, c.saved...)
				}
				m.Copy = &undo.MoveCopy{Saved: all}
				save = append(save, all...)
				// Not one the line has put something in by then: mv does
				// not replace that, and it is not the copy's to remove.
				if derr == nil && there.IsDir() && emptyDir(dst) && !filled[dst] {
					mode := there.Mode()
					m.Copy.EmptyDir = &mode
				}
			}
		}
		filled[filepath.Dir(dst)] = true
		at[dst] = root
		for p, c := range under {
			at[dst+strings.TrimPrefix(p, src)] = c
		}
		out = append(out, m)
	}
	slices.Sort(save)
	return out, slices.Compact(save)
}

// keepCopied is how what mv copies is saved. mv removes the original after
// copying it, so a hard link holds it at no cost, unless the line changes a
// file's bytes or mode: the link would follow a change made before the move,
// under whatever name, so then a copy of its own is made.
//
// A copy is made as well when the line puts a new file below a folder it makes,
// other than by a move. Where that folder did not get made, a move has renamed a
// file to its name, and `cp b new` then writes into that file, link and all.
func keepCopied(efs []effects.Effect) func([]string) ([]undo.TrashedItem, []error) {
	moved, madeFolders := map[string]bool{}, map[string]bool{}
	for _, ef := range efs {
		if ef.Kind == effects.Remove && ef.MovedTo != "" {
			moved[ef.MovedTo] = true
		}
	}
	for _, ef := range efs {
		switch {
		case ef.Kind == effects.Write || ef.Kind == effects.Meta:
			return undo.TrashCopy
		case ef.Kind == effects.Create && ef.Dir:
			madeFolders[ef.Path] = true
		case ef.Kind == effects.Create && !moved[ef.Path] && below(madeFolders, filepath.Dir(ef.Path)):
			return undo.TrashCopy
		}
	}
	return undo.TrashPreserve
}

// take removes from at what a move of src carries: src itself, and what was
// moved to somewhere inside it.
func take(at map[string]carried, src string) (root carried, under map[string]carried) {
	root, ok := at[src]
	if !ok {
		root = carried{origin: src}
		for d := filepath.Dir(src); d != filepath.Dir(d); d = filepath.Dir(d) {
			if c, ok := at[d]; ok {
				root = c
				root.origin = c.origin + strings.TrimPrefix(src, d)
				break
			}
		}
	}
	delete(at, src)
	under = map[string]carried{}
	for p, c := range at {
		if strings.HasPrefix(p, src+"/") {
			under[p] = c
			delete(at, p)
		}
	}
	return root, under
}

// below reports that p, or a folder above it, is in set.
func below(set map[string]bool, p string) bool {
	for {
		if set[p] {
			return true
		}
		up := filepath.Dir(p)
		if up == p {
			return false
		}
		p = up
	}
}

func sortedKeys(m map[string]carried) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func emptyDir(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = f.Readdirnames(1)
	return err == io.EOF
}
