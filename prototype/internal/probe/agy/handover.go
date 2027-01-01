package agy

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"synapseos/internal/probe/claudecode"
)

// A command the agent runs is a child of the CLI, as the same user, so a
// sign-in copy left on disk is one `cat` away for the whole turn. The CLI
// reads it once, as it starts, before any request and any command (version
// 1.4.0; TestRealCLISignInHandedOver). HandOver uses that: the copy is never
// a file, only a named pipe that is gone once it has been read.
//
// This holds only while the CLI reads the file once per process: one that
// opened it again would find no file there.
//
// The pipe goes to the first process that opens it, so nothing an earlier
// turn left behind may start before the CLI's read. In the same version an
// MCP server named in the CLI's config folder does (NOTES.md): HandOver
// removes that folder.

// configDir is the CLI's config folder, under its folder in the state folder.
const configDir = "config"

// ptraceScopeFile says whether a process may attach to another of the same
// user's that is not its child. Where it may, a command can read the sign-in
// from the CLI's memory, pipe or no pipe.
const ptraceScopeFile = "/proc/sys/kernel/yama/ptrace_scope"

// checkPtraceScope refuses a machine where kernel.yama.ptrace_scope is 0, or
// is not there to be read.
func checkPtraceScope(file string) error {
	b, err := os.ReadFile(file)
	if err == nil {
		if n, aerr := strconv.Atoi(strings.TrimSpace(string(b))); aerr == nil && n >= 1 {
			return nil
		}
		err = fmt.Errorf("it is %q", strings.TrimSpace(string(b)))
	}
	return fmt.Errorf("a plan sign-in needs kernel.yama.ptrace_scope of 1 or more, so that a command the agent runs cannot read the token from the CLI's memory: %v (as root: sysctl -w kernel.yama.ptrace_scope=1; docs/agent-study-runbook.md)", err)
}

// handOverPoll is how often the pipe is tried until a reader has it.
const handOverPoll = 5 * time.Millisecond

// HandOver puts, where PrepareHome writes the sign-in copy, a named pipe that
// gives s's copy to the first process to open it and is then removed. It is
// for one invocation of the CLI: call it before each, and call done after,
// with the sandbox gone. done removes a pipe nobody opened and reports
// whether the copy was read.
//
// The state folder is the agent's to change after a turn, so the driver, which
// writes here on the host, follows no link on the way.
func HandOver(w claudecode.Workdir, s *SignIn) (done func() (bool, error), err error) {
	cli, err := realDir(w.State(), filepath.Base(geminiDir))
	if err != nil {
		return nil, err
	}
	// RemoveAll takes a link itself, never what it points to.
	if err := os.RemoveAll(filepath.Join(cli, configDir)); err != nil {
		return nil, fmt.Errorf("removing the CLI's config folder: %w", err)
	}
	dir, err := realDir(cli, filepath.Dir(tokenFile))
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, filepath.Base(tokenFile))
	// Remove takes a link itself, never what it points to.
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		return nil, fmt.Errorf("sign-in pipe: %w", err)
	}

	stop := make(chan struct{})
	type result struct {
		read bool
		err  error
	}
	served := make(chan result, 1)
	go func() {
		read, err := serveOnce(path, s.copy, stop)
		served <- result{read, err}
	}()
	return func() (bool, error) {
		close(stop)
		r := <-served
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return r.read, errors.Join(r.err, err)
		}
		return r.read, r.err
	}, nil
}

// realDir is the folder name in parent, refused when it is anything else.
func realDir(parent, name string) (string, error) {
	dir := filepath.Join(parent, name)
	info, err := os.Lstat(dir)
	if err != nil {
		return "", fmt.Errorf("sign-in folder: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder: a command replaced it", name)
	}
	return dir, nil
}

// serveOnce waits for a reader of the pipe at path, unlinks the pipe and
// writes content to that reader. It does not block in open, so stop can
// always end it, whatever became of the path.
func serveOnce(path string, content []byte, stop <-chan struct{}) (bool, error) {
	for {
		// ENXIO: no reader yet.
		fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err == nil {
			f := os.NewFile(uintptr(fd), path)
			defer f.Close()
			info, err := f.Stat()
			if err != nil || info.Mode()&fs.ModeNamedPipe == 0 {
				return false, errors.Join(err, errors.New("the sign-in pipe was replaced by something else"))
			}
			// Gone before the content is there to read.
			if err := os.Remove(path); err != nil {
				return false, err
			}
			if _, err := f.Write(content); err != nil {
				return false, fmt.Errorf("handing over the sign-in: %w", err)
			}
			return true, nil
		}
		if !errors.Is(err, syscall.ENXIO) && !errors.Is(err, syscall.EINTR) {
			// Moved or replaced: nothing is given to whatever is there now.
			return false, fmt.Errorf("sign-in pipe: %w", err)
		}
		select {
		case <-stop:
			return false, nil
		case <-time.After(handOverPoll):
		}
	}
}
