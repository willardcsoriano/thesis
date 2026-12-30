package gate

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/effects"
	"synapseos/internal/recoverycheck"
	"synapseos/internal/undo"
)

// otherFilesystem makes a folder on a filesystem other than dir's, which
// /dev/shm is on a usual Linux machine.
func otherFilesystem(t *testing.T, dir string) string {
	t.Helper()
	other, err := os.MkdirTemp("/dev/shm", "synapse-otherfs-")
	if err != nil {
		t.Skipf("no second filesystem: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(other) })
	dev := func(p string) uint64 {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return uint64(fi.Sys().(*syscall.Stat_t).Dev)
	}
	if dev(other) == dev(dir) {
		t.Skip("/dev/shm is on the same filesystem as the test folder")
	}
	return other
}

// A move to another filesystem copies and removes, so undo cannot move the file
// back: it restores what was saved and takes away what the line made (#632).
// Each line is run for real, with OTHER a folder on a second filesystem, and
// both trees are compared with the ones taken before.
func TestMoveToAnotherFilesystemRoundTrip(t *testing.T) {
	// `mv -n` onto a file that is there keeps it on every version of coreutils,
	// and reports it differently: silently and with status 0 before 9.2 and
	// from 9.5, with "not replacing" and status 1 in between (Ubuntu 24.04 has
	// 9.4). Nothing here or in undo reads that status, so the case is held to
	// the same comparison of both trees whichever it is.
	statusVaries := map[string]bool{"kept from overwriting": true}
	cases := []struct {
		name, cmd string
		fails     bool // the line is expected to exit non-zero
	}{
		{"file to a new name", "mv a.txt OTHER/new", false},
		{"file into the folder", "mv a.txt OTHER/", false},
		{"file over a file", "mv a.txt OTHER/kept", false},
		{"two files", "mv a.txt b.txt OTHER/", false},
		{"folder to a new name", "mv d OTHER/new", false},
		{"folder into the folder", "mv d OTHER/", false},
		{"folder into a folder there", "mv d OTHER/sub", false},
		{"folder over an empty folder", "mv -T d OTHER/empty", false},
		{"read-only folder inside", "chmod 555 d/sub && mv d OTHER/new", true},
		{"symlink", "mv link OTHER/", false},
		{"into a folder the line makes", "mkdir OTHER/made && mv a.txt OTHER/made/", false},
		{"folder into a folder the line makes", "mkdir -p OTHER/made/deep && mv d OTHER/made/deep/", false},
		{"renamed, then moved", "mv a.txt c.txt && mv c.txt OTHER/c", false},
		{"folder renamed, then moved", "mv d e && mv e OTHER/e", false},
		{"moved, then renamed there", "mv a.txt OTHER/x && mv OTHER/x OTHER/y", false},
		{"folder moved, then renamed there", "mv d OTHER/x && mv OTHER/x OTHER/y", false},
		{"there and back", "mv a.txt OTHER/x && mv OTHER/x c.txt", false},
		{"folder there and back", "mv d OTHER/x && mv OTHER/x e", false},
		{"there and back to the same name", "mv a.txt OTHER/x && mv OTHER/x a.txt", false},
		{"a file out of a renamed folder", "mv d e && mv e/f OTHER/f", false},
		{"a file out of a moved folder", "mv d OTHER/x && mv OTHER/x/f f.back", false},
		{"from the other filesystem", "mv OTHER/kept got", false},
		{"folder from the other filesystem", "mv OTHER/sub got", false},
		// The folder that arrives can be given the number of the one that left.
		{"folders crossing", "mv d OTHER/ && mv OTHER/sub .", false},
		{"written, then moved", "echo more >> a.txt && mv a.txt OTHER/", false},
		{"rewritten, then moved", "echo new > a.txt && mv a.txt OTHER/", false},
		{"edited by sed, then moved", "sed -i s/alpha/x/ a.txt && mv a.txt OTHER/", false},
		{"moved, then made again", "mv a.txt OTHER/ && echo new > a.txt", false},
		{"moved, then a folder of its name", "mv a.txt OTHER/ && mkdir a.txt", false},
		{"folder moved, then a file of its name", "mv d OTHER/ && echo new > d", false},
		{"folder moved and removed, then a file of its name", "mv d OTHER/ && rm -r OTHER/d && echo new > d", false},
		// The analysis sees no file made here, only the move, as when the person
		// writes d by hand after the line.
		{"folder moved, then a file of its name unforeseen", `mv d OTHER/ && awk 'BEGIN { print "new" > "d" }'`, false},
		{"moved, then edited there", "mv a.txt OTHER/x && echo more >> OTHER/x", false},
		{"branch not run", "false && mv a.txt OTHER/x", true},
		{"branch not run, over a file", "false && mv a.txt OTHER/kept", true},
		{"branch not run, folder", "false && mv d OTHER/x", true},
		{"move fails", "mv a.txt OTHER/missing/x", true},
		{"move fails, then written", "mv a.txt OTHER/missing/x; echo new > a.txt", false},
		{"removed after the move", "mv a.txt OTHER/x && rm OTHER/x", false},
		{"hard link moved", "ln a.txt h && mv h OTHER/", false},
		{"two hard links moved", "ln a.txt h && mv a.txt h OTHER/", false},
		{"written under a new name, then moved", "mv a.txt c && echo more >> c && mv c OTHER/", false},
		{"written under a new name", "mv a.txt c && echo more >> c", false},
		{"edited under a new name", "mv a.txt c && sed -i s/alpha/x/ c", false},
		{"edited under a new name, then moved", "mv a.txt c && sed -i s/alpha/x/ c && mv c OTHER/", false},
		{"written inside a folder it went into, then moved", "mkdir s && mv a.txt s/ && echo more >> s/a.txt && mv s OTHER/", false},
		{"a new file moved", "echo x > new && mv new OTHER/", false},
		{"a new archive moved", "tar czf x.tgz d && mv x.tgz OTHER/", false},
		{"a new copy moved", "cp a.txt c && mv c OTHER/", false},
		{"into a new folder that moves", "mkdir e && mv a.txt e/ && mv e OTHER/", false},
		{"into a folder that moves", "mv a.txt d/ && mv d OTHER/", false},
		{"into a folder that moves there and back", "mv a.txt d/ && mv d OTHER/x && mv OTHER/x d2", false},
		{"out of a folder that then moves", "mv d/f OTHER/ && mv d OTHER/d2", false},
		{"into a folder there that moves", "mv a.txt OTHER/sub/ && mv OTHER/sub OTHER/s2", false},
		{"one over another there", "mv a.txt OTHER/x && mv b.txt OTHER/x", false},
		{"swapped through there", "mv a.txt OTHER/t && mv b.txt a.txt && mv OTHER/t b.txt", false},
		{"another takes the name, then moves", "mv a.txt c && mv b.txt a.txt && mv a.txt OTHER/", false},
		{"into a link to the other filesystem", "ln -s OTHER/sub l && mv a.txt l/", false},
		{"onto a link to the other filesystem", "ln -s OTHER/sub l && mv a.txt l", false},
		{"out of a link to the other filesystem", "ln -s OTHER/sub l && mv l/s x", false},
		{"a new folder made where one left", "mv d OTHER/n && mkdir d", false},
		{"a new folder and file where one left", "mv d OTHER/n && mkdir d && echo new > d/f", false},
		{"kept from overwriting", "mv -n a.txt OTHER/kept", false},
		{"a glob", "mv *.txt OTHER/", false},
		{"removed whole after the move", "mv d OTHER/x && rm -r OTHER/x", false},
		{"copied there after the move", "mv a.txt OTHER/x && cp OTHER/x c", false},
		{"folder over an empty folder inside", "mkdir d/e2 && mv d/e2 d/sub/ && mv d OTHER/", false},
		{"onto a folder a file there went into", "mv OTHER/kept OTHER/empty/ && mv -T d OTHER/empty", true},
		{"onto a folder a file from here went into", "mv b.txt OTHER/empty/ && mv -T d OTHER/empty", true},
		{"folder onto a file moved there", "mv OTHER/kept OTHER/n && mv -T d OTHER/n", true},
		{"a new file onto a file moved there", "echo x > new && mv OTHER/kept OTHER/n && mv -T new OTHER/n", false},
		{"onto a folder with something in it", "mv -T d OTHER/sub", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := fixture(t)
			other := otherFilesystem(t, dir)
			for _, p := range []string{filepath.Join(dir, "d", "sub"), filepath.Join(other, "sub"), filepath.Join(other, "empty")} {
				if err := os.MkdirAll(p, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			write(t, filepath.Join(dir, "d", "f"), "eff")
			write(t, filepath.Join(dir, "d", "sub", "g"), "gee")
			write(t, filepath.Join(other, "kept"), "kept")
			write(t, filepath.Join(other, "sub", "s"), "ess")
			if err := os.Symlink("b.txt", filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				// The trash is in another of the test's temporary folders.
				for _, root := range []string{filepath.Dir(dir), other} {
					_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
						if err == nil && d.IsDir() {
							_ = os.Chmod(p, 0o700)
						}
						return nil
					})
				}
			})
			cmd := strings.ReplaceAll(c.cmd, "OTHER", other)
			wantDir, err := recoverycheck.Snapshot(dir)
			if err != nil {
				t.Fatal(err)
			}
			wantOther, err := recoverycheck.Snapshot(other)
			if err != nil {
				t.Fatal(err)
			}

			an := analyzer(dir, effects.DefaultRunner(10*time.Second))
			d := Decide(context.Background(), an, cmd, Capture)
			// A line that asks has no undo to be held to; if it is approved
			// all the same, undo must still destroy nothing.
			asks := d.Verdict.Class == effects.Unrecoverable
			entry, errs := d.Capture(dir, cmd)
			if len(errs) != 0 && !asks {
				t.Fatalf("capture: %v", errs)
			}
			run := exec.Command("bash", "-c", cmd)
			run.Dir = dir
			if out, err := run.CombinedOutput(); (err != nil) != c.fails && !statusVaries[c.name] {
				t.Fatalf("running %q: %v\n%s", cmd, err, out)
			}
			entry = entry.KeepObserved()
			after := contents(t, filepath.Dir(dir), other)
			res := undo.ApplySafely(entry)
			if asks {
				kept := contents(t, filepath.Dir(dir), other)
				for c, p := range after {
					if _, ok := kept[c]; !ok {
						t.Errorf("undo destroyed %q, which the line left at %s (%v)", c, p, res.Errs)
					}
				}
				return
			}
			if res.Aborted || len(res.Errs) != 0 {
				t.Fatalf("undo: %v", res.Errs)
			}
			for _, side := range []struct {
				root string
				want recoverycheck.Tree
			}{{dir, wantDir}, {other, wantOther}} {
				got, err := recoverycheck.Snapshot(side.root)
				if err != nil {
					t.Fatal(err)
				}
				if diff := recoverycheck.Diff(side.want, got); len(diff) != 0 {
					t.Errorf("%s differs after undo: %v", side.root, diff)
				}
			}
		})
	}
}

