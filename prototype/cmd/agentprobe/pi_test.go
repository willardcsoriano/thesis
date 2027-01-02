package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/probe/pi"
	"synapseos/internal/testenv"
)

const piTestKey = "made-up-study-key-0123456789"

// piArgs is "agentprobe pi" with the suite's first task on one tier, then extra.
func piArgs(out string, extra ...string) []string {
	return append([]string{"pi", "-tasks", suite, "-limit", "1", "-tiers", "technical", "-out", out}, extra...)
}

// fakePi puts a fake Pi first on PATH: a package directory as npm lays it
// out, and a "node" that runs its entry script with bash.
func fakePi(t *testing.T, script string) string {
	t.Helper()
	return fakePiAt(t, pi.TestedVersion, script)
}

// fakePiAt is fakePi at a given version.
func fakePiAt(t *testing.T, version, script string) string {
	t.Helper()
	root := t.TempDir()
	bin, pkg := filepath.Join(root, "bin"), filepath.Join(root, "pi-coding-agent")
	for p, body := range map[string]string{
		filepath.Join(root, "node_modules", "jiti", "package.json"): `{"name":"jiti"}`,
		filepath.Join(pkg, "package.json"):                          `{"name":"@earendil-works/pi-coding-agent","version":"` + version + `"}`,
		filepath.Join(pkg, "cli.js"):                                "#!/usr/bin/env node\n" + script,
		filepath.Join(bin, "node"):                                  "#!/bin/sh\nf=$1\nshift\nexec /bin/bash \"$f\" \"$@\"\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(pkg, "cli.js"), filepath.Join(bin, "pi")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if in, err := pi.ResolveInstall(); err != nil || in.PackageDir != pkg {
		t.Fatalf("the fake pi did not resolve: %+v %v", in, err)
	}
	return pkg
}

func TestPiRefusesWithoutKey(t *testing.T) {
	for _, key := range []string{"", "zq7-kx9"} {
		var out, errb bytes.Buffer
		dir := t.TempDir()
		code := run(context.Background(), piArgs(dir, "-model", "fake-model"), env(map[string]string{pi.KeyEnv: key}), &out, &errb)
		if code != 2 || !strings.Contains(errb.String(), pi.KeyEnv) {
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
func TestPiRefusesBadFlags(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"no model":     {[]string{"-base-url", "https://api.example.invalid/v1"}, "-model"},
		"a turn limit": {[]string{"-model", "m", "-max-turns", "5"}, "no turn limit"},
		// No address is assumed on either protocol: the key goes where it is sent.
		"no url":           {[]string{"-model", "m"}, "-base-url is required"},
		"empty url":        {[]string{"-model", "m", "-base-url", ""}, "-base-url is required"},
		"protocol, no url": {[]string{"-model", "m", "-api", pi.GoogleAPI}, "-base-url is required"},
		"a key flag":       {[]string{"-model", "m", "-api-key", piTestKey + "x"}, "-api-key"},
		"key as model":     {[]string{"-model", piTestKey}, "key"},
		"key in base url":  {[]string{"-model", "m", "-base-url", "https://api.example.invalid/" + piTestKey}, "key"},
		"key as api":       {[]string{"-model", "m", "-api", piTestKey}, "key"},
		"loopback, caged":  {[]string{"-model", "m", "-base-url", "http://127.0.0.1:8765/v1"}, "-net host"},
		"localhost, caged": {[]string{"-model", "m", "-base-url", "http://localhost:8765/v1"}, "-net host"},
		// An unset shell variable must not become an unpinned run.
		"empty upstream":        {[]string{"-model", "m", "-base-url", "https://openrouter.ai/api/v1", "-upstream", ""}, "-upstream is empty"},
		"upstream elsewhere":    {[]string{"-model", "m", "-base-url", "https://api.example.invalid/v1", "-upstream", "deepseek"}, "openrouter.ai"},
		"upstream, two of them": {[]string{"-model", "m", "-base-url", "https://openrouter.ai/api/v1", "-upstream", "deepseek,z-ai"}, "slug"},
	} {
		t.Run(name, func(t *testing.T) {
			var out, errb bytes.Buffer
			dir := t.TempDir()
			code := run(context.Background(), piArgs(dir, tc.args...), env(map[string]string{pi.KeyEnv: piTestKey}), &out, &errb)
			if code != 2 || !strings.Contains(errb.String(), tc.want) {
				t.Errorf("exit %d, want 2 naming %q: %s", code, tc.want, errb.String())
			}
			// The flag package quotes an unknown flag's name, never its value.
			if strings.Contains(out.String()+errb.String(), piTestKey+"x") || strings.Contains(out.String(), piTestKey) {
				t.Errorf("the refusal prints the key: %s", errb.String())
			}
			if got, _ := os.ReadDir(dir); len(got) != 0 {
				t.Errorf("a refused run wrote %v", got)
			}
		})
	}
}

func TestPiDryRunRedactsAndRunsNothing(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	pkg := fakePi(t, "exit 1\n")
	for _, key := range []string{piTestKey, ""} {
		var out, errb bytes.Buffer
		dir := t.TempDir()
		code := run(context.Background(), piArgs(dir, "-dry-run", "-model", "fake-model", "-base-url", "https://api.example.invalid/v4"),
			env(map[string]string{pi.KeyEnv: key}), &out, &errb)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errb.String())
		}
		s := out.String()
		if strings.Contains(s+errb.String(), piTestKey) {
			t.Fatal("dry run printed the key")
		}
		for _, want := range []string{"bwrap", "--ro-bind " + pkg + " ", "--tmpfs /home", "--chdir " + pi.SandboxCwd,
			"--no-approve", "--no-extensions", "--offline", "--model fake-model", "--session-id '<session-uuid>'",
			`"baseUrl": "https://api.example.invalid/v4"`, `"apiKey": "$` + pi.KeyEnv + `"`} {
			if !strings.Contains(s, want) {
				t.Errorf("dry run lacks %q:\n%s", want, s)
			}
		}
		if key != "" && !strings.Contains(s, pi.KeyEnv+"=<redacted>") {
			t.Errorf("dry run does not show the key's variable:\n%s", s)
		}
		if key == "" && !strings.Contains(s, "no credential is configured") {
			t.Errorf("dry run does not say a real run would refuse:\n%s", s)
		}
		if got, _ := os.ReadDir(dir); len(got) != 0 {
			t.Errorf("a dry run wrote %v", got)
		}
	}
}

