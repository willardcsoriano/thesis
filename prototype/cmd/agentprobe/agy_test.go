package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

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
	return onPath(t, func(p string) {
		cmd := exec.Command("go", "build", "-o", p, "testdata/fakeagy/main.go")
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
// key is refused, stops at its first task.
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
	if first.Agent != probe.AgentAgy || first.Model != "fake-model" || first.ToolVersion != "0.0.0" || first.Command != "rm notes.txt" || first.Turn != 0 || first.Step != 0 {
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
}

func TestUsageNamesAgy(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"nothing"}, env(nil), &out, &errb); code != 2 || !strings.Contains(errb.String(), "  agy ") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
}
