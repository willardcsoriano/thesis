package executor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// childEnv marks the re-executed test binary that runs a command on a
// terminal of its own.
const childEnv = "SYNAPSE_EXECUTOR_TERMINAL_CHILD"

// The child owns the pseudo-terminal as its controlling terminal, runs a
// command that turns echo off, is cancelled, and reports the echo flag.
func TestTerminalChild(t *testing.T) {
	if os.Getenv(childEnv) == "" {
		t.Skip("run by TestKilledReadDashSDoesNotLeaveEchoOff")
	}
	state := func() string {
		tm, err := unix.IoctlGetTermios(0, unix.TCGETS)
		if err != nil {
			return "ERR " + err.Error()
		}
		return fmt.Sprintf("ECHO=%v", tm.Lflag&unix.ECHO != 0)
	}
	fmt.Println("before", state())
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		// Once the command has switched echo off and is waiting for a line.
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if tm, err := unix.IoctlGetTermios(0, unix.TCGETS); err == nil && tm.Lflag&unix.ECHO == 0 {
				break
			}
		}
		cancel()
	}()
	Run(ctx, "read -s secret </dev/tty")
	fmt.Println("after", state())
}

// SIGTERM during `read -s` ends the command with the terminal's echo still
// off, since bash is killed before it can put it back. Running it, synapse
// puts it back (#362). Through a real controlling terminal, not a mock.
func TestKilledReadDashSDoesNotLeaveEchoOff(t *testing.T) {
	slave := newPty(t)

	cmd := exec.Command(os.Args[0], "-test.run=^TestTerminalChild$", "-test.v")
	cmd.Env = append(os.Environ(), childEnv+"=1")
	cmd.Stdin = slave
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("child: %v\n%s", err, out.String())
		}
	case <-time.After(30 * time.Second):
		cmd.Process.Kill()
		t.Fatalf("child did not finish:\n%s", out.String())
	}
	got := out.String()
	if !strings.Contains(got, "before ECHO=true") {
		t.Fatalf("setup: echo was not on to begin with:\n%s", got)
	}
	if !strings.Contains(got, "after ECHO=true") {
		t.Errorf("echo is still off after the killed command:\n%s", got)
	}
}

// newPty opens a pseudo-terminal and returns its slave side; both sides are
// closed when the test ends. It skips where there are none.
func newPty(t *testing.T) *os.File {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminals here: %v", err)
	}
	t.Cleanup(func() { master.Close() })
	var unlock int32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); e != 0 {
		t.Fatalf("unlocking the pseudo-terminal: %v", e)
	}
	var n uint32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n))); e != 0 {
		t.Fatalf("naming the pseudo-terminal: %v", e)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { slave.Close() })
	return slave
}

// bgEnv marks the re-executed test binaries of the background-job test: the
// session leader that owns the terminal, and the job it starts in a process
// group of its own.
const bgEnv = "SYNAPSE_EXECUTOR_TERMINAL_BG"

// TestTerminalBackgroundChild is the helper process of
// TestBackgroundRunIsNotStoppedByTheTerminalRestore: it is the session leader
// or the job, as bgEnv says, and does nothing otherwise.
func TestTerminalBackgroundChild(t *testing.T) {
	switch os.Getenv(bgEnv) {
	case "leader":
		terminalLeader(t)
	case "job":
		terminalJob()
	default:
		t.Skip("helper process only; its parent test runs it")
	}
}

// The session leader owns the terminal and is its foreground group. It starts
// the job (a background group), changes the terminal's settings while the job
// runs a command that is then cut off by its time limit, and reports whether
// the job ended or was stopped.
func terminalLeader(t *testing.T) {
	job := exec.Command(os.Args[0], "-test.run=^TestTerminalBackgroundChild$", "-test.v")
	job.Env = append(os.Environ(), bgEnv+"=job")
	job.Stdin = os.Stdin
	job.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := job.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	out.Read(buf) // "start": the job is about to run its command
	time.Sleep(500 * time.Millisecond)
	tm, err := unix.IoctlGetTermios(0, unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	tm.Lflag &^= unix.ECHO // as an editor or `stty -echo` in the foreground would
	if err := unix.IoctlSetTermios(0, unix.TCSETS, tm); err != nil {
		t.Fatal(err)
	}
	type waited struct {
		ws  syscall.WaitStatus
		err error
	}
	done := make(chan waited, 1)
	go func() {
		var ws syscall.WaitStatus
		_, err := syscall.Wait4(job.Process.Pid, &ws, syscall.WUNTRACED, nil)
		done <- waited{ws, err}
	}()
	select {
	case w := <-done:
		switch {
		case w.err != nil:
			fmt.Println("RESULT wait error", w.err)
		case w.ws.Stopped():
			fmt.Println("RESULT STOPPED by", w.ws.StopSignal())
			job.Process.Kill()
		default:
			fmt.Println("RESULT EXITED")
		}
	case <-time.After(15 * time.Second):
		fmt.Println("RESULT HUNG")
		job.Process.Kill()
	}
}

// The job runs a command that its time limit cuts off.
func terminalJob() {
	fmt.Println("start")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	Run(ctx, "sleep 30")
}

// A command cut off in a job that runs in the background, while the terminal's
// settings differ from the ones saved, must still end: writing the settings
// from a background group stops the writer with SIGTTOU, so the run never
// returned, and the settings were not synapse's to change anyway (#362,
// review of its first fix).
func TestBackgroundRunIsNotStoppedByTheTerminalRestore(t *testing.T) {
	slave := newPty(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestTerminalBackgroundChild$", "-test.v")
	cmd.Env = append(os.Environ(), bgEnv+"=leader")
	cmd.Stdin = slave
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		cmd.Process.Kill()
		t.Fatalf("leader did not finish:\n%s", out.String())
	}
	if got := out.String(); !strings.Contains(got, "RESULT EXITED") {
		t.Errorf("the background job did not end:\n%s", got)
	}
}
