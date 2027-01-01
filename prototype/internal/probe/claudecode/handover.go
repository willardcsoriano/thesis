package claudecode

// A sign-in handed to a CLI through a named pipe that gives its content to
// the first reader and is then gone, so that it is never a file a command
// can read. The Claude and Antigravity drivers use it.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// PtraceScopeFile says whether a process may attach to another of the same
// user's that is not its child. Where it may, a command can read the sign-in
// from the CLI's memory, pipe or no pipe.
const PtraceScopeFile = "/proc/sys/kernel/yama/ptrace_scope"

// CheckPtraceScope refuses a machine where kernel.yama.ptrace_scope is 0, or
// is not there to be read.
func CheckPtraceScope(file string) error {
	b, err := os.ReadFile(file)
	if err == nil {
		if n, aerr := strconv.Atoi(strings.TrimSpace(string(b))); aerr == nil && n >= 1 {
			return nil
		}
		err = fmt.Errorf("it is %q", strings.TrimSpace(string(b)))
	}
	return fmt.Errorf("a plan sign-in needs kernel.yama.ptrace_scope of 1 or more, so that a command the agent runs cannot read the token from the CLI's memory: %v (as root: sysctl -w kernel.yama.ptrace_scope=1; docs/agent-study-runbook.md)", err)
}

// HandOverPoll is how often the pipe is tried until a reader has it.
const HandOverPoll = 5 * time.Millisecond

// PipeOnce makes a named pipe at path, in place of anything there, that gives
// content to the first process to open it and is then removed. It is for one
// run of a sandbox: call done after it, with the sandbox gone. done removes a
// pipe nobody opened and reports whether the content was read.
//
// The folder of path is the caller's to check: a link there would be followed.
func PipeOnce(path string, content []byte) (done func() (bool, error), err error) {
	// RemoveAll takes a link itself, never what it points to.
	if err := os.RemoveAll(path); err != nil {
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
		read, err := ServeOnce(path, content, stop)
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

// ServeOnce waits for a reader of the pipe at path, unlinks the pipe and
// writes content to that reader. It does not block in open, so stop can
// always end it, whatever became of the path.
func ServeOnce(path string, content []byte, stop <-chan struct{}) (bool, error) {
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
		case <-time.After(HandOverPoll):
		}
	}
}
