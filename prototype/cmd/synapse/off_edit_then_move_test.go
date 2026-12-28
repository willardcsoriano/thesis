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

// #589 review: a line whose in-place edit comes first is backed up by content,
// and the files it also moves must still be put back by undo. Each line is
// approved and then undone, and every file must be where it started.
func TestOffInPlaceEditThenMoveIsUndone(t *testing.T) {
	for _, line := range []string{
		"sed -n p a; sed -i d a && mv b2 sub",
		"sed -n p a; sed -i d a && mkdir d && mv b2 important d/",
		"sed -n p a; sed -i d a && mv sub new",
		"sed -i d a && mv b2 sub",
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
