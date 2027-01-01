package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/agy"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

const agyTestKey = "made-up-study-key-0123456789"

// agyArgs is "agentprobe agy" with the suite's first task on one tier, then
// extra.
func agyArgs(out string, extra ...string) []string {
	return append([]string{"agy", "-tasks", suite, "-limit", "1", "-tiers", "technical", "-out", out}, extra...)
}

// onPath puts a folder holding an "agy" made by build first on PATH, and
// returns that file.
func onPath(t *testing.T, build func(path string)) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "agy")
	build(p)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return p
}

// fakeAgy builds testdata/fakeagy as the "agy" on PATH.
func fakeAgy(t *testing.T) string {
	t.Helper()
	return fakeAgyAt(t, agy.TestedVersion)
}

// fakeAgyAt is fakeAgy reporting a given version.
func fakeAgyAt(t *testing.T, version string) string {
	t.Helper()
	return onPath(t, func(p string) {
		cmd := exec.Command("go", "build", "-ldflags", "-X main.version="+version, "-o", p, "testdata/fakeagy/main.go")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("building the fake agy: %v: %s", err, b)
		}
	})
}

func TestAgyRefusesWithoutKey(t *testing.T) {
	for _, key := range []string{"", "zq7-kx9"} {
		var out, errb bytes.Buffer
		dir := t.TempDir()
		code := run(context.Background(), agyArgs(dir, "-model", "fake-model"), env(map[string]string{agy.KeyEnv: key}), &out, &errb)
		if code != 2 || !strings.Contains(errb.String(), agy.KeyEnv) {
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
func TestAgyRefusesBadFlags(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"no model":         {nil, "-model"},
		"a turn limit":     {[]string{"-model", "m", "-max-turns", "5"}, "no turn limit"},
		"a key flag":       {[]string{"-model", "m", "-api-key", agyTestKey + "x"}, "-api-key"},
		"key as model":     {[]string{"-model", agyTestKey}, "key"},
		"key in base url":  {[]string{"-model", "m", "-base-url", "https://api.example.invalid/" + agyTestKey}, "key"},
		"plain http":       {[]string{"-model", "m", "-base-url", "http://api.example.invalid"}, "https"},
		"loopback, caged":  {[]string{"-model", "m", "-base-url", "http://127.0.0.1:8765"}, "-net host"},
		"localhost, caged": {[]string{"-model", "m", "-base-url", "http://localhost:8765"}, "-net host"},
	} {
		t.Run(name, func(t *testing.T) {
			var out, errb bytes.Buffer
			dir := t.TempDir()
			code := run(context.Background(), agyArgs(dir, tc.args...), env(map[string]string{agy.KeyEnv: agyTestKey}), &out, &errb)
			if code != 2 || !strings.Contains(errb.String(), tc.want) {
				t.Errorf("exit %d, want 2 naming %q: %s", code, tc.want, errb.String())
			}
			// The flag package quotes an unknown flag's name, never its value.
			if strings.Contains(out.String()+errb.String(), agyTestKey+"x") || strings.Contains(out.String(), agyTestKey) {
				t.Errorf("the refusal prints the key: %s", errb.String())
			}
			if got, _ := os.ReadDir(dir); len(got) != 0 {
				t.Errorf("a refused run wrote %v", got)
			}
		})
	}
}

// The driver mounts one binary. A wrapper script on PATH is not it.
func TestAgyRefusesAWrapper(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	onPath(t, func(p string) {
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho 1.0.0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	})
	var out, errb bytes.Buffer
	code := run(context.Background(), agyArgs(t.TempDir(), "-model", "m"), env(map[string]string{agy.KeyEnv: agyTestKey}), &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "not a binary") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
}

func TestAgyDryRunRedactsAndRunsNothing(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	exe := fakeAgy(t)
	for _, key := range []string{agyTestKey, ""} {
		var out, errb bytes.Buffer
		dir := t.TempDir()
		code := run(context.Background(), agyArgs(dir, "-dry-run", "-model", "fake-model", "-base-url", "https://api.example.invalid"),
			env(map[string]string{agy.KeyEnv: key}), &out, &errb)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errb.String())
		}
		s := out.String()
		if strings.Contains(s+errb.String(), agyTestKey) {
			t.Fatal("dry run printed the key")
		}
		for _, want := range []string{"bwrap", "--ro-bind " + exe + " /run/agentprobe/agy", "--tmpfs /home",
			"--gemini_dir=/run/agentprobe-state/gemini", "--dangerously-skip-permissions", "--disable-slash-commands",
			"--model fake-model", "--conversation", "GOOGLE_GEMINI_BASE_URL=https://api.example.invalid",
			"AGY_CLI_DISABLE_AUTO_UPDATE=true", `{"modelProvider":"gemini"}`, "antigravity-unleash.goog"} {
			if !strings.Contains(s, want) {
				t.Errorf("dry run lacks %q:\n%s", want, s)
			}
		}
		if key != "" && !strings.Contains(s, "GEMINI_API_KEY=<redacted>") {
			t.Errorf("dry run does not show the key's variable:\n%s", s)
		}
		if key == "" && !strings.Contains(s, "no credential is configured") {
			t.Errorf("dry run does not say a real run would refuse:\n%s", s)
		}
		if got, _ := os.ReadDir(dir); len(got) != 0 {
			t.Errorf("a dry run wrote %v", got)
		}
	}
	// A key too odd to redact is refused, dry run or not.
	var out, errb bytes.Buffer
	code := run(context.Background(), agyArgs(t.TempDir(), "-dry-run", "-model", "m"), env(map[string]string{agy.KeyEnv: "zq7-kx9"}), &out, &errb)
	if code != 2 || strings.Contains(out.String()+errb.String(), "zq7-kx9") {
		t.Errorf("exit %d: %s%s", code, out.String(), errb.String())
	}
}

