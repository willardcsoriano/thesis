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
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminals here: %v", err)
	}
	defer master.Close()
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
	defer slave.Close()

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
