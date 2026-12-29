package undo

import (
	"os"
	"path/filepath"
	"testing"
)

// #632: a move to another filesystem copies, and undoing it removes what
// arrived. These tests are the undo side alone: what arrived is removed only
// when the original it was copied from can be had again.

// copiedAway does to dir/name what mv does across filesystems, after saving it
// as the gate does: the original is removed and a new file holds its bytes at
// dir/to. The saved link keeps the original's inode in use, so the new file is
// never given its number.
func copiedAway(t *testing.T, dir, name, to string) (Move, []TrashedItem) {
	t.Helper()
	from := filepath.Join(dir, name)
	m := Move{OldPath: name, NewPath: to, ID: mustID(t, from), Copy: &MoveCopy{Saved: []string{from}}}
	items, errs := TrashPreserve([]string{from})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	body := read(t, from)
	if err := os.Remove(from); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, to), body, 0o644)
	return m, items
}

// held returns the identity of a file that stays in use for the whole test, so
// no file the test makes is given it.
func held(t *testing.T) *FileID {
	t.Helper()
	p := filepath.Join(t.TempDir(), "held")
	write(t, p, "held", 0o644)
	return mustID(t, p)
}

func gone(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); err == nil {
		t.Errorf("%s is still there", p)
	}
}

func TestCopiedMoveComesBackFromTheTrash(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a"), "A", 0o644)
	m, items := copiedAway(t, dir, "a", "out/a")
	if errs := Apply(Entry{Dir: dir, Moves: []Move{m}, Trashed: items}); len(errs) > 0 {
		t.Fatal(errs)
	}
	if got := read(t, filepath.Join(dir, "a")); got != "A" {
		t.Errorf("a = %q after undo", got)
	}
	gone(t, filepath.Join(dir, "out/a"))
}

// What arrived may be the only copy left, so it stays, and undo says so.
func TestCopiedMoveIsLeftWhenItsOriginalCannotBeHadAgain(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, dir string, items []TrashedItem) []TrashedItem{
		"the saved copy is gone": func(t *testing.T, _ string, items []TrashedItem) []TrashedItem {
			if err := os.RemoveAll(items[0].TrashPath); err != nil {
				t.Fatal(err)
			}
			return items
		},
		"the saved copy lacks a part": func(_ *testing.T, _ string, items []TrashedItem) []TrashedItem {
			items[0].Partial = true
			return items
		},
		"nothing was saved": func(*testing.T, string, []TrashedItem) []TrashedItem {
			return nil
		},
		"only another file was saved": func(t *testing.T, dir string, _ []TrashedItem) []TrashedItem {
			other, errs := TrashPreserve([]string{filepath.Join(dir, "b")})
			if len(errs) > 0 {
				t.Fatal(errs)
			}
			return other
		},
		"a file lies beside another file's saved copy": func(t *testing.T, dir string, items []TrashedItem) []TrashedItem {
			// b's saved copy is a file, not a folder that could hold a's.
			if err := os.RemoveAll(items[0].TrashPath); err != nil {
				t.Fatal(err)
			}
			other, errs := TrashPreserve([]string{filepath.Join(dir, "b")})
			if len(errs) > 0 {
				t.Fatal(errs)
			}
			write(t, filepath.Join(filepath.Dir(other[0].TrashPath), "a"), "not it", 0o644)
			return other
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, filepath.Join(dir, "a"), "A", 0o644)
			write(t, filepath.Join(dir, "b"), "B", 0o644)
			m, items := copiedAway(t, dir, "a", "out/a")
			items = spoil(t, dir, items)
			errs := Apply(Entry{Dir: dir, Moves: []Move{m}, Trashed: items})
			if got := read(t, filepath.Join(dir, "out/a")); got != "A" {
				t.Fatalf("out/a = %q after undo", got)
			}
			if len(errs) == 0 {
				t.Error("undo left out/a where the line put it and reported nothing")
			}
		})
	}
}

