package effects

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A popt file that is not a regular file, or is too long, asks without being
// read: opening a FIFO there would block the analysis until a writer came.
func TestUnreadablePoptFileAsks(t *testing.T) {
	for name, place := range map[string]func(t *testing.T, path string){
		"fifo": func(t *testing.T, path string) {
			mkfifo(t, path)
		},
		"link to a fifo": func(t *testing.T, path string) {
			mkfifo(t, path+".pipe")
			symlink(t, path+".pipe", path)
		},
		"link to a device": func(t *testing.T, path string) {
			symlink(t, "/dev/null", path)
		},
		"directory": func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
		},
		"socket": func(t *testing.T, path string) {
			l, err := net.Listen("unix", path)
			if err != nil {
				t.Skipf("no unix socket here: %v", err)
			}
			t.Cleanup(func() { l.Close() })
		},
		"too long": func(t *testing.T, path string) {
			// Every line names another program, so only the length can ask.
			line := "grep alias -x -i\n"
			if err := os.WriteFile(path, []byte(strings.Repeat(line, poptLimit/len(line)+1)), 0o644); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := shortTempDir(t)
			t.Setenv("HOME", home)
			place(t, filepath.Join(home, ".popt"))
			asksWithoutRunning(t, New(t.TempDir()))
		})
	}
}

// The process's HOME and POSIX variables and the analysis's own both count.
func TestPoptReadsBothEnvironments(t *testing.T) {
	aliased := t.TempDir()
	if err := os.WriteFile(filepath.Join(aliased, ".popt"), []byte("rsync alias -n -a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plain := t.TempDir()
	for name, tc := range map[string]struct {
		process string
		own     []string
	}{
		"alias under the analysis's HOME": {plain, []string{"HOME=" + aliased}},
		"alias under the process's HOME":  {aliased, []string{"HOME=" + plain}},
		"POSIXLY_CORRECT in the analysis": {plain, []string{"HOME=" + plain, "POSIXLY_CORRECT="}},
		"POSIX_ME_HARDER in the analysis": {plain, []string{"HOME=" + plain, "POSIX_ME_HARDER=1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", tc.process)
			a := New(t.TempDir())
			a.Env = tc.own
			asksWithoutRunning(t, a)
		})
	}
}

// An alias for another program leaves rsync to its dry run.
func TestPoptAliasForAnotherProgramDoesNotAsk(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, ".popt"), []byte("grep alias -x -i\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var ran [][]string
	a := New(t.TempDir())
	a.Run = recorder(&ran)
	a.Analyze(context.Background(), "rsync -a dir_a/ dir_c/")
	if len(ran) == 0 {
		t.Error("no dry run")
	}
}

func asksWithoutRunning(t *testing.T, a *Analyzer) {
	t.Helper()
	var ran [][]string
	a.Run = recorder(&ran)
	done := make(chan Class, 1)
	go func() { done <- a.Analyze(context.Background(), "rsync -a dir_a/ dir_c/").Verdict().Class }()
	select {
	case got := <-done:
		if got != Unrecoverable {
			t.Errorf("%s, want %s", got, Unrecoverable)
		}
		if len(ran) > 0 {
			t.Errorf("ran %q", ran)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the analysis did not return")
	}
}

// shortTempDir keeps a socket's path within the limit a unix address has.
func shortTempDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "popt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func mkfifo(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	// A reader left blocked on it by a failing case is let go.
	t.Cleanup(func() {
		if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
	})
}

func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}
