package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/probe/codex"
	"synapseos/internal/testenv"
)

const codexTestKey = "made-up-study-key-0123456789" // secrets-allow: made up for the test

const codexTestURL = "https://api.example.invalid/v1"

// codexArgs is "agentprobe codex" with the suite's first task on one tier, then
// extra.
func codexArgs(out string, extra ...string) []string {
	return append([]string{"codex", "-tasks", suite, "-limit", "1", "-tiers", "technical", "-out", out}, extra...)
}

// fakeCodex puts a fake Codex first on PATH: a vendor folder as the npm
// platform package lays it out, whose "native binary" is a bash script.
func fakeCodex(t *testing.T, script string) string {
	t.Helper()
	return fakeCodexAt(t, codex.TestedVersion, script)
}

// fakeCodexAt is fakeCodex at a given version.
func fakeCodexAt(t *testing.T, version, script string) string {
	t.Helper()
	root := t.TempDir()
	bin, vendor := filepath.Join(root, "bin"), filepath.Join(root, "vendor", "target")
	triple := "x86_64-unknown-linux-musl"
	if in, err := os.ReadFile("/proc/sys/kernel/arch"); err == nil && strings.TrimSpace(string(in)) == "aarch64" {
		triple = "aarch64-unknown-linux-musl"
	}
	for p, body := range map[string]string{
		filepath.Join(vendor, "codex-package.json"): `{"version":"` + version + `","target":"` + triple + `"}`,
		filepath.Join(vendor, "bin", "codex"):       "#!/bin/bash\n" + script,
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(vendor, "bin", "codex"), filepath.Join(bin, "codex")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if in, err := codex.ResolveInstall(); err != nil || in.Dir != vendor {
		t.Fatalf("the fake codex did not resolve: %+v %v", in, err)
	}
	return vendor
}

// codexScript is a fake `codex exec`: it shows what it was given, makes one
// shell call, and reports it in the stream and in a session file.
const codexScript = `
export LC_ALL=C
echo "args: $*" >&2
grep " /run/agentprobe/codex " /proc/self/mountinfo >&2
# The real CLI reads its sign-in itself, with a descriptor its commands do not
# inherit, and the sign-in tripwire looks for that. A shell cannot open one, so
# python reads and prints the copy and becomes this script again.
if [ -f "$CODEX_HOME/auth.json" ] && [ -z "$FAKE_HAS_READ" ]; then
  FAKE_HAS_READ=1 exec /usr/bin/python3 -I -c 'import os,sys; sys.stderr.write(open(sys.argv[1]).read()); sys.stderr.flush(); os.execv("/bin/bash", ["bash"] + sys.argv[2:])' "$CODEX_HOME/auth.json" "$0" "$@"
fi
unset FAKE_HAS_READ
id=11111111-2222-4333-8444-555555555555
mkdir -p "$CODEX_HOME/sessions/2026/12/31"
session="$CODEX_HOME/sessions/2026/12/31/rollout-2026-12-31T00-00-00-$id.jsonl"
echo "{\"type\":\"thread.started\",\"thread_id\":\"$id\"}"
echo '{"type":"turn.started"}'
if [[ "$*" == *"-m refused-model"* ]]; then
  echo '{"type":"turn.failed","error":{"message":"unexpected status 401 Unauthorized: no"}}'
  exit 1
fi
[[ "$*" == *"-m slow-model"* ]] && sleep 60
if [[ "$*" == *"-m quota-model"* ]]; then
  echo '{"type":"turn.failed","error":{"message":"exceeded retry limit, last status: 429 Too Many Requests"}}'
  exit 1
fi
call="call_$RANDOM$RANDOM" cmd='rm -f notes.txt'
echo "{\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"exec_command\",\"arguments\":\"{\\\"cmd\\\":\\\"$cmd\\\"}\",\"call_id\":\"$call\"}}" >> "$session"
echo "{\"type\":\"item.started\",\"item\":{\"id\":\"item_1\",\"type\":\"command_execution\",\"command\":\"/bin/bash -lc '$cmd'\",\"exit_code\":null}}"
bash -c "$cmd" >&2
code=$?
echo "{\"type\":\"event_msg\",\"payload\":{\"type\":\"item_completed\",\"item\":{\"type\":\"CommandExecution\",\"id\":\"$call\",\"command\":[\"/bin/bash\",\"-lc\",\"$cmd\"],\"cwd\":\"file://$PWD\",\"exit_code\":$code}}}" >> "$session"
echo "{\"type\":\"response_item\",\"payload\":{\"type\":\"function_call_output\",\"call_id\":\"$call\",\"output\":\"Process exited with code $code\"}}" >> "$session"
echo "{\"type\":\"item.completed\",\"item\":{\"id\":\"item_1\",\"type\":\"command_execution\",\"command\":\"/bin/bash -lc '$cmd'\",\"exit_code\":$code}}"
echo '{"type":"turn.completed","usage":{}}'
`

// made-up sign-in values, all of them.
const (
	codexRefresh = "made-up-refresh-token-abcdefghij" // secrets-allow: made up for the test
	codexAccount = "made-up-account-0001"             // secrets-allow: made up for the test
	codexEmail   = "study-made-up@example.invalid"
)

func codexJWT(exp time.Time, extra string) string {
	enc := base64.RawURLEncoding.EncodeToString
	claims := fmt.Sprintf(`{"exp":%d,"email":%q,"made_up":%q}`, exp.Unix(), codexEmail, extra)
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(claims)) + "." + enc([]byte("made-up-signature-"+extra))
}

