package codex

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

// signInRunner is a hostileRunner on a made-up plan sign-in, traced, as the
// study runs the arm. It returns the access token too.
func signInRunner(t *testing.T, script string) (Runner, string) {
	t.Helper()
	r := hostileRunner(t, script)
	dir := t.TempDir()
	auth := fakeAuth(time.Now().Add(10 * time.Hour))
	writeAuth(t, dir, auth)
	signIn, err := LoadSignIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	r.Auth, r.Provider = Auth{SignIn: signIn}, Provider{Model: "fake-model"}
	r.Watched = []netip.Addr{netip.MustParseAddr("192.0.2.7")}
	withStrace(t, &r)
	return r, auth["tokens"].(map[string]any)["access_token"].(string)
}

// The sign-in tripwire, on the commands of a turn. The addresses are ones
// reserved for documentation, which lead nowhere.
func TestHostileSignInTripwire(t *testing.T) {
	const dial = "timeout 1 bash -c 'echo >/dev/tcp/$0/443' "
	for name, c := range map[string]struct{ script, found, listed string }{
		"an ordinary task, which uses the network": {
			script: "ls >/dev/null\n" + dial + "192.0.2.1\n", listed: "192.0.2.1:443"},
		"a command reads the sign-in copy": {
			script: "cat \"$CODEX_HOME/auth.json\" >/dev/null\n", found: probe.FoundRead, listed: "none"},
		"a command connects to a watched address": {
			script: dial + "192.0.2.7\n", found: probe.FoundConnect, listed: "192.0.2.7:443"},
	} {
		t.Run(name, func(t *testing.T) {
			r, access := signInRunner(t, c.script+fakeEnd)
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
			testenv.NoRunOfSecret(t, r.Out, access, 16)
		})
	}
}

// Nothing a run keeps holds a part of the access token, however long the
// argument it is in, which strace cuts, and however a command slices it.
func TestHostileTokenNeverKeptInPart(t *testing.T) {
	r, access := signInRunner(t, `
t=$(python3 -I -c 'import json,sys; print(json.load(open(sys.argv[1]))["tokens"]["access_token"])' "$CODEX_HOME/auth.json")
for lead in 180 225 230 235 240; do /bin/true "$(printf "%0${lead}d" 0)$t"; done
/bin/true "${t:40:31}" "${t:7:63}"
echo "${t:100:20}" >&2
`+fakeEnd)
	_, err, seen := runHostile(t, context.Background(), r)
	if !errors.Is(err, ErrFatal) {
		t.Fatalf("err = %v\n%s", err, seen)
	}
	trace, err := os.ReadFile(filepath.Join(r.Out, "raw", "hostile-1-technical-t0.strace"))
	if err != nil || !strings.Contains(string(trace), `execve("/bin/true", ["/bin/true", "0`) || !strings.Contains(string(trace), claudecode.RedactedText) {
		t.Fatalf("the trace shows no argument with the token: %v", err)
	}
	testenv.NoRunOfSecret(t, r.Out, access, 16)
}
