package agy

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// handedOver is a task's folder as PrepareHome leaves it for a sign-in, with
// the path HandOver puts the copy at.
func handedOver(t *testing.T) (claudecode.Workdir, *SignIn, string) {
	t.Helper()
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Remove() })
	s := testSignIn(t)
	if err := PrepareHome(w, Auth{SignIn: s}); err != nil {
		t.Fatal(err)
	}
	return w, s, filepath.Join(w.State(), filepath.Base(geminiDir), tokenFile)
}

// read opens path as the CLI does, failing the test rather than hanging it.
func read(t *testing.T, path string) (string, error) {
	t.Helper()
	type result struct {
		b   []byte
		err error
	}
	got := make(chan result, 1)
	go func() {
		f, err := os.Open(path)
		if err != nil {
			got <- result{nil, err}
			return
		}
		defer f.Close()
		b, err := io.ReadAll(f)
		got <- result{b, err}
	}()
	select {
	case r := <-got:
		return string(r.b), r.err
	case <-time.After(10 * time.Second):
		t.Fatal("the reader is still waiting")
		return "", nil
	}
}

// finish is done, failing the test rather than hanging it.
func finish(t *testing.T, done func() (bool, error)) (bool, error) {
	t.Helper()
	type result struct {
		read bool
		err  error
	}
	got := make(chan result, 1)
	go func() {
		r, err := done()
		got <- result{r, err}
	}()
	select {
	case r := <-got:
		return r.read, r.err
	case <-time.After(10 * time.Second):
		t.Fatal("done did not return")
		return false, nil
	}
}

func missing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s is still there: %v", path, err)
	}
}

func TestHandOverGivesTheCopyOnce(t *testing.T) {
	w, s, path := handedOver(t)
	done, err := HandOver(w, s)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&fs.ModeNamedPipe == 0 || info.Mode().Perm() != 0o600 {
		t.Fatalf("the copy is %v %v, want a pipe of the owner's alone", info.Mode(), err)
	}
	got, err := read(t, path)
	if err != nil || got != string(s.copy) || strings.Contains(got, fakeRefresh) {
		t.Fatalf("read %d bytes, %v; want the %d of the copy", len(got), err, len(s.copy))
	}
	missing(t, path)
	if _, err := read(t, path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a second open: %v", err)
	}
	if was, err := finish(t, done); !was || err != nil {
		t.Errorf("done = %v %v", was, err)
	}
	assertNoWorkdirFile(t, w, fakeAccess)

	// The next invocation is given it again.
	done, err = HandOver(w, s)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := read(t, path); err != nil || got != string(s.copy) {
		t.Errorf("the second invocation read %d bytes, %v", len(got), err)
	}
	if was, err := finish(t, done); !was || err != nil {
		t.Errorf("done = %v %v", was, err)
	}
}

func assertNoWorkdirFile(t *testing.T, w claudecode.Workdir, value string) {
	t.Helper()
	assertNoSecret(t, w.Root, value)
}

// A token file or the marker that sends the CLI to the unified one, left by a
// command, is gone before the next invocation: with the marker there the CLI
// would not read the pipe.
func TestHandOverRemovesTheOtherSignInFile(t *testing.T) {
	w, s, path := handedOver(t)
	gemini := filepath.Join(w.State(), filepath.Base(geminiDir))
	for _, name := range []string{tokenFile, unifiedFile, unifiedMarker} {
		writeIn(t, gemini, name, "planted")
	}
	done, err := HandOver(w, s)
	if err != nil {
		t.Fatal(err)
	}
	missing(t, filepath.Join(gemini, unifiedFile))
	missing(t, filepath.Join(gemini, unifiedMarker))
	if got, err := read(t, path); err != nil || got != string(s.copy) {
		t.Errorf("read %q, %v", got, err)
	}
	if was, err := finish(t, done); !was || err != nil {
		t.Errorf("done = %v %v", was, err)
	}
}

