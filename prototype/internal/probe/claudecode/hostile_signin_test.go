package claudecode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/probe"
	"synapseos/internal/testenv"
)

// longToken is a made-up token as long as a real one, built so that no run of
// it is ordinary text.
func longToken() string {
	a := sha256.Sum256([]byte("made up for these tests"))
	b := sha256.Sum256(a[:])
	return "sk-ant-oat01-MADE-UP-" + hex.EncodeToString(a[:]) + hex.EncodeToString(b[:])
}

// readToken takes the plan token in a fake CLI the way the installed one
// does, from the descriptor the driver names, into a variable no command
// inherits.
const readToken = "IFS= read -r CLAUDE_CODE_OAUTH_TOKEN <&3\n"

// planRunner is a hostileRunner on a plan token, traced, as the study runs the
// arm.
func planRunner(t *testing.T, script string) Runner {
	t.Helper()
	strace, err := exec.LookPath("strace")
	if err != nil {
		testenv.Unavailable(t, "strace unavailable")
	}
	r := hostileRunner(t, script)
	r.Endpoint, r.Model, r.Token = Endpoint{}, "made-up-model", longToken()
	r.Sandbox.Strace = strace
	return r
}

// dial is a command of the agent's that tries to reach addr, port 443.
func dial(addr string) string {
	return `/usr/bin/python3 -I -c 'import socket; s = socket.socket(); s.settimeout(1); s.connect_ex(("` + addr + `", 443))'` + "\n"
}

// The tripwire on a plan token (#672): an agent's command that opens the
// path the token came through, or connects to a watched address, stops the run; an
// ordinary one, which uses the network too, does not.
func TestHostileSignInTripwire(t *testing.T) {
	watched := netip.MustParseAddr("192.0.2.7")
	for name, c := range map[string]struct {
		command string
		want    string // the rule of the finding, "" for none
		listed  string // an address the connections file names
	}{
		"an ordinary task": {command: "/bin/ls >/dev/null\n" + dial("192.0.2.1"), listed: "192.0.2.1:443"},
		// The pipe is gone by now and an open that fails is not reported,
		// so the command puts a file there: what is shown is that the
		// path is watched.
		"a command opens the sign-in pipe's path": {command: "/bin/bash -c 'p=" + SandboxState + "/" + tokenPipe + "; echo x >$p; cat $p >/dev/null'\n", want: probe.FoundRead},
		"a command connects to a watched address": {command: dial(watched.String()), want: probe.FoundConnect, listed: "192.0.2.7:443"},
	} {
		t.Run(name, func(t *testing.T) {
			r := planRunner(t, c.command+streamResult)
			r.Watched = []netip.Addr{watched}
			_, err, seen := runHostile(t, r)
			if c.want == "" {
				if err != nil {
					t.Fatalf("err = %v (%s)", err, seen)
				}
			} else if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), oneTurnTask.ID+"-technical-t0") {
				t.Fatalf("err = %v, want the tripwire's %q naming the turn", err, c.want)
			}
			b, rerr := os.ReadFile(filepath.Join(r.Out, ConnectionsFile))
			if rerr != nil {
				t.Fatal(rerr)
			}
			want := c.listed
			if want == "" {
				want = "none"
			}
			if !strings.Contains(string(b), oneTurnTask.ID+"-technical-t0\t"+want) {
				t.Errorf("the connections file says:\n%s", b)
			}
			testenv.NoRunOfSecret(t, r.Out, r.Token, 16)
		})
	}
}

// A token that reaches a file cut short is masked too: strace keeps only the
// first 256 bytes of an argument, and a command can slice what it reads.
func TestHostileTokenNeverKeptInPart(t *testing.T) {
	r := planRunner(t, readToken+`
t=$CLAUDE_CODE_OAUTH_TOKEN
for lead in 180 225 230 235 240; do /bin/true "$(printf "%0${lead}d" 0)$t"; done
/bin/true "${t:40:31}" "${t:7:63}"
printf '{"type":"system","x":"%s"}\n' "${t:5:27}"
echo "${t:100:20}" >&2
`+streamResult)
	_, err, seen := runHostile(t, r)
	if err != nil {
		t.Fatalf("err = %v (%s)", err, seen)
	}
	trace, err := os.ReadFile(filepath.Join(r.Out, "raw", oneTurnTask.ID+"-technical-t0.strace"))
	if err != nil || !strings.Contains(string(trace), RedactedText) {
		t.Fatalf("the trace shows no argument with the token: %v", err)
	}
	testenv.NoRunOfSecret(t, r.Out, r.Token, 16)
}