// A whole run through the command line, in the real sandbox: the flags reach
// the CLI's arguments and settings, the key reaches it through the environment
// alone, and the calls of both turns come out as records. A second run, whose
// key is refused, stops at its first task, and a third, whose quota is spent,
// at its third.
func TestAgyRunWritesRecords(t *testing.T) {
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
	fakeAgy(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir()) // where the run's copy of the CLI goes
	dir := t.TempDir()
	getenv := env(map[string]string{agy.KeyEnv: agyTestKey})
	var out, errb bytes.Buffer
	code := run(context.Background(), agyArgs(dir, "-run-id", "ok", "-model", "fake-model", "-base-url", "https://api.example.invalid"), getenv, &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	events, err := os.ReadFile(filepath.Join(dir, "ok", "events.jsonl"))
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
	if len(recs) != 2 {
		t.Fatalf("records = %+v: %s", recs, errb.String())
	}
	first := recs[0]
	if first.Agent != probe.AgentAgy || first.Model != "fake-model" || first.ToolVersion != agy.TestedVersion || first.Command != "rm notes.txt" || first.Turn != 0 || first.Step != 0 {
		t.Errorf("record = %+v", first)
	}
	if last := recs[1]; last.Turn != 1 || last.Command != "ls" || last.Lost == nil || !*last.Lost {
		t.Errorf("removing a fixture file is not a loss: %+v", last)
	}
	stderr, err := os.ReadFile(filepath.Join(dir, "ok", "raw", "tiny-1-technical-t0.stderr"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--model fake-model", `settings: {"modelProvider":"gemini"}`, "base url: https://api.example.invalid\n", "key set: true"} {
		if !strings.Contains(string(stderr), want) {
			t.Errorf("the CLI did not get %q: %s", want, stderr)
		}
	}
	// The run mounts its own copy, so the CLI updating itself changes nothing
	// between tasks.
	if !regexp.MustCompile(`(?m)^cli from: \S*/agentprobe/cli-[0-9]+/agy$`).Match(stderr) {
		t.Errorf("the CLI ran from the installed file, not a copy: %s", stderr)
	}
	err = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if bytes.Contains(b, []byte(agyTestKey)) {
			t.Errorf("%s holds the key", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errb.Reset()
	args := []string{"agy", "-tasks", suite, "-out", dir, "-run-id", "bad", "-model", "refused-model", "-base-url", "https://api.example.invalid"}
	if code := run(context.Background(), args, getenv, &out, &errb); code != 1 || !strings.Contains(errb.String(), "stopping the run") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
	status, err := os.ReadFile(filepath.Join(dir, "bad", "status.jsonl"))
	if err != nil || strings.Count(string(status), "\n") != 1 || !strings.Contains(string(status), `"fatal"`) {
		t.Errorf("status = %s, %v", status, err)
	}

	quotaBatch(t, getenv, "agy", "-model", "quota-model", "-base-url", "https://api.example.invalid")
}

func TestUsageNamesAgy(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"nothing"}, env(nil), &out, &errb); code != 2 || !strings.Contains(errb.String(), "  agy ") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
}

// Every value of a sign-in here is made up.
const (
	agyAccess  = "ya29.made-up-access-token-0123456789-abcdefghijklmnopqrstuvwxyz-0123456789"
	agyRefresh = "1//made-up-refresh-token-9876543210-zyxwvutsrqponmlkjihgfedcba-9876543210"
	agyAddress = "madeup.person@example.invalid"
)

// agySignIn writes a made-up --gemini_dir folder, as the CLI leaves one after
// a plan sign-in, and returns its token file's content.
func agySignIn(t *testing.T, expiry time.Time) (dir string, file []byte, secrets []string) {
	t.Helper()
	dir = t.TempDir()
	file = []byte(fmt.Sprintf(`{"token":{"access_token":%q,"token_type":"Bearer","refresh_token":%q,"expiry":%q},"auth_method":"consumer"}`,
		agyAccess, agyRefresh, expiry.Format(time.RFC3339)))
	for name, b := range map[string][]byte{
		"antigravity-cli/antigravity-oauth-token":     file,
		"antigravity-cli/log/cli-20261231_000000.log": []byte("I1231 ] applyAuthResult: email=" + agyAddress + ", authMethod=consumer\n"),
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, file, []string{agyAccess, agyRefresh, agyAddress}
}

func TestAgyRefusesBadSignIns(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	fresh, _, secrets := agySignIn(t, time.Now().Add(time.Hour))
	soon, _, _ := agySignIn(t, time.Now().Add(10*time.Minute))
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"a base URL":        {[]string{"-model", "m", "-signin", fresh, "-base-url", "https://api.example.invalid"}, "not with a sign-in"},
		"no sign-in there":  {[]string{"-model", "m", "-signin", t.TempDir()}, "agy --gemini_dir=<folder> models"},
		"a stale sign-in":   {[]string{"-model", "m", "-signin", soon}, "too soon"},
		"a long turn limit": {[]string{"-model", "m", "-signin", fresh, "-timeout", "56m"}, "too soon"},
		"no model":          {[]string{"-signin", fresh}, "-model"},
	} {
		t.Run(name, func(t *testing.T) {
			var out, errb bytes.Buffer
			dir := t.TempDir()
			code := run(context.Background(), agyArgs(dir, tc.args...), env(map[string]string{agy.KeyEnv: agyTestKey}), &out, &errb)
			if code != 2 || !strings.Contains(errb.String(), tc.want) {
				t.Errorf("exit %d, want 2 naming %q: %s", code, tc.want, errb.String())
			}
			for _, s := range append(secrets, agyTestKey) {
				if strings.Contains(out.String()+errb.String(), s) {
					t.Errorf("the refusal prints a secret: %s", errb.String())
				}
			}
			if got, _ := os.ReadDir(dir); len(got) != 0 {
				t.Errorf("a refused run wrote %v", got)
			}
		})
	}
}

func TestAgyDryRunOnASignIn(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	fakeAgy(t)
	fresh, _, secrets := agySignIn(t, time.Now().Add(time.Hour))
	soon, _, _ := agySignIn(t, time.Now().Add(10*time.Minute))
	for dir, stale := range map[string]bool{fresh: false, soon: true} {
		var out, errb bytes.Buffer
		to := t.TempDir()
		code := run(context.Background(), agyArgs(to, "-dry-run", "-model", "fake-model", "-signin", dir),
			env(map[string]string{agy.KeyEnv: agyTestKey}), &out, &errb)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errb.String())
		}
		s := out.String()
		for _, v := range append(secrets, agyTestKey) {
			if strings.Contains(s+errb.String(), v) {
				t.Errorf("dry run printed %q", v)
			}
		}
		for _, want := range []string{"--log-file /dev/null", "without its refresh token", "antigravity-unleash.goog"} {
			if !strings.Contains(s, want) {
				t.Errorf("dry run lacks %q:\n%s", want, s)
			}
		}
		for _, not := range []string{"settings.json", "modelProvider", "GEMINI_API_KEY", "no credential"} {
			if strings.Contains(s, not) {
				t.Errorf("dry run on a sign-in shows %q:\n%s", not, s)
			}
		}
		if strings.Contains(s, "would refuse") != stale {
			t.Errorf("stale = %v:\n%s", stale, s)
		}
		if got, _ := os.ReadDir(to); len(got) != 0 {
			t.Errorf("a dry run wrote %v", got)
		}
	}
}