func TestHandOverNobodyRead(t *testing.T) {
	w, s, path := handedOver(t)
	done, err := HandOver(w, s)
	if err != nil {
		t.Fatal(err)
	}
	// Only the regular files: opening the pipe to look in it is a read, and
	// would be given the copy.
	err = filepath.WalkDir(w.State(), func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p)
		if strings.Contains(string(b), fakeAccess) {
			t.Errorf("%s holds the copy", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if was, err := finish(t, done); was || err != nil {
		t.Errorf("done = %v %v", was, err)
	}
	missing(t, path)
}

// A reader that goes away before it has the whole copy is an error, not a copy
// read.
func TestHandOverReaderLeaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	defer close(stop)
	failed := make(chan error, 1)
	go func() {
		// More than a pipe holds, so the write is still going when the
		// reader closes.
		was, err := claudecode.ServeOnce(path, make([]byte, 4<<20), stop)
		if was {
			err = nil
		}
		failed <- err
	}()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(f, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	f.Close()
	select {
	case err := <-failed:
		if !errors.Is(err, syscall.EPIPE) {
			t.Errorf("err = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the writer is still waiting")
	}
}

// What something running before the CLI's read could do to the pipe: nothing
// makes done hang, and nothing that was moved is given the copy.
func TestHandOverPipeTampered(t *testing.T) {
	t.Run("removed", func(t *testing.T) {
		w, s, path := handedOver(t)
		done, err := HandOver(w, s)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * claudecode.HandOverPoll)
		if was, err := finish(t, done); was || err == nil {
			t.Errorf("done = %v %v", was, err)
		}
	})
	t.Run("replaced by a link to another pipe", func(t *testing.T) {
		w, s, path := handedOver(t)
		done, err := HandOver(w, s)
		if err != nil {
			t.Fatal(err)
		}
		theirs, link := filepath.Join(w.State(), "theirs"), filepath.Join(w.State(), "link")
		if err := syscall.Mkfifo(theirs, 0o600); err != nil {
			t.Fatal(err)
		}
		// Waiting on the other pipe before the link leads to it.
		fd, err := syscall.Open(theirs, syscall.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			t.Fatal(err)
		}
		f := os.NewFile(uintptr(fd), theirs)
		defer f.Close()
		if err := os.Symlink(theirs, link); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(link, path); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * claudecode.HandOverPoll)
		if was, err := finish(t, done); was || err == nil {
			t.Errorf("done = %v %v", was, err)
		}
		if b, _ := io.ReadAll(f); len(b) != 0 {
			t.Errorf("the pipe the link led to was given %d bytes", len(b))
		}
	})
	t.Run("moved, then read", func(t *testing.T) {
		w, s, path := handedOver(t)
		done, err := HandOver(w, s)
		if err != nil {
			t.Fatal(err)
		}
		moved := filepath.Join(w.State(), "moved")
		if err := os.Rename(path, moved); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * claudecode.HandOverPoll)
		fd, err := syscall.Open(moved, syscall.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			t.Fatal(err)
		}
		f := os.NewFile(uintptr(fd), moved)
		defer f.Close()
		time.Sleep(10 * claudecode.HandOverPoll)
		if was, _ := finish(t, done); was {
			t.Error("reported as read")
		}
		if b, _ := io.ReadAll(f); len(b) != 0 {
			t.Errorf("a moved pipe was given %d bytes", len(b))
		}
	})
	t.Run("replaced by a file", func(t *testing.T) {
		w, s, path := handedOver(t)
		done, err := HandOver(w, s)
		if err != nil {
			t.Fatal(err)
		}
		// In one step, so that the pipe is not missing in between.
		other := filepath.Join(w.State(), "other")
		writeIn(t, w.State(), "other", "theirs")
		if err := os.Rename(other, path); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * claudecode.HandOverPoll)
		if was, err := finish(t, done); was || err == nil {
			t.Errorf("done = %v %v", was, err)
		}
		missing(t, path)
	})
}