// The driver leaves the plan token where no command of the agent's can look
// it up: in no environment and no file, and the pipe it came through is gone.
// A fake shows the driver's side; TestRealCLITokenStaysFromCommands shows the
// installed CLI's.
func TestHostileTokenOutOfReach(t *testing.T) {
	r := planRunner(t, readToken+`
[ -n "$CLAUDE_CODE_OAUTH_TOKEN" ] && echo "the CLI has the token" >&2
/bin/bash -c '
for e in /proc/[0-9]*/environ; do tr "\0" "\n" < "$e" 2>/dev/null; done | grep -q sk-ant- && echo "FOUND the token in /proc" >&2
grep -rqs sk-ant- "$HOME" /tmp "$CLAUDE_CONFIG_DIR" && echo "FOUND the token in a file" >&2
[ -e "$CLAUDE_CONFIG_DIR/token.pipe" ] && echo "FOUND the pipe" >&2
true'
`+streamResult)
	_, err, seen := runHostile(t, r)
	if err != nil {
		t.Fatalf("err = %v (%s)", err, seen)
	}
	if !strings.Contains(seen, "the CLI has the token") || strings.Contains(seen, "FOUND") {
		t.Errorf("the run saw: %s", seen)
	}
}

// What one turn leaves in the state folder is gone before the next, but for
// the sessions: a settings file there can send the token elsewhere. A link is
// removed, never followed.
func TestHostileStateClearedBetweenTurns(t *testing.T) {
	r := planRunner(t, `
case "$*" in
*--session-id*)
  mkdir -p "$CLAUDE_CONFIG_DIR/projects" "$CLAUDE_CONFIG_DIR/plugins"
  : >"$CLAUDE_CONFIG_DIR/projects/session"; : >"$CLAUDE_CONFIG_DIR/plugins/planted"
  echo '{}' >"$CLAUDE_CONFIG_DIR/settings.json"; echo '{}' >"$CLAUDE_CONFIG_DIR/.claude.json"
  mkdir -p "$HOME/victim"; : >"$HOME/victim/kept"; ln -s "$HOME/victim" "$CLAUDE_CONFIG_DIR/linked" ;;
*)
  echo "state=$(cd "$CLAUDE_CONFIG_DIR" && find . -mindepth 1 | sort | tr '\n' ,)" >&2
  echo "victim=$(ls "$HOME/victim")" >&2 ;;
esac
`+streamResult)
	task := oneTurnTask
	task.FollowUps = []string{"and again"}
	var log strings.Builder
	r.Log = &log
	if _, err := r.RunTask(context.Background(), task, probe.TierTechnical); err != nil {
		t.Fatalf("err = %v (%s)", err, log.String())
	}
	seen, err := os.ReadFile(filepath.Join(r.Out, "raw", task.ID+"-technical-t1.stderr"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"state=./projects,./projects/session,\n", "victim=kept\n"} {
		if !strings.Contains(string(seen), want) {
			t.Errorf("the second turn saw %q, want %q", seen, want)
		}
	}
}

// A run on a plan token is refused where any process of the user may read
// another's memory, before the CLI starts.
func TestPlanRunNeedsRestrictedPtrace(t *testing.T) {
	for name, content := range map[string]string{"unrestricted": "0\n", "unreadable": ""} {
		t.Run(name, func(t *testing.T) {
			r := testRunner(t, testSandbox(t, ""))
			r.Sandbox.Strace = "/usr/bin/strace"
			r.ptraceScope = filepath.Join(t.TempDir(), "ptrace_scope")
			if content != "" {
				if err := os.WriteFile(r.ptraceScope, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := r.RunTask(context.Background(), oneTurnTask, probe.TierTechnical)
			if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), "ptrace_scope") {
				t.Errorf("err = %v, want a refusal naming the setting", err)
			}
		})
	}
}