// mv puts a folder in place of an empty one, which no capture holds: undo
// makes it again, with the mode it had.
func TestCopiedFolderGivesBackTheEmptyFolderItReplaced(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "d/f"), "F", 0o644)
	there := filepath.Join(dir, "out/d")
	if err := os.MkdirAll(there, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(there, os.ModeSticky|0o777); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(there)
	if err != nil {
		t.Fatal(err)
	}
	mode := before.Mode()

	from := filepath.Join(dir, "d")
	m := Move{OldPath: "d", NewPath: "out/d", ID: mustID(t, from), NewExisted: true,
		Copy: &MoveCopy{Saved: []string{from}, EmptyDir: &mode}}
	items, errs := TrashPreserve([]string{from})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if err := os.Remove(there); err != nil {
		t.Fatal(err)
	}
	// mv copies before it removes, so what arrives never has the number of
	// the folder it was copied from.
	write(t, filepath.Join(there, "f"), "F", 0o644)
	if err := os.RemoveAll(from); err != nil {
		t.Fatal(err)
	}

	if errs := Apply(Entry{Dir: dir, Moves: []Move{m}, Trashed: items}); len(errs) > 0 {
		t.Fatal(errs)
	}
	if got := read(t, filepath.Join(dir, "d/f")); got != "F" {
		t.Errorf("d/f = %q after undo", got)
	}
	after, err := os.Lstat(there)
	if err != nil {
		t.Fatalf("the empty folder did not come back: %v", err)
	}
	if after.Mode() != mode {
		t.Errorf("out/d has mode %v after undo, had %v", after.Mode(), mode)
	}
	if names, err := os.ReadDir(there); err != nil || len(names) != 0 {
		t.Errorf("out/d holds %v after undo (%v), was empty", names, err)
	}
}

// ext4 gives a removed folder's number to the next file made, so a line that
// moves a folder away and writes a file of its name can leave that file with
// the number the entry knows the folder by. Only the birth time tells them
// apart. Here the entry is given the number outright, so that this holds on a
// filesystem that does not reuse one.
func TestAFileMadeSinceUnderARecordedNumberIsKept(t *testing.T) {
	claims := map[string]func(e *Entry, id FileID, born int64){
		"of a renamed folder": func(e *Entry, id FileID, born int64) {
			e.Moves = []Move{{OldPath: "d", NewPath: "e", ID: &id, Born: born}}
		},
		"of a copied folder": func(e *Entry, id FileID, born int64) {
			e.Moves = []Move{{OldPath: "d", NewPath: "out/d", ID: &id, Born: born,
				Copy: &MoveCopy{Saved: []string{filepath.Join(e.Dir, "d")}}}}
		},
		"of a folder at a path the line makes": func(e *Entry, id FileID, born int64) {
			e.Created = []string{"d"}
			e.Preexisting = map[string]FileID{"d": id}
			e.PreexistingBorn = map[string]int64{"d": born}
		},
	}
	for name, claim := range claims {
		for _, since := range []bool{true, false} {
			which := name + ", the folder itself"
			if since {
				which = name + ", a file made since"
			}
			t.Run(which, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				e := Entry{Dir: t.TempDir()}
				d := filepath.Join(e.Dir, "d")
				write(t, filepath.Join(d, "f"), "F", 0o644)
				items, errs := TrashPreserve([]string{d})
				if len(errs) > 0 {
					t.Fatal(errs)
				}
				e.Trashed = items
				if since {
					if err := os.RemoveAll(d); err != nil {
						t.Fatal(err)
					}
					write(t, d, "made since", 0o644)
				}
				born := birthTime(d)
				if born == 0 {
					t.Skip("the filesystem records no birth time")
				}
				if since {
					born--
				}
				claim(&e, *mustID(t, d), born)

				res := ApplySafely(e)
				if res.Aborted || len(res.Errs) > 0 {
					t.Fatalf("aborted=%v errs=%v", res.Aborted, res.Errs)
				}
				if got := read(t, filepath.Join(d, "f")); got != "F" {
					t.Errorf("d/f = %q after undo", got)
				}
				if !since {
					if len(res.Kept) > 0 {
						t.Errorf("the folder was not left where it is: %+v", res.Kept)
					}
					return
				}
				for _, k := range res.Kept {
					if k.Path == d && read(t, k.TrashPath) == "made since" {
						return
					}
				}
				t.Errorf("what was written at d was not kept: %+v", res.Kept)
			})
		}
	}
}