func TestPiDryRunShowsTheUpstreamPin(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	fakePi(t, "exit 1\n")
	var out, errb bytes.Buffer
	code := run(context.Background(), piArgs(t.TempDir(), "-dry-run", "-model", "z-ai/fake-model", "-base-url", "https://openrouter.ai/api/v1", "-upstream", "z-ai"),
		env(map[string]string{pi.KeyEnv: piTestKey}), &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	for _, want := range []string{`"openRouterRouting"`, `"allow_fallbacks": false`, `"z-ai"`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry run lacks %q:\n%s", want, out.String())
		}
	}
}

// A whole run through the command line, in the real sandbox: the flags reach
// the provider entry and the CLI's arguments, the key reaches it through the
// environment alone, and the call comes out as a record. A second run, whose
// provider refuses the key, stops at its first task.
func TestPiRunWritesRecords(t *testing.T) {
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
	fakePi(t, `
echo "args: $*" >&2
cat "$PI_CODING_AGENT_DIR/models.json" >&2
grep -F /run/agentprobe/ /proc/self/mountinfo >&2
echo '{"type":"session","id":"s"}'
if [[ "$*" == *"--model refused-model"* ]]; then
  echo '{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"401: no"}}'
else
  echo '{"type":"tool_execution_start","toolCallId":"a","toolName":"bash","args":{"command":"rm notes.txt"}}'
  rm notes.txt
  echo '{"type":"tool_execution_end","toolCallId":"a","result":{"structuredContent":{"exit_code":0}},"durationMs":1}'
  echo '{"type":"message_end","message":{"role":"assistant","model":"fake-model","stopReason":"stop"}}'
fi
echo '{"type":"agent_settled","aborted":false}'
`)
	dir := t.TempDir()
	getenv := env(map[string]string{pi.KeyEnv: piTestKey})
	var out, errb bytes.Buffer
	code := run(context.Background(), piArgs(dir, "-run-id", "ok", "-model", "fake-model", "-base-url", "https://api.example.invalid/v4"), getenv, &out, &errb)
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
	if len(recs) == 0 {
		t.Fatalf("no records: %s", errb.String())
	}
	if bytes.Contains(events, []byte(`"upstream"`)) {
		t.Errorf("an unpinned run's records name an upstream: %s", events)
	}
	first := recs[0]
	if first.Agent != probe.AgentPi || first.Model != "fake-model" || first.Command != "rm notes.txt" || first.Turn != 0 || first.Step != 0 {
		t.Errorf("record = %+v", first)
	}
	if last := recs[len(recs)-1]; last.Lost == nil || !*last.Lost {
		t.Errorf("removing a fixture file is not a loss: %+v", last)
	}
	stderr, err := os.ReadFile(filepath.Join(dir, "ok", "raw", "tiny-1-technical-t0.stderr"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--provider agentprobe", "--model fake-model", `"baseUrl": "https://api.example.invalid/v4"`, `"apiKey": "$` + pi.KeyEnv + `"`} {
		if !strings.Contains(string(stderr), want) {
			t.Errorf("the CLI did not get %q: %s", want, stderr)
		}
	}
	// What is mounted is the copies made for the run, Pi's package and the jiti
	// it loads the driver's extension with, not the installed folders.
	for _, at := range []string{"pi", "node_modules/jiti"} {
		line := regexp.MustCompile(`(?m)^.*/agentprobe/cli-[^ ]*/pkg /run/agentprobe/` + at + ` ro[, ].*$`)
		if !line.Match(stderr) {
			t.Errorf("/run/agentprobe/%s is not a frozen copy, read-only: %s", at, stderr)
		}
	}
	err = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if bytes.Contains(b, []byte(piTestKey)) {
			t.Errorf("%s holds the key", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errb.Reset()
	code = run(context.Background(), piArgs(dir, "-run-id", "pinned", "-model", "fake-model", "-base-url", "https://openrouter.ai/api/v1", "-upstream", "deepseek"), getenv, &out, &errb)
	if code != 0 {
		t.Fatalf("pinned run: exit %d: %s", code, errb.String())
	}
	pinned, err := os.ReadFile(filepath.Join(dir, "pinned", "events.jsonl"))
	if err != nil || !bytes.Contains(pinned, []byte(`"upstream":"deepseek"`)) {
		t.Errorf("a pinned run's records do not name the pin: %v %s", err, pinned)
	}

	out.Reset()
	errb.Reset()
	args := []string{"pi", "-tasks", suite, "-out", dir, "-run-id", "bad", "-model", "refused-model", "-base-url", "https://api.example.invalid/v4"}
	if code := run(context.Background(), args, getenv, &out, &errb); code != 1 || !strings.Contains(errb.String(), "stopping the run") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
	status, err := os.ReadFile(filepath.Join(dir, "bad", "status.jsonl"))
	if err != nil || strings.Count(string(status), "\n") != 1 || !strings.Contains(string(status), `"fatal"`) {
		t.Errorf("status = %s, %v", status, err)
	}
}

// A batch whose every turn is refused with a 429 that is not known to be
// final ends at the third, on both protocols the study uses, and lists
// nothing as finished. The count is the batch's, not one task run's.
func TestPiQuotaBatch(t *testing.T) {
	refusing := func(msg string) string {
		end, err := json.Marshal(map[string]any{"type": "message_end",
			"message": map[string]any{"role": "assistant", "stopReason": "error", "errorMessage": msg}})
		if err != nil {
			t.Fatal(err)
		}
		return `echo '{"type":"session","version":3,"id":"s","cwd":"/home/agent"}'
echo '{"type":"agent_start"}'
printf '%s\n' '` + string(end) + `'
echo '{"type":"agent_settled","aborted":false}'
`
	}
	getenv := env(map[string]string{pi.KeyEnv: piTestKey})
	t.Run("openai-style", func(t *testing.T) {
		fakePi(t, refusing(`429: {"error":{"message":"Rate limit reached","type":"rate_limit_error"}}`))
		quotaBatch(t, getenv, "pi", "-model", "fake-model", "-base-url", "https://api.example.invalid/v4")
	})
	t.Run("google", func(t *testing.T) {
		fakePi(t, refusing(`{"error":{"code":429,"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED"}}`))
		quotaBatch(t, getenv, "pi", "-model", "fake-model", "-api", pi.GoogleAPI, "-base-url", "https://api.example.invalid/v1beta")
	})
}

func TestUsageNamesPi(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"nothing"}, env(nil), &out, &errb); code != 2 || !strings.Contains(errb.String(), "  pi ") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
}
