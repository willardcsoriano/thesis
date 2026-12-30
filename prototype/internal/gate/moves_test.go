package gate

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"synapseos/internal/effects"
)

// What moves() records for a line whose moves may copy (#632): which paths are
// saved first, and which move each saved path belongs to. HERE is the working
// folder and OTHER a folder on a second filesystem.
func TestMovesRecordsWhatACopyNeeds(t *testing.T) {
	type move struct {
		copied bool
		saved  []string // as the journal lists them, in order
		empty  bool     // an empty folder there is recorded
	}
	mv := func(from, to string) effects.Effect {
		return effects.Effect{Kind: effects.Remove, Path: from, MovedTo: to}
	}
	makes := func(p string, dir bool) effects.Effect {
		return effects.Effect{Kind: effects.Create, Path: p, Dir: dir}
	}
	for _, tc := range []struct {
		name string
		efs  []effects.Effect
		save []string
		want []move
	}{
		{"within one filesystem", []effects.Effect{mv("HERE/a", "HERE/b")}, nil, []move{{}}},
		{"a file", []effects.Effect{mv("HERE/a", "OTHER/a")},
			[]string{"HERE/a"}, []move{{copied: true, saved: []string{"HERE/a"}}}},
		{"a file moved into a folder that then leaves",
			[]effects.Effect{mv("HERE/a", "HERE/d/a"), mv("HERE/d", "OTHER/d")},
			[]string{"HERE/a", "HERE/d"}, []move{{}, {copied: true, saved: []string{"HERE/d", "HERE/a"}}}},
		{"two files moved into a folder that then leaves",
			[]effects.Effect{mv("HERE/b", "HERE/d/b"), mv("HERE/a", "HERE/d/a"), mv("HERE/d", "OTHER/d")},
			[]string{"HERE/a", "HERE/b", "HERE/d"}, []move{{}, {}, {copied: true, saved: []string{"HERE/d", "HERE/a", "HERE/b"}}}},
		{"into a folder that is renamed, then leaves",
			[]effects.Effect{mv("HERE/a", "HERE/d/a"), mv("HERE/d", "HERE/e"), mv("HERE/e", "OTHER/e")},
			[]string{"HERE/a", "HERE/d"}, []move{{}, {}, {copied: true, saved: []string{"HERE/d", "HERE/a"}}}},
		{"a file out of a renamed folder",
			[]effects.Effect{mv("HERE/d", "HERE/e"), mv("HERE/e/f", "OTHER/f")},
			[]string{"HERE/d/f"}, []move{{}, {copied: true, saved: []string{"HERE/d/f"}}}},
		{"there, then on within that filesystem",
			[]effects.Effect{mv("HERE/a", "OTHER/x"), mv("OTHER/x", "OTHER/y")},
			[]string{"HERE/a"}, []move{{copied: true, saved: []string{"HERE/a"}}, {copied: true, saved: []string{"HERE/a"}}}},
		{"a file the line makes",
			[]effects.Effect{makes("HERE/new", false), mv("HERE/new", "OTHER/new")},
			nil, []move{{copied: true}}},
		{"a file inside a folder the line makes",
			[]effects.Effect{makes("HERE/n", true), mv("HERE/n/x", "OTHER/x")},
			nil, []move{{copied: true}}},
		{"a file reached through a link the line makes",
			[]effects.Effect{makes("HERE/l", false), mv("HERE/l/x", "OTHER/x")},
			nil, []move{{}}},
		{"to below a path the line makes that may be a link",
			[]effects.Effect{makes("HERE/l", false), mv("HERE/a", "HERE/l/a")},
			[]string{"HERE/a"}, []move{{copied: true, saved: []string{"HERE/a"}}}},
		// The folder may not get made, and the file is then renamed to its name.
		{"to below a folder the line makes",
			[]effects.Effect{makes("HERE/n", true), mv("HERE/a", "HERE/n/a")},
			[]string{"HERE/a"}, []move{{copied: true, saved: []string{"HERE/a"}}}},
		{"to a folder the line makes, by its name",
			[]effects.Effect{makes("HERE/n", true), mv("HERE/a", "HERE/n")},
			nil, []move{{}}},
		{"to below a folder made below one the line makes",
			[]effects.Effect{makes("HERE/n", true), makes("HERE/n/m", true), mv("HERE/a", "HERE/n/m/a")},
			[]string{"HERE/a"}, []move{{copied: true, saved: []string{"HERE/a"}}}},
		{"a folder over an empty folder", []effects.Effect{mv("HERE/d", "OTHER/empty")},
			[]string{"HERE/d"}, []move{{copied: true, saved: []string{"HERE/d"}, empty: true}}},
		{"a folder over a folder that holds something", []effects.Effect{mv("HERE/d", "OTHER/full")},
			[]string{"HERE/d"}, []move{{copied: true, saved: []string{"HERE/d"}}}},
		{"a file over a file", []effects.Effect{mv("HERE/a", "OTHER/full/kept")},
			[]string{"HERE/a"}, []move{{copied: true, saved: []string{"HERE/a"}}}},
		{"a folder over an empty folder the line moved a file into",
			[]effects.Effect{mv("HERE/b", "OTHER/empty/b"), mv("HERE/d", "OTHER/empty")},
			[]string{"HERE/b", "HERE/d"},
			[]move{{copied: true, saved: []string{"HERE/b"}}, {copied: true, saved: []string{"HERE/d"}}}},
		{"a folder over an empty folder the line made a file in",
			[]effects.Effect{makes("OTHER/empty/x", false), mv("HERE/d", "OTHER/empty")},
			[]string{"HERE/d"}, []move{{copied: true, saved: []string{"HERE/d"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			here := t.TempDir()
			other := otherFilesystem(t, here)
			for _, f := range []string{"a", "b", "d/f"} {
				p := filepath.Join(here, f)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(f), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for _, d := range []string{"empty", "full"} {
				if err := os.Mkdir(filepath.Join(other, d), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(other, "full/kept"), []byte("kept"), 0o644); err != nil {
				t.Fatal(err)
			}
			place := func(p string) string {
				if rest, ok := cutRoot(p, "HERE"); ok {
					return here + rest
				}
				rest, _ := cutRoot(p, "OTHER")
				return other + rest
			}
			places := func(ps []string) []string {
				var out []string
				for _, p := range ps {
					out = append(out, place(p))
				}
				return out
			}
			var efs []effects.Effect
			for _, ef := range tc.efs {
				ef.Path = place(ef.Path)
				if ef.MovedTo != "" {
					ef.MovedTo = place(ef.MovedTo)
				}
				efs = append(efs, ef)
			}

			got, save := moves(here, efs)
			wantSave := places(tc.save)
			slices.Sort(wantSave)
			if !slices.Equal(save, wantSave) {
				t.Errorf("saved first: %v, want %v", save, wantSave)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("%d moves, want %d", len(got), len(tc.want))
			}
			for i, w := range tc.want {
				m := got[i]
				if (m.Copy != nil) != w.copied {
					t.Errorf("move %d (%s to %s): taken as a copy = %v, want %v", i, m.OldPath, m.NewPath, m.Copy != nil, w.copied)
					continue
				}
				if m.Copy == nil {
					continue
				}
				if !slices.Equal(m.Copy.Saved, places(w.saved)) {
					t.Errorf("move %d: copied from %v, want %v", i, m.Copy.Saved, places(w.saved))
				}
				if (m.Copy.EmptyDir != nil) != w.empty {
					t.Errorf("move %d: an empty folder there recorded = %v, want %v", i, m.Copy.EmptyDir != nil, w.empty)
				}
			}
		})
	}
}

// A chain of moves carries one file, whose identity the later moves keep.
func TestMovesFollowsAFileAlongAChain(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	if err := os.WriteFile(a, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _ := moves(dir, []effects.Effect{
		{Kind: effects.Remove, Path: a, MovedTo: filepath.Join(dir, "b")},
		{Kind: effects.Remove, Path: filepath.Join(dir, "b"), MovedTo: filepath.Join(dir, "c")},
	})
	if len(got) != 2 || got[0].ID == nil || got[1].ID == nil || *got[0].ID != *got[1].ID {
		t.Errorf("moves = %+v, want both with the identity of a", got)
	}
}

func cutRoot(p, root string) (string, bool) {
	if p == root {
		return "", true
	}
	if len(p) > len(root) && p[:len(root)] == root && p[len(root)] == '/' {
		return p[len(root):], true
	}
	return "", false
}

// How what a move may copy is saved: by a hard link, which costs no bytes, unless
// the line could write into the saved file before or after it is moved.
func TestKeepCopiedLinksUnlessTheLineCanWriteIntoTheFile(t *testing.T) {
	mv := func(from, to string) effects.Effect {
		return effects.Effect{Kind: effects.Remove, Path: from, MovedTo: to}
	}
	makes := func(p string, dir bool) effects.Effect {
		return effects.Effect{Kind: effects.Create, Path: p, Dir: dir}
	}
	for _, tc := range []struct {
		name   string
		efs    []effects.Effect
		copied bool
	}{
		{"moves into a folder the line makes",
			[]effects.Effect{makes("/w/n", true), makes("/w/n/a", false), mv("/w/a", "/w/n/a"), makes("/w/n/b", false), mv("/w/b", "/w/n/b")}, false},
		{"a move and a copy into a folder the line makes",
			[]effects.Effect{makes("/w/n", true), makes("/w/n/a", false), mv("/w/a", "/w/n/a"), makes("/w/n/b", false)}, true},
		{"a move, and a file made elsewhere",
			[]effects.Effect{makes("/w/n", true), makes("/w/n/a", false), mv("/w/a", "/w/n/a"), makes("/w/c", false)}, false},
		{"a file made in a folder that was there",
			[]effects.Effect{makes("/w/d/b", false), mv("/w/a", "/x/a")}, false},
		{"a folder made below a folder the line makes",
			[]effects.Effect{makes("/w/n", true), makes("/w/n/m", true), makes("/w/n/m/a", false), mv("/w/a", "/w/n/m/a")}, false},
		{"a write", []effects.Effect{mv("/w/a", "/x/a"), {Kind: effects.Write, Path: "/w/c"}}, true},
		{"a change of mode", []effects.Effect{mv("/w/a", "/x/a"), {Kind: effects.Meta, Path: "/w/c"}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			p := filepath.Join(t.TempDir(), "saved")
			write(t, p, "S\n")
			items, errs := keepCopied(tc.efs)([]string{p})
			if len(errs) != 0 || len(items) != 1 {
				t.Fatalf("saved %d items, errors %v", len(items), errs)
			}
			orig, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			kept, err := os.Stat(items[0].TrashPath)
			if err != nil {
				t.Fatal(err)
			}
			if copied := !os.SameFile(orig, kept); copied != tc.copied {
				t.Errorf("saved as a copy of its own: %v, want %v", copied, tc.copied)
			}
		})
	}
}