// Two folders cross: d1 goes to another filesystem while d2 comes from it. mv
// removes d1 before it makes d2, which can then be given d1's number. d2 is
// still a copy, not d1, and must not be renamed onto d1's path, where restoring
// d1 would leave d2's files under d1's names (#632). The entry is given the
// number outright, so that this holds on a filesystem that does not reuse one.
func TestFoldersCrossingUnderOneNumberComeBack(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	d1, d2 := filepath.Join(dir, "d1"), filepath.Join(dir, "d2")
	there1, there2 := filepath.Join(dir, "out/d1"), filepath.Join(dir, "out/d2")
	write(t, filepath.Join(d1, "f"), "one", 0o644)
	write(t, filepath.Join(there2, "f"), "two", 0o644)
	items, errs := TrashPreserve([]string{d1, there2})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for _, p := range []string{d1, there2} {
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(there1, "f"), "one", 0o644)
	write(t, filepath.Join(d2, "f"), "two", 0o644)
	born := birthTime(d2)
	if born == 0 {
		t.Skip("the filesystem records no birth time")
	}
	e := Entry{Dir: dir, Trashed: items, Moves: []Move{
		{OldPath: "d1", NewPath: "out/d1", ID: mustID(t, d2), Born: born - 1,
			Copy: &MoveCopy{Saved: []string{d1}}},
		{OldPath: "out/d2", NewPath: "d2", ID: held(t),
			Copy: &MoveCopy{Saved: []string{there2}}},
	}}

	res := ApplySafely(e)
	if res.Aborted || len(res.Errs) > 0 {
		t.Fatalf("aborted=%v errs=%v", res.Aborted, res.Errs)
	}
	if got := read(t, filepath.Join(d1, "f")); got != "one" {
		t.Errorf("d1/f = %q after undo", got)
	}
	if got := read(t, filepath.Join(there2, "f")); got != "two" {
		t.Errorf("out/d2/f = %q after undo", got)
	}
	gone(t, d2)
	gone(t, there1)
}

// A renamed file can be removed and another made at its new name under the
// same number (mv a c, then rm c and a new c). That one is not moved back as
// if it were the original, and undo says so (#632).
func TestALaterFileAtTheDestinationIsNotMovedBack(t *testing.T) {
	for _, since := range []bool{true, false} {
		which := "the file itself"
		if since {
			which = "a file made since"
		}
		t.Run(which, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir := t.TempDir()
			a, c := filepath.Join(dir, "a"), filepath.Join(dir, "c")
			write(t, c, "C", 0o644)
			born := birthTime(c)
			if born == 0 {
				t.Skip("the filesystem records no birth time")
			}
			if since {
				born--
			}
			e := Entry{Dir: dir, Moves: []Move{{OldPath: "a", NewPath: "c", ID: mustID(t, c), Born: born}}}

			res := ApplySafely(e)
			if res.Aborted {
				t.Fatalf("aborted: %v", res.Errs)
			}
			if !since {
				if got := read(t, a); got != "C" || len(res.Errs) > 0 {
					t.Errorf("a = %q after undo, errs %v", got, res.Errs)
				}
				gone(t, c)
				return
			}
			gone(t, a)
			if got := read(t, c); got != "C" {
				t.Errorf("c = %q after undo", got)
			}
			if len(res.Errs) == 0 {
				t.Error("undo did not move a back and reported nothing")
			}
		})
	}
}

// A file the move replaced comes back from its own capture. Where there is
// none, what stands there is not removed for nothing to take its place.
func TestCopiedMoveOverAFileLeavesItWithoutACapture(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a"), "A", 0o644)
	m, items := copiedAway(t, dir, "a", "out/a")
	m.NewExisted = true
	Apply(Entry{Dir: dir, Moves: []Move{m}, Trashed: items})
	if got := read(t, filepath.Join(dir, "out/a")); got != "A" {
		t.Errorf("out/a = %q after undo", got)
	}
	if got := read(t, filepath.Join(dir, "a")); got != "A" {
		t.Errorf("a = %q after undo", got)
	}
}

// A move that copied without being foreseen: the file at the destination is
// not the one that was moved, and nothing was saved of that one.
func TestUnforeseenCopyIsLeft(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "out/a"), "A", 0o644)
	e := Entry{Dir: dir, Moves: []Move{{OldPath: "a", NewPath: "out/a", ID: held(t)}}}
	errs := Apply(e)
	if got := read(t, filepath.Join(dir, "out/a")); got != "A" {
		t.Fatalf("out/a = %q after undo", got)
	}
	if len(errs) == 0 {
		t.Error("undo left out/a where the line put it and reported nothing")
	}
}

