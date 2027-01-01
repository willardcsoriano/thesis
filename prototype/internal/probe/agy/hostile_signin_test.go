package agy

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

// signInRunner is a fake CLI on a made-up plan sign-in, traced, as the study
// runs the arm. The fake reads its copy once, closed on exec, as the CLI
// does, and then is a shell running script; early is a command it starts
// before it reads, which is what a program left behind by an earlier turn
// would be.
func signInRunner(t *testing.T, early, script string) Runner {
	t.Helper()
	signIn, err := LoadSignIn(signInFolder(t, time.Now().Add(time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	r := testRunner(t, realSandbox(t, fmt.Sprintf(`#!/usr/bin/python3
import os, subprocess, sys
early = %q
if early:
    subprocess.run(["bash", "-c", early])
try:
    open(%q).close()
except FileNotFoundError:
    pass
os.execv("/bin/bash", ["bash", "-c", %q, "agy"] + sys.argv[1:])
`, early, geminiDir+"/"+tokenFile, prelude+script)))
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