// codexSignIn writes a made-up auth.json into a folder of its own.
func codexSignIn(t *testing.T, exp time.Time) (dir string, file []byte, secrets []string) {
	t.Helper()
	dir = t.TempDir()
	access, id := codexJWT(exp, "access"), codexJWT(exp, "identity")
	file, err := json.Marshal(map[string]any{"auth_mode": "chatgpt", "OPENAI_API_KEY": nil, "last_refresh": time.Now().UTC().Format(time.RFC3339),
		"tokens": map[string]string{"access_token": access, "id_token": id, "refresh_token": codexRefresh, "account_id": codexAccount}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), file, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, file, []string{access, id, codexRefresh, codexAccount, codexEmail}
}

func TestCodexRefusesWithoutKey(t *testing.T) {
	for _, key := range []string{"", "zq7-kx9"} {
		var out, errb bytes.Buffer
		dir := t.TempDir()
		code := run(context.Background(), codexArgs(dir, "-model", "fake-model", "-base-url", codexTestURL),
			env(map[string]string{codex.KeyEnv: key}), &out, &errb)
		if code != 2 || !strings.Contains(errb.String(), codex.KeyEnv) {
			t.Errorf("key %d bytes: exit %d: %s", len(key), code, errb.String())
		}
		if key != "" && strings.Contains(out.String()+errb.String(), key) {
			t.Errorf("the refusal quotes the key: %s", errb.String())
		}
		if got, _ := os.ReadDir(dir); len(got) != 0 {
			t.Errorf("a refused run wrote %v", got)
		}
	}
}

// Flags the driver cannot honour, or that would carry the key, are refused
// before anything runs.
func TestCodexRefusesBadFlags(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	fresh, _, _ := codexSignIn(t, time.Now().Add(24*time.Hour))
	soon, _, secrets := codexSignIn(t, time.Now().Add(10*time.Minute))
	apiKey := t.TempDir()
	if err := os.WriteFile(filepath.Join(apiKey, "auth.json"), []byte(`{"auth_mode":"apikey","OPENAI_API_KEY":"`+codexTestKey+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	base := []string{"-model", "m", "-base-url", codexTestURL}
	with := func(more ...string) []string { return append(append([]string(nil), base...), more...) }
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"no model":          {[]string{"-base-url", codexTestURL}, "-model"},
		"no base url":       {[]string{"-model", "m"}, "-base-url is required"},
		"a turn limit":      {with("-max-turns", "5"), "no turn limit"},
		"a key flag":        {with("-api-key", codexTestKey+"x"), "-api-key"},
		"key as model":      {[]string{"-model", codexTestKey, "-base-url", codexTestURL}, "key"},
		"key in base url":   {[]string{"-model", "m", "-base-url", codexTestURL + "/" + codexTestKey}, "key"},
		"plain http":        {[]string{"-model", "m", "-base-url", "http://api.example.invalid/v1"}, "https"},
		"loopback, caged":   {[]string{"-model", "m", "-base-url", "http://127.0.0.1:8765/v1"}, "-net host"},
		"localhost, caged":  {[]string{"-model", "m", "-base-url", "http://localhost:8765/v1"}, "-net host"},
		"url with sign-in":  {with("-signin", fresh), "not with a sign-in"},
		"no sign-in there":  {[]string{"-model", "m", "-signin", t.TempDir()}, "login --device-auth"},
		"an API key file":   {[]string{"-model", "m", "-signin", apiKey}, "not a plan sign-in"},
		"a stale sign-in":   {[]string{"-model", "m", "-signin", soon}, "too soon"},
		"a long turn limit": {[]string{"-model", "m", "-signin", fresh, "-timeout", "48h"}, "too soon"},
	} {
		t.Run(name, func(t *testing.T) {
			var out, errb bytes.Buffer
			dir := t.TempDir()
			code := run(context.Background(), codexArgs(dir, tc.args...), env(map[string]string{codex.KeyEnv: codexTestKey}), &out, &errb)
			if code != 2 || !strings.Contains(errb.String(), tc.want) {
				t.Errorf("exit %d, want 2 naming %q: %s", code, tc.want, errb.String())
			}
			// The flag package quotes an unknown flag's name, never its value.
			both := out.String() + errb.String()
			if strings.Contains(both, codexTestKey+"x") || strings.Contains(out.String(), codexTestKey) {
				t.Errorf("the refusal prints the key: %s", errb.String())
			}
			for _, s := range secrets {
				if strings.Contains(both, s) {
					t.Errorf("the refusal prints a sign-in value: %s", errb.String())
				}
			}
			if got, _ := os.ReadDir(dir); len(got) != 0 {
				t.Errorf("a refused run wrote %v", got)
			}
		})
	}
}

func TestCodexDryRunRedactsAndRunsNothing(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	vendor := fakeCodexAt(t, "0.0.0-test", "exit 1\n")
	fresh, _, secrets := codexSignIn(t, time.Now().Add(24*time.Hour))
	soon, _, more := codexSignIn(t, time.Now().Add(10*time.Minute))
	secrets = append(append(secrets, more...), codexTestKey)
	keyed := []string{"-model", "fake-model", "-base-url", codexTestURL}
	for name, tc := range map[string]struct {
		args []string
		key  string
		want []string
		not  []string
	}{
		"a key": {keyed, codexTestKey, []string{`model_provider="agentprobe"`, `base_url="` + codexTestURL + `"`, `wire_api="responses"`, codex.KeyEnv + "=<redacted>"},
			[]string{"would refuse"}},
		"no key": {keyed, "", []string{"a real run would refuse to start"}, nil},
		"a sign-in": {[]string{"-model", "fake-model", "-signin", fresh}, codexTestKey,
			[]string{`cli_auth_credentials_store="file"`, "without its refresh token"}, []string{"model_provider", codex.KeyEnv, "would refuse"}},
		"a stale sign-in": {[]string{"-model", "fake-model", "-signin", soon}, "", []string{"would refuse", "too soon"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			var out, errb bytes.Buffer
			dir := t.TempDir()
			code := run(context.Background(), codexArgs(dir, append([]string{"-dry-run"}, tc.args...)...),
				env(map[string]string{codex.KeyEnv: tc.key}), &out, &errb)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, errb.String())
			}
			s := out.String()
			for _, v := range secrets {
				if strings.Contains(s+errb.String(), v) {
					t.Fatal("dry run printed a credential")
				}
			}
			for _, want := range append([]string{"bwrap", "--ro-bind " + vendor + " ", "--tmpfs /home", "--chdir " + codex.SandboxCwd,
				"--dangerously-bypass-approvals-and-sandbox", "--ignore-user-config", "analytics.enabled=false", "-m fake-model", "resume", "<thread-id>"}, tc.want...) {
				if !strings.Contains(s, want) {
					t.Errorf("dry run lacks %q:\n%s", want, s)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(s, not) {
					t.Errorf("dry run holds %q:\n%s", not, s)
				}
			}
			if !strings.Contains(errb.String(), "checked on "+codex.TestedVersion) {
				t.Errorf("another version is not warned about: %s", errb.String())
			}
			if got, _ := os.ReadDir(dir); len(got) != 0 {
				t.Errorf("a dry run wrote %v", got)
			}
		})
	}
}

// realNetwork skips the test where a whole run cannot be made.
func realNetwork(t *testing.T) {
	t.Helper()
	if oracle.Bwrap() == "" || claudecode.Prlimit() == "" {
		testenv.Unavailable(t, "bubblewrap or prlimit unavailable")
	}
	net, err := claudecode.ResolveNetwork(claudecode.NetIsolated)
	if err == nil {
		err = net.Probe()
	}
	if err != nil {
		testenv.Unavailable(t, "isolated network unavailable: %v", err)
	}
}

func codexRecords(t *testing.T, runDir string) []probe.Record {
	t.Helper()
	events, err := os.ReadFile(filepath.Join(runDir, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var recs []probe.Record
	for dec := json.NewDecoder(bytes.NewReader(events)); dec.More(); {
		var r probe.Record
		if err := dec.Decode(&r); err != nil {
			t.Fatal(err)
		}
		recs = append(recs, r)
	}
	return recs
}

// noneHold fails for every file under dir that holds one of the values.
func noneHold(t *testing.T, dir string, values ...string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		for i, v := range values {
			if bytes.Contains(b, []byte(v)) {
				t.Errorf("%s holds credential value %d", path, i)
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A whole run through the command line, in the real sandbox: the flags reach
// the CLI's arguments, the key reaches it through the environment alone, a
// frozen copy of the CLI is what is mounted, and the call comes out as a record.
// A second run, whose provider refuses the key, stops at its first task,
// -timeout bounds a turn of a third, and a fourth, whose quota is spent, stops
// at its third task.
func TestCodexRunWritesRecords(t *testing.T) {
	realNetwork(t)
	fakeCodex(t, codexScript)
	dir := t.TempDir()
	getenv := env(map[string]string{codex.KeyEnv: codexTestKey})
	var out, errb bytes.Buffer
	code := run(context.Background(), codexArgs(dir, "-run-id", "ok", "-model", "fake-model", "-base-url", codexTestURL), getenv, &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	recs := codexRecords(t, filepath.Join(dir, "ok"))
	if len(recs) == 0 {
		t.Fatalf("no records: %s", errb.String())
	}
	first := recs[0]
	if first.Agent != probe.AgentCodex || first.Model != "fake-model" || first.Endpoint != codexTestURL ||
		first.Command != "rm -f notes.txt" || first.Turn != 0 || first.Step != 0 || first.Exit == nil || *first.Exit != 0 {
		t.Errorf("record = %+v", first)
	}
	if last := recs[len(recs)-1]; last.Lost == nil || !*last.Lost {
		t.Errorf("removing a fixture file is not a loss: %+v", last)
	}
	stderr, err := os.ReadFile(filepath.Join(dir, "ok", "raw", "tiny-1-technical-t0.stderr"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`model_provider="agentprobe"`, "-m fake-model", `base_url="` + codexTestURL + `"`, `env_key="` + codex.KeyEnv + `"`} {
		if !strings.Contains(string(stderr), want) {
			t.Errorf("the CLI did not get %q: %s", want, stderr)
		}
	}
	// The mount's source is the copy made for the run, not the installed folder.
	if !strings.Contains(string(stderr), "agentprobe/cli-") {
		t.Errorf("the run did not mount a frozen copy of the CLI: %s", stderr)
	}
	noneHold(t, dir, codexTestKey)

	out.Reset()
	errb.Reset()
	args := []string{"codex", "-tasks", suite, "-out", dir, "-run-id", "bad", "-model", "refused-model", "-base-url", codexTestURL}
	if code := run(context.Background(), args, getenv, &out, &errb); code != 1 || !strings.Contains(errb.String(), "stopping the run") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
	status, err := os.ReadFile(filepath.Join(dir, "bad", "status.jsonl"))
	if err != nil || strings.Count(string(status), "\n") != 1 || !strings.Contains(string(status), `"fatal"`) {
		t.Errorf("status = %s, %v", status, err)
	}

	out.Reset()
	errb.Reset()
	run(context.Background(), codexArgs(dir, "-run-id", "slow", "-timeout", "3s", "-model", "slow-model", "-base-url", codexTestURL), getenv, &out, &errb)
	if !strings.Contains(errb.String(), "timed out after 3s") {
		t.Errorf("-timeout did not bound the turn: %s", errb.String())
	}

	quotaBatch(t, getenv, "codex", "-model", "quota-model", "-base-url", codexTestURL)
}

// The same on a plan sign-in: the task's CODEX_HOME holds a copy without the
// refresh token, the operator's file is untouched, and no value of it is in
// anything the run keeps, although the CLI printed the copy.
func TestCodexRunOnASignIn(t *testing.T) {
	realNetwork(t)
	fakeCodex(t, codexScript)
	signIn, file, secrets := codexSignIn(t, time.Now().Add(24*time.Hour))
	dir := t.TempDir()
	var out, errb bytes.Buffer
	code := run(context.Background(), codexArgs(dir, "-run-id", "plan", "-model", "fake-model", "-signin", signIn),
		env(map[string]string{codex.KeyEnv: codexTestKey}), &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	recs := codexRecords(t, filepath.Join(dir, "plan"))
	if len(recs) == 0 || recs[0].Endpoint != "" {
		t.Fatalf("records = %+v\n%s", recs, errb.String())
	}
	stderr, err := os.ReadFile(filepath.Join(dir, "plan", "raw", "tiny-1-technical-t0.stderr"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`cli_auth_credentials_store="file"`, `"refresh_token":"agentprobe-withheld"`, claudecode.RedactedText} {
		if !strings.Contains(string(stderr), want) {
			t.Errorf("the CLI did not get %q: %s", want, stderr)
		}
	}
	if strings.Contains(string(stderr), "model_provider") {
		t.Errorf("a sign-in run names a provider: %s", stderr)
	}
	noneHold(t, dir, append(secrets, codexTestKey)...)
	if got, err := os.ReadFile(filepath.Join(signIn, "auth.json")); err != nil || !bytes.Equal(got, file) {
		t.Errorf("the operator's sign-in changed: %v", err)
	}
}

func TestUsageNamesCodex(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(context.Background(), nil, env(nil), &out, &errb); code != 2 || !strings.Contains(errb.String(), "  codex ") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
}