// Where the moved file started as one the line made, nothing is owed, and what
// stands at the destination goes as before.
func TestStrangerAtTheDestinationOfAMadeFileIsRemoved(t *testing.T) {
	for name, e := range map[string]Entry{
		"made, then moved": {
			Moves:   []Move{{OldPath: "new", NewPath: "out/x", ID: held(t)}},
			Created: []string{"new"},
		},
		"made, renamed, then moved": {
			Moves:   []Move{{OldPath: "new", NewPath: "mid"}, {OldPath: "mid", NewPath: "out/x", ID: held(t)}},
			Created: []string{"new"},
		},
		"made inside a folder the line made": {
			Moves:   []Move{{OldPath: "made/new", NewPath: "out/x", ID: held(t)}},
			Created: []string{"made"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			e.Dir = t.TempDir()
			write(t, filepath.Join(e.Dir, "out/x"), "X", 0o644)
			if err := os.Mkdir(filepath.Join(e.Dir, "made"), 0o755); err != nil {
				t.Fatal(err)
			}
			Apply(e)
			gone(t, filepath.Join(e.Dir, "out/x"))
		})
	}
}

// What is reached through a link the line made was there before it.
func TestStrangerAtTheDestinationOfAFileBehindAMadeLinkIsLeft(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "out/x"), "X", 0o644)
	write(t, filepath.Join(dir, "real/keep"), "K", 0o644)
	if err := os.Symlink("real", filepath.Join(dir, "l")); err != nil {
		t.Fatal(err)
	}
	e := Entry{Dir: dir, Moves: []Move{{OldPath: "l/new", NewPath: "out/x", ID: held(t)}}, Created: []string{"l"}}
	errs := Apply(e)
	if got := read(t, filepath.Join(dir, "out/x")); got != "X" {
		t.Fatalf("out/x = %q after undo", got)
	}
	if len(errs) == 0 {
		t.Error("undo left out/x where the line put it and reported nothing")
	}
}

// A copied folder is not removed while it holds a file undo had to leave.
func TestCopiedFolderStaysWhileItHoldsAFileLeftInIt(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "d/f"), "F", 0o644)
	from := filepath.Join(dir, "d")
	folder := Move{OldPath: "d", NewPath: "out/d", ID: mustID(t, from), Copy: &MoveCopy{Saved: []string{from}}}
	items, errs := TrashPreserve([]string{from})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if err := os.RemoveAll(from); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "out/d/f"), "F", 0o644)
	// x went into the folder by a move that copied unforeseen: the only copy.
	write(t, filepath.Join(dir, "out/d/x"), "X", 0o644)
	inside := Move{OldPath: "x", NewPath: "out/d/x", ID: held(t)}

	errs = Apply(Entry{Dir: dir, Moves: []Move{folder, inside}, Trashed: items})
	if got := read(t, filepath.Join(dir, "out/d/x")); got != "X" {
		t.Fatalf("out/d/x = %q after undo", got)
	}
	if len(errs) == 0 {
		t.Error("undo left out/d/x and reported nothing")
	}
}

// The filesystem may give the copy the inode number its original had. A safe
// undo still keeps what the copy holds now, since undo removes it.
func TestSafeUndoKeepsACopyGivenItsOriginalsNumber(t *testing.T) {
	dir := t.TempDir()
	other, err := os.MkdirTemp("/dev/shm", "synapse-movecopy-")
	if err != nil {
		t.Skipf("no second filesystem: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(other) })
	if MayCopy(filepath.Join(dir, "a"), filepath.Join(other, "a")) == false {
		t.Skip("/dev/shm is on the same filesystem as the test folder")
	}
	to, err := filepath.Rel(dir, filepath.Join(other, "a"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "a"), "A", 0o644)
	m, items := copiedAway(t, dir, "a", to)
	write(t, filepath.Join(other, "a"), "A, then edited", 0o644)
	m.ID = mustID(t, filepath.Join(other, "a"))

	res := ApplySafely(Entry{Dir: dir, Moves: []Move{m}, Trashed: items})
	if res.Aborted || len(res.Errs) > 0 {
		t.Fatalf("aborted=%v errs=%v", res.Aborted, res.Errs)
	}
	if got := read(t, filepath.Join(dir, "a")); got != "A" {
		t.Errorf("a = %q after undo", got)
	}
	gone(t, filepath.Join(other, "a"))
	for _, k := range res.Kept {
		if k.Path == filepath.Join(other, "a") && read(t, k.TrashPath) == "A, then edited" {
			return
		}
	}
	t.Errorf("what the copy held was not kept: %+v", res.Kept)
}