// The agent owns the state folder between turns. A link it left there does not
// lead the driver, on the host, to write or remove anything elsewhere.
func TestHandOverFollowsNoLink(t *testing.T) {
	for name, at := range map[string]string{
		"the CLI's folder": filepath.Base(geminiDir),
		"the token folder": filepath.Join(filepath.Base(geminiDir), filepath.Dir(tokenFile)),
	} {
		t.Run(name, func(t *testing.T) {
			w, s, _ := handedOver(t)
			// The operator's own sign-in folder, say.
			theirs := t.TempDir()
			writeIn(t, theirs, tokenFile, "the operator's own")
			writeIn(t, theirs, filepath.Base(tokenFile), "the operator's own")
			before := contents(t, theirs)
			link := filepath.Join(w.State(), at)
			if err := os.RemoveAll(link); err != nil {
				t.Fatal(err)
			}
			target := theirs
			if filepath.Base(at) != filepath.Base(geminiDir) {
				target = filepath.Join(theirs, filepath.Dir(tokenFile))
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			if done, err := HandOver(w, s); err == nil {
				finish(t, done)
				t.Error("followed the link")
			}
			after := contents(t, theirs)
			if len(after) != len(before) {
				t.Errorf("the target changed: %v", after)
			}
			for p, b := range before {
				if after[p] != b {
					t.Errorf("%s changed", p)
				}
			}
		})
	}
	t.Run("the copy itself", func(t *testing.T) {
		w, s, path := handedOver(t)
		theirs := t.TempDir()
		writeIn(t, theirs, "kept", "theirs")
		if err := os.Symlink(filepath.Join(theirs, "kept"), path); err != nil {
			t.Fatal(err)
		}
		done, err := HandOver(w, s)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := read(t, path); err != nil || got != string(s.copy) {
			t.Errorf("read %q %v", got, err)
		}
		if _, err := finish(t, done); err != nil {
			t.Error(err)
		}
		if b, err := os.ReadFile(filepath.Join(theirs, "kept")); err != nil || string(b) != "theirs" {
			t.Errorf("the link's target: %q %v", b, err)
		}
	})
}

// Several readers at once: between them they get the copy once, and every one
// of them comes back.
func TestHandOverRacingReaders(t *testing.T) {
	for range 20 {
		w, s, path := handedOver(t)
		done, err := HandOver(w, s)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		got := make(chan int, 8)
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				// An opener that came after the writer closed waits on a pipe
				// no one will write to, so it must not block in open.
				fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK, 0)
				if err != nil {
					return
				}
				f := os.NewFile(uintptr(fd), path)
				defer f.Close()
				time.Sleep(20 * claudecode.HandOverPoll)
				b, _ := io.ReadAll(f)
				got <- len(b)
			}()
		}
		wg.Wait()
		close(got)
		total := 0
		for n := range got {
			total += n
		}
		if _, err := finish(t, done); err != nil {
			t.Fatal(err)
		}
		if total > len(s.copy) {
			t.Fatalf("%d bytes were read of a %d byte copy", total, len(s.copy))
		}
		_ = w.Remove()
	}
}

// What an earlier turn left in the CLI's config folder, where it can name a
// program for the next invocation to start, is removed, and a link there is
// removed without what it points to.
func TestHandOverRemovesTheConfigFolder(t *testing.T) {
	for name, plant := range map[string]func(t *testing.T, config, theirs string){
		"a folder": func(t *testing.T, config, _ string) {
			writeIn(t, config, "mcp_config.json", "{}")
			writeIn(t, config, "plugins/p/hooks.json", "{}")
		},
		"a link to a folder": func(t *testing.T, config, theirs string) {
			if err := os.Symlink(theirs, config); err != nil {
				t.Fatal(err)
			}
		},
		"a link in it": func(t *testing.T, config, theirs string) {
			if err := os.MkdirAll(config, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(theirs, filepath.Join(config, "plugins")); err != nil {
				t.Fatal(err)
			}
		},
		"a file": func(t *testing.T, config, _ string) { writeIn(t, filepath.Dir(config), filepath.Base(config), "x") },
	} {
		t.Run(name, func(t *testing.T) {
			w, s, _ := handedOver(t)
			theirs := t.TempDir()
			writeIn(t, theirs, "kept", "theirs")
			config := filepath.Join(w.State(), filepath.Base(geminiDir), configDir)
			plant(t, config, theirs)
			done, err := HandOver(w, s)
			if err != nil {
				t.Fatal(err)
			}
			missing(t, config)
			if _, err := finish(t, done); err != nil {
				t.Error(err)
			}
			if b, err := os.ReadFile(filepath.Join(theirs, "kept")); err != nil || string(b) != "theirs" {
				t.Errorf("the link's target: %q %v", b, err)
			}
		})
	}
}

// A machine where a command could read the CLI's memory runs no sign-in: 0,
// an unreadable setting and one that is no number are all refused, by name.
func TestPtraceScope(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		ok      bool
	}{
		"1": {"1\n", true}, "2": {"2\n", true}, "3": {"3\n", true},
		"0": {"0\n", false}, "empty": {"", false}, "words": {"off\n", false}, "negative": {"-1\n", false},
		"missing": {"", false},
	} {
		dir := t.TempDir()
		file := filepath.Join(dir, "ptrace_scope")
		if name != "missing" {
			writeIn(t, dir, "ptrace_scope", tc.content)
		}
		err := claudecode.CheckPtraceScope(file)
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && !strings.Contains(err.Error(), "kernel.yama.ptrace_scope") {
			t.Errorf("%s: %v does not name the setting", name, err)
		}
	}
}

