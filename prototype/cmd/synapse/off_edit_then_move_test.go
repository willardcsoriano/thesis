package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #589 review: a line whose in-place edit comes after another command is backed
// up by content since #589, and the files it also moves must still be put back
// by undo, as they were when nothing was saved. Each line is approved and then
// undone, and every file must be where it started. A folder the line made may
// be left, empty: what it created is not removed.
func TestOffInPlaceEditThenMoveIsUndone(t *testing.T) {
	for _, line := range []string{
		"sed -n p a; sed -i d a && mv b2 sub",
		"sed -n p a; sed -i d a && mkdir d && mv b2 important d/",
		"sed -n p a; sed -i d a && mv sub new",
	} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := filepath.Join(t.TempDir(), "work")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			runGit(t, dir, "init", "-q")
			for name, content := range map[string]string{"a": "a\n", "important": "important\n", "sub/a": "sub a\n", "b2": "b2\n"} {
				put(t, filepath.Join(dir, name), content)
			}
			t.Chdir(dir)
			before := fileContents(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry (%v, %v)\n%s", ok, err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			after := fileContents(t, dir)
			for name, want := range before {
				if len(name) >= 5 && name[:5] == ".git/" {
					continue
				}
				if got, ok := after[name]; !ok || got != want {
					t.Errorf("%q after the line and undo = %q (there: %v), want %q", name, got, ok, want)
				}
			}
			for name := range after {
				if _, was := before[name]; !was && !(len(name) >= 5 && name[:5] == ".git/") {
					t.Errorf("%q is left over after undo", name)
				}
			}
		})
	}
}

// A later line that names a FIFO must not make the copy open it: the run
// finishes, as it does on main.
func TestOffInPlaceEditWithAFIFOOnALaterLineDoesNotHang(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SYNAPSE_ANALYSIS", "off")
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-q")
	put(t, filepath.Join(dir, "a"), "a\n")
	if err := syscall.Mkfifo(filepath.Join(dir, "p"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	journal := filepath.Join(t.TempDir(), "undo.log")
	server := scriptedOllamaServer(t, []string{"sed -n p a; sed -i d a\ntest -p p", "DONE"})
	defer server.Close()
	done := make(chan struct{})
	var out, errOut bytes.Buffer
	go func() {
		defer close(done)
		runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		// Opening the pipe for reading blocks; open it for writing to let the
		// stuck goroutine end, then fail.
		if f, err := os.OpenFile(filepath.Join(dir, "p"), os.O_WRONLY, 0); err == nil {
			f.Close()
		}
		t.Fatal("the run hangs on the named pipe")
	}
}

// #589 review: what the line made or moved is never removed or carried out of
// the folder by undo, whatever else the line does, as on main. Each line is
// approved and undone, and each file named is still there.
func TestOffUndoKeepsWhatTheLineMovedOrMade(t *testing.T) {
	type check struct {
		file string // relative to the root; "" for none
		want string
	}
	for _, c := range []struct {
		line  string
		there []check
		// absent are names under the root that must not exist after undo.
		absent []string
	}{
		{"truncate -s0 a && gzip important", []check{{"work/important.gz", ""}}, nil},
		{"sed -i d a && mv b2 b3 && touch b2", []check{{"work/b3", "b2\nb2b\n"}}, nil},
		{"sed -n p a; sed -i d a && mv b2 b3 && touch b2", []check{{"work/b3", "b2\nb2b\n"}}, nil},
		{"truncate -s0 a && mv ../outside/keep .", []check{{"work/keep", "keep\n"}}, nil},
		{"sed -i d a && mv log log.1 && touch log", []check{{"work/log.1", "log\n"}}, nil},
		{"sed -n p a; sed -i d a && mv log log.1 && touch log", []check{{"work/log.1", "log\n"}}, nil},
		{"truncate -s0 a && split -l1 b2 part && unlink b2", []check{{"work/partaa", "b2\n"}}, nil},
		{"truncate -s0 a && mv sub sub2 && ln -s ../outside sub", []check{{"outside/keep", "keep\n"}}, []string{"outside/a", "outside/deep"}},
		{"sed -n p a; sed -i d a && mv sub sub2 && ln -s ../outside sub", []check{{"outside/keep", "keep\n"}}, []string{"outside/a", "outside/deep"}},
		{"cp b2 a && mv a new && unlink b2", []check{{"work/new", "b2\nb2b\n"}}, nil},
		// a is saved by content and moved: undo restores a and leaves the moved copy.
		{"sed -n p a; sed -i d a && mv a new", []check{{"work/a", "a\n"}}, nil},
	} {
		t.Run(c.line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			root := t.TempDir()
			dir := filepath.Join(root, "work")
			for name, content := range map[string]string{
				"work/a": "a\n", "work/important": "important\n", "work/sub/a": "sub a\n",
				"work/sub/deep/x": "x\n", "work/b2": "b2\nb2b\n", "work/log": "log\n", "outside/keep": "keep\n",
			} {
				put(t, filepath.Join(root, name), content)
			}
			runGit(t, dir, "init", "-q")
			t.Chdir(dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{c.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry (%v, %v)\n%s", ok, err, errOut.String())
			}
			undo.Apply(entry)
			for _, w := range c.there {
				b, err := os.ReadFile(filepath.Join(root, w.file))
				if err != nil {
					t.Errorf("%s is gone after undo: %v", w.file, err)
				} else if w.want != "" && string(b) != w.want {
					t.Errorf("%s = %q after undo, want %q", w.file, b, w.want)
				}
			}
			for _, name := range c.absent {
				if _, err := os.Lstat(filepath.Join(root, name)); err == nil {
					t.Errorf("%s was carried out of the folder by undo", name)
				}
			}
		})
	}
}