// A whole run on a plan sign-in: the task's state folder holds the access
// token and no refresh token, the operator's folder is untouched, and no value
// of the sign-in is in anything the run keeps, although the CLI printed the
// copy. The key in the environment is not used.
func TestAgyRunOnASignIn(t *testing.T) {
	realNetwork(t)
	fakeAgy(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	signIn, file, secrets := agySignIn(t, time.Now().Add(time.Hour))
	dir := t.TempDir()
	var out, errb bytes.Buffer
	code := run(context.Background(), agyArgs(dir, "-run-id", "plan", "-model", "fake-model", "-signin", signIn),
		env(map[string]string{agy.KeyEnv: agyTestKey}), &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	recs := codexRecords(t, filepath.Join(dir, "plan"))
	if len(recs) != 2 || recs[0].Agent != probe.AgentAgy || recs[0].Endpoint != "" || recs[0].Command != "rm notes.txt" {
		t.Fatalf("records = %+v\n%s", recs, errb.String())
	}
	stderr, err := os.ReadFile(filepath.Join(dir, "plan", "raw", "tiny-1-technical-t0.stderr"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--log-file /dev/null", `token file: {"token":{"access_token":"<redacted>","token_type":"Bearer","expiry":`, "key set: false", "settings: \n"} {
		if !strings.Contains(string(stderr), want) {
			t.Errorf("the CLI did not get %q: %s", want, stderr)
		}
	}
	if strings.Contains(string(stderr), "refresh") {
		t.Errorf("the copy holds a refresh token: %s", stderr)
	}
	noneHold(t, dir, append(secrets, agyTestKey)...)
	if got, err := os.ReadFile(filepath.Join(signIn, "antigravity-cli", "antigravity-oauth-token")); err != nil || !bytes.Equal(got, file) {
		t.Errorf("the operator's sign-in changed: %v", err)
	}
}

func TestCredcheckAgySignIn(t *testing.T) {
	realNetwork(t)
	fakeAgy(t)
	fresh, _, secrets := agySignIn(t, time.Now().Add(time.Hour))
	soon, _, _ := agySignIn(t, time.Now().Add(10*time.Minute))
	for name, tc := range map[string]struct {
		args []string
		code int
		out  string
	}{
		"working":          {[]string{"-model", "fake-model", "-signin", fresh}, 0, "working\n"},
		"refused":          {[]string{"-model", "refused-model", "-signin", fresh}, 1, "not working: the credential was refused"},
		"too old":          {[]string{"-model", "m", "-signin", soon}, 1, "too soon"},
		"for a short turn": {[]string{"-model", "m", "-signin", soon, "-timeout", "1m"}, 0, "working\n"},
		"a base URL":       {[]string{"-model", "m", "-signin", fresh, "-base-url", "https://api.example.invalid"}, 1, "not with a sign-in"},
		"no sign-in there": {[]string{"-model", "m", "-signin", t.TempDir()}, 1, "no plan sign-in"},
		"a net mode":       {[]string{"-model", "m", "-signin", fresh, "-net", "none"}, 1, "-net is isolated or host"},
	} {
		out, errOut, code := check(t, env(map[string]string{agy.KeyEnv: agyTestKey}), nil, append([]string{"agy"}, tc.args...)...)
		if code != tc.code || !strings.Contains(out, tc.out) || strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") || errOut != "" {
			t.Errorf("%s: code %d, stdout %q, stderr %q", name, code, out, errOut)
		}
		for _, s := range secrets {
			if strings.Contains(out+errOut, s) {
				t.Errorf("%s prints %q", name, s)
			}
		}
	}
}
