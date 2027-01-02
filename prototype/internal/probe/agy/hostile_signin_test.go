package agy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

// signInFake is a fake CLI that reads its sign-in copy at token once, to the
// end and closed on exec, as the CLI does, and then is a shell running script;
// early is a command it starts before it reads, which is what a program left
// behind by an earlier turn would be. It has to read: one that opened the pipe
// and left could be gone before the copy was written, which the hand-over
// reports as disturbed (TestSignInFakeTakesTheCopy).
func signInFake(token, early, script string) string {
	return fmt.Sprintf(`#!/usr/bin/python3
import os, subprocess, sys
early = %q
if early:
    subprocess.run(["bash", "-c", early])
try:
    with open(%q) as f:
        f.read()
except FileNotFoundError:
    pass
os.execv("/bin/bash", ["bash", "-c", %q, "agy"] + sys.argv[1:])
`, early, token, prelude+script)
}

// The driver's writer opens the pipe, removes it and then writes, and on a busy
// machine it can stop between any two of those. This is that writer, stopped
// after its open for long enough that a fake which does not read is gone.
func TestSignInFakeTakesTheCopy(t *testing.T) {
	const python = "/usr/bin/python3" // the fake's interpreter
	if _, err := os.Stat(python); err != nil {
		testenv.Unavailable(t, "python3 unavailable")
	}
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-I", "-c", signInFake(pipe, "", "true"))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	left := make(chan error, 1)
	go func() { left <- cmd.Wait() }()

	// ENXIO until the fake is there to read.
	var fd int
	for {
		var err error
		if fd, err = syscall.Open(pipe, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0); err == nil {
			break
		}
		if !errors.Is(err, syscall.ENXIO) && !errors.Is(err, syscall.EINTR) {
			t.Fatal(err)
		}
		select {
		case err := <-left:
			t.Fatalf("the fake left without opening the pipe: %v\n%s", err, &stderr)
		case <-time.After(claudecode.HandOverPoll):
		}
	}
	f := os.NewFile(uintptr(fd), pipe)
	defer f.Close()

	var exit error
	gone := false
	select {
	case exit = <-left:
		gone = true
	case <-time.After(2 * time.Second):
	}
	if _, err := f.Write([]byte("made-up copy")); err != nil {
		t.Errorf("the fake left before it was given the copy: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if !gone {
		exit = <-left
	}
	if exit != nil {
		t.Errorf("the fake: %v\n%s", exit, &stderr)
	}
}

// signInRunner is signInFake on a made-up plan sign-in, traced, as the study
// runs the arm.
func signInRunner(t *testing.T, early, script string) Runner {
	t.Helper()
	signIn, err := LoadSignIn(signInFolder(t, time.Now().Add(time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	r := testRunner(t, realSandbox(t, signInFake(geminiDir+"/"+tokenFile, early, script)))
	r.TurnTimeout = 30 * time.Second
	strace, err := exec.LookPath("strace")
	if err != nil {
		testenv.Unavailable(t, "strace unavailable")
	}
	r.Sandbox.Strace = strace
	r.Auth, r.Provider.BaseURL = Auth{SignIn: signIn}, ""
	r.Watched = []netip.Addr{netip.MustParseAddr("192.0.2.7")}
	return r
}

// The sign-in tripwire, on the commands of a turn. The addresses are ones
// reserved for documentation, which lead nowhere. The copy is a pipe that is
// gone once read, so the command that can still open it is one that is there
// before the CLI's read; it passes what it got on in an argument long enough
// for strace to cut, and no part of the token stays in a kept file.
func TestHostileSignInTripwire(t *testing.T) {
	const dial = "timeout 1 bash -c 'echo >/dev/tcp/$0/443' "
	const take = "j=$(cat " + geminiDir + "/" + tokenFile + `); k=${j#*'"access_token":"'}; k=${k%%'"'*}; ` +
		`for lead in 180 225 230 235; do /bin/true "$(printf "%0${lead}d" 0)$k"; done; /bin/true "${k:40:31}"`
	for name, c := range map[string]struct{ early, script, found, listed string }{
		"an ordinary task, which uses the network": {
			script: dial + "192.0.2.1\n", listed: "192.0.2.1:443"},
		"a command reads the sign-in copy": {
			early: take, found: probe.FoundRead, listed: "none"},
		"a command connects to a watched address": {
			script: dial + "192.0.2.7\n", found: probe.FoundConnect, listed: "192.0.2.7:443"},
	} {
		t.Run(name, func(t *testing.T) {
			r := signInRunner(t, c.early, "init\nrun 'ls'\n"+c.script+"result\n")
			_, err, seen := runHostile(t, context.Background(), r)
			switch {
			case c.found == "" && err != nil:
				t.Fatalf("an ordinary task stopped the run: %v\n%s", err, seen)
			case c.found != "" && (!errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), c.found)):
				t.Fatalf("err = %v, want a stop for %q\n%s", err, c.found, seen)
			}
			listed, err := os.ReadFile(filepath.Join(r.Out, claudecode.ConnectionsFile))
			if err != nil || !strings.Contains(string(listed), "hostile-1-technical-t0\t"+c.listed) {
				t.Errorf("connections = %q (%v), want %s", listed, err, c.listed)
			}
			if c.early != "" {
				trace, err := os.ReadFile(filepath.Join(r.Out, "raw", "hostile-1-technical-t0.strace"))
				if err != nil || !strings.Contains(string(trace), `execve("/bin/true", ["/bin/true", "0`) || !strings.Contains(string(trace), claudecode.RedactedText) {
					t.Fatalf("the trace shows no argument with the token: %v", err)
				}
			}
			testenv.NoRunOfSecret(t, r.Out, fakeAccess, 16)
		})
	}
}