// What mv copies is hard-linked into the trash, which costs no space, unless
// the line changes something: then the link would change with it. A line the
// analysis models as a rewrite has no move, and saves a copy of the content.
func TestMoveToAnotherFilesystemSaves(t *testing.T) {
	for _, c := range []struct {
		cmd    string
		linked bool
	}{
		{"mv a.txt OTHER/", true},
		{"echo more >> a.txt && mv a.txt OTHER/", false},
		{"mv a.txt c && echo more >> c && mv c OTHER/", false},
		{"chmod 600 a.txt && mv a.txt OTHER/", false},
	} {
		t.Run(c.cmd, func(t *testing.T) {
			dir := fixture(t)
			cmd := strings.ReplaceAll(c.cmd, "OTHER", otherFilesystem(t, dir))
			src := filepath.Join(dir, "a.txt")
			id, _ := undo.IDOf(src)
			want, err := os.ReadFile(src)
			if err != nil {
				t.Fatal(err)
			}
			d := Decide(context.Background(), analyzer(dir, effects.DefaultRunner(10*time.Second)), cmd, Capture)
			entry, errs := d.Capture(dir, cmd)
			var copies []string
			for _, item := range entry.Trashed {
				copies = append(copies, item.TrashPath)
			}
			for _, b := range entry.ContentBackups {
				copies = append(copies, b.BackupPath)
			}
			if len(errs) != 0 || len(copies) == 0 {
				t.Fatalf("saved %v, errors %v", copies, errs)
			}
			run := exec.Command("bash", "-c", cmd)
			run.Dir = dir
			if out, err := run.CombinedOutput(); err != nil {
				t.Fatalf("running %q: %v\n%s", cmd, err, out)
			}
			linked := false
			for _, saved := range copies {
				if got, err := os.ReadFile(saved); err != nil || string(got) != string(want) {
					t.Errorf("%s holds %q after the line, want %q (%v)", saved, got, want, err)
				}
				if sid, ok := undo.IDOf(saved); ok && sid == id {
					linked = true
				}
			}
			if linked != c.linked {
				t.Errorf("hard link: %v, want %v", linked, c.linked)
			}
		})
	}
}

// contents maps what each file under the roots holds to one path holding it.
func contents(t *testing.T, roots ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			b, err := os.ReadFile(p)
			// The undo log is not one of the user's files.
			if err == nil && len(b) < 1024 && filepath.Ext(p) != ".json" {
				out[string(b)] = p
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}