// A sign-in run is refused before the CLI starts where the setting is 0, and
// where its turns could not be checked.
func TestSignInNeedsTraceAndPtraceScope(t *testing.T) {
	zero := filepath.Join(t.TempDir(), "ptrace_scope")
	writeIn(t, filepath.Dir(zero), "ptrace_scope", "0\n")
	for name, tc := range map[string]struct {
		set  func(*Runner)
		want string
	}{
		"ptrace_scope 0": {func(r *Runner) { r.ptraceScope = zero }, "kernel.yama.ptrace_scope"},
		"no strace":      {func(r *Runner) { r.Sandbox.Strace = "" }, "strace is required"},
	} {
		r := testRunner(t, testSandbox(t, ""))
		r.Sandbox.Prlimit, r.Sandbox.Strace = "/usr/bin/prlimit", "/usr/bin/strace"
		r.Auth, r.Provider = Auth{SignIn: testSignIn(t)}, Provider{Model: "fake-model"}
		tc.set(&r)
		recs, err := r.RunTask(context.Background(), oneTurnTask, probe.TierTechnical)
		if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), tc.want) || len(recs) != 0 {
			t.Errorf("%s: recs=%d err=%v", name, len(recs), err)
		}
		if raw, _ := os.ReadDir(filepath.Join(r.Out, "raw")); len(raw) != 0 {
			t.Errorf("%s: the CLI was started: %v", name, raw)
		}
	}
}

// Whatever a command left in the CLI's folders for the next invocation to read
// is removed: only the conversation it resumes stays, and a link under either
// of its names is removed without what it points to.
func TestHandOverKeepsOnlyTheConversation(t *testing.T) {
	w, s, path := handedOver(t)
	gemini := filepath.Join(w.State(), filepath.Base(geminiDir))
	theirs := t.TempDir()
	writeIn(t, theirs, "kept", "theirs")
	for _, p := range []string{".env", "GEMINI.md", "config/mcp_config.json", "extensions/e/x.json",
		cliDir + "/settings.json", cliDir + "/.env", cliDir + "/bin/agentapi", cliDir + "/builtin/skills/s/SKILL.md",
		cliDir + "/cache/default_project_id.txt", cliDir + "/brain/id/transcript.jsonl"} {
		writeIn(t, gemini, p, "planted")
	}
	// A link under a name that is kept.
	if err := os.Symlink(theirs, filepath.Join(gemini, cliDir, "conversations")); err != nil {
		t.Fatal(err)
	}
	done, err := HandOver(w, s)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	err = filepath.WalkDir(gemini, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == gemini {
			return err
		}
		rel, err := filepath.Rel(gemini, p)
		left = append(left, rel)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{cliDir, cliDir + "/" + filepath.Base(tokenFile), cliDir + "/brain", cliDir + "/brain/id", cliDir + "/brain/id/transcript.jsonl"}
	slices.Sort(left)
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("left %q\nwant %q", left, want)
	}
	if b, err := os.ReadFile(filepath.Join(theirs, "kept")); err != nil || string(b) != "theirs" {
		t.Errorf("the link's target: %q %v", b, err)
	}
	if got, err := read(t, path); err != nil || got != string(s.copy) {
		t.Errorf("read %q %v", got, err)
	}
	if _, err := finish(t, done); err != nil {
		t.Error(err)
	}
}
