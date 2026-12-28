package undo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Each case moves d/f to g, makes d read-only so the move back fails, and adds
// one record whose restore would write over or remove the file left at g (#605).
func TestApplyLeavesAStuckFileAlone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root moves a file into a read-only folder, so the move back does not fail")
	}
	const important = "IMPORTANT\n"
	cases := []struct {
		name string
		// arrange runs after the move and returns the records to add.
		arrange func(t *testing.T, dir string) Entry
		// kept is where the important content must still be.
		kept string
	}{
		{name: "a file the line made there", arrange: func(t *testing.T, dir string) Entry {
			return Entry{Created: []string{"g"}}
		}},
		{name: "a second move that lands there", arrange: func(t *testing.T, dir string) Entry {
			put(t, dir, "other", "O\n")
			other, ok := IDOf(filepath.Join(dir, "other"))
			if !ok {
				t.Fatal("no identity")
			}
			return Entry{Moves: []Move{{OldPath: "x", NewPath: "g", ID: &other}}}
		}},
		{name: "a second name", arrange: func(t *testing.T, dir string) Entry {
			if err := os.Link(filepath.Join(dir, "g"), filepath.Join(dir, "j")); err != nil {
				t.Fatal(err)
			}
			put(t, dir, "saved", "OLD\n")
			return Entry{ContentBackups: []ContentBackup{{Path: filepath.Join(dir, "j"), BackupPath: filepath.Join(dir, "saved"), Mode: 0o644}}}
		}},
		{name: "a link to it", arrange: func(t *testing.T, dir string) Entry {
			return linkRecord(t, dir, "g")
		}},
		{name: "a link to another name of it", arrange: func(t *testing.T, dir string) Entry {
			if err := os.Link(filepath.Join(dir, "g"), filepath.Join(dir, "j")); err != nil {
				t.Fatal(err)
			}
			return linkRecord(t, dir, "j")
		}},
		{name: "a made path mapped onto it", arrange: func(t *testing.T, dir string) Entry {
			// q was never there, so q/f reads as p/f once its move is undone.
			if err := os.MkdirAll(filepath.Join(dir, "p"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(dir, "g"), filepath.Join(dir, "p", "f")); err != nil {
				t.Fatal(err)
			}
			return Entry{Created: []string{"q/f"}, Moves: []Move{{OldPath: "p", NewPath: "q"}, {OldPath: "d/f", NewPath: "p/f"}}}
		}, kept: "p/f"},
		{name: "a commit to go back to", arrange: func(t *testing.T, dir string) Entry {
			git := func(args ...string) string {
				cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("git %v: %v", args, err)
				}
				return strings.TrimSpace(string(out))
			}
			// g holds OLD in the commit a reset would go back to.
			now, err := os.ReadFile(filepath.Join(dir, "g"))
			if err != nil {
				t.Fatal(err)
			}
			git("init", "-q")
			put(t, dir, "g", "OLD\n")
			git("add", "g")
			git("commit", "-q", "-m", "c")
			put(t, dir, "g", string(now))
			return Entry{GitRepos: []GitRepo{{Dir: dir, SHA: git("rev-parse", "HEAD")}}}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			d := filepath.Join(dir, "d")
			if err := os.Mkdir(d, 0o755); err != nil {
				t.Fatal(err)
			}
			put(t, d, "f", important)
			if err := os.Rename(filepath.Join(d, "f"), filepath.Join(dir, "g")); err != nil {
				t.Fatal(err)
			}
			e := c.arrange(t, dir)
			e.Dir = dir
			if c.kept == "" {
				c.kept = "g"
				e.Moves = append(e.Moves, Move{OldPath: "d/f", NewPath: "g"})
			}
			if err := os.Chmod(d, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(d, 0o755) })

			errs := Apply(e)

			got, err := os.ReadFile(filepath.Join(dir, c.kept))
			if err != nil || string(got) != important {
				t.Errorf("%s holds %q (%v), want the moved file; errors %v", c.kept, got, err, errs)
			}
		})
	}
}

// A stuck folder covers what is inside it.
func TestApplyLeavesTheFilesOfAStuckFolderAlone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root moves a folder into a read-only folder, so the move back does not fail")
	}
	dir := t.TempDir()
	d := filepath.Join(dir, "d")
	if err := os.MkdirAll(filepath.Join(dir, "t"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(d, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
	put(t, dir, "t/f", "IMPORTANT\n")

	e := linkRecord(t, dir, "t/f")
	e.Dir, e.Created, e.Moves = dir, []string{"t/f"}, []Move{{OldPath: "d/sub", NewPath: "t"}}
	errs := Apply(e)

	if got, err := os.ReadFile(filepath.Join(dir, "t", "f")); err != nil || string(got) != "IMPORTANT\n" {
		t.Errorf("t/f holds %q (%v); errors %v", got, err, errs)
	}
}

// linkRecord replaces nothing on disk: it records that l was a link to name,
// whose content was OLD.
func linkRecord(t *testing.T, dir, name string) Entry {
	t.Helper()
	if err := os.Symlink(name, filepath.Join(dir, "l")); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "saved", "OLD\n")
	return Entry{ContentBackups: []ContentBackup{{
		Path: filepath.Join(dir, "l"), BackupPath: filepath.Join(dir, "saved"), Mode: 0o644,
		LinkText: name, LinkTarget: filepath.Join(dir, name),
	}}}
}
