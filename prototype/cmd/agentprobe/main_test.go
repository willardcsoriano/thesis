package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

const suite = "../../internal/probe/claudecode/testdata/tasks.jsonl"

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// fakeInstalls puts a fake Claude Code first on PATH, a package directory as
// npm lays it out, and a node for its script. Neither can run: the tests that
// use it plan a run and execute nothing, so they need no real CLI and run on
// every host. It returns the package directory.
func fakeInstalls(t *testing.T) (claudePkg string) {
	t.Helper()
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	claudePkg = filepath.Join(root, "claude-code")
	files := map[string]string{
		filepath.Join(claudePkg, "package.json"): `{"name":"@anthropic-ai/claude-code","version":"0.0.0-test"}`,
		filepath.Join(claudePkg, "cli.js"):       "#!/usr/bin/env node\nprocess.exit(1)\n",
		// It answers the version question and fails anything else.
		filepath.Join(bin, "node"): "#!/bin/sh\n[ \"$2\" = --version ] && { echo '" + claudecode.TestedVersion + " (Claude Code)'; exit 0; }\nexit 1\n",
	}
	for p, body := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(claudePkg, "cli.js"), filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if in, err := claudecode.ResolveInstall(); err != nil || in.PackageDir != claudePkg {
		t.Fatalf("the fake claude did not resolve: %+v %v", in, err)
	}
	return claudePkg
}

// quotaBatch runs a batch of five tasks whose every turn the provider refuses
// with 429, and checks that it ends at the RefusedTurnsStop'th of them: the
// status file names those as unfinished and the rest not at all, so that
// "tasks.py remaining" lists all five again. args is the driver's command line
// without -tasks, -out, -run-id or -tiers.
func quotaBatch(t *testing.T, getenv func(string) string, args ...string) {
	t.Helper()
	one, err := os.ReadFile(suite)
	if err != nil {
		t.Fatal(err)
	}
	var task map[string]any
	if err := json.Unmarshal(one, &task); err != nil {
		t.Fatal(err)
	}
	var tasks bytes.Buffer
	for i := 1; i <= 5; i++ {
		task["id"] = fmt.Sprintf("quota-%d", i)
		if err := json.NewEncoder(&tasks).Encode(task); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "tasks.jsonl")
	if err := os.WriteFile(file, tasks.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	code := run(context.Background(), append(args, "-tasks", file, "-tiers", "technical", "-out", dir, "-run-id", "quota"), getenv, &out, &errb)
	stop := "a quota or rate limit was hit: 3 turns in a row were refused with status 429 and no model reply between them; the run never started (no model output)"
	if code != 1 || !strings.Contains(errb.String(), stop) || !strings.Contains(errb.String(), "agentprobe: stopping the run; records so far in ") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
	var got []string
	for _, line := range readStatus(t, filepath.Join(dir, "quota")) {
		got = append(got, fmt.Sprintf("%s %s %d", line.Task, line.Status, line.Records))
	}
	if want := []string{"quota-1 incomplete 0", "quota-2 incomplete 0", "quota-3 fatal 0"}; !slices.Equal(got, want) {
		t.Errorf("status = %q, want %q", got, want)
	}
	if events, err := os.ReadFile(filepath.Join(dir, "quota", "events.jsonl")); err != nil || len(events) != 0 {
		t.Errorf("events = %q, %v", events, err)
	}
}

func TestRefusesWithoutToken(t *testing.T) {
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"claude", "-tasks", suite, "-out", t.TempDir()}, env(nil), &out, &errb)
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	for _, want := range []string{claudecode.TokenEnv + " is not set", "claude setup-token", "export " + claudecode.TokenEnv + "="} {
		if !strings.Contains(errb.String(), want) {
			t.Errorf("help lacks %q:\n%s", want, errb.String())
		}
	}
}

func TestRejectsUnknownTier(t *testing.T) {
	for _, driver := range []string{"claude", "pi", "agy", "codex"} {
		var out, errb bytes.Buffer
		if code := run(context.Background(), []string{driver, "-tasks", suite, "-tiers", "expert"}, env(nil), &out, &errb); code != 2 || !strings.Contains(errb.String(), "expert") {
			t.Errorf("%s: exit %d for unknown tier: %s", driver, code, errb.String())
		}
	}
}

func TestRejectsUnknownDriver(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"nothing", "-tasks", suite}, env(nil), &out, &errb); code != 2 || !strings.Contains(errb.String(), "agy") {
		t.Errorf("exit %d: %s", code, errb.String())
	}
}

func TestDryRunRedactsAndRunsNothing(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	pkg := fakeInstalls(t)
	const secret = "sk-ant-oat01-SECRET-TEST"
	var out, errb bytes.Buffer
	dir := t.TempDir()
	code := run(context.Background(), []string{"claude", "-tasks", suite, "-tiers", "technical,novice", "-dry-run", "-out", dir, "-model", "sonnet"},
		env(map[string]string{claudecode.TokenEnv: secret}), &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	s := out.String()
	if strings.Contains(s, secret) || strings.Contains(errb.String(), secret) {
		t.Fatal("dry run printed the token")
	}
	for _, want := range []string{claudecode.TokenEnv + "=<redacted>", "bwrap", "--ro-bind " + pkg + " ", "--tmpfs /home", "--chdir " + claudecode.SandboxCwd,
		"--dangerously-skip-permissions", "--model sonnet", "--resume '<session-uuid>'", "tiny-1 novice turn 1"} {
		if !strings.Contains(s, want) {
			t.Errorf("dry run lacks %q:\n%s", want, s)
		}
	}
}

func TestStopEndsTheRun(t *testing.T) {
	tasks, err := probe.LoadTasks(suite)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	fatal := func(ctx context.Context, t probe.Task, tier string) ([]probe.Record, error) {
		calls++
		return nil, fmt.Errorf("x: %w", claudecode.ErrFatal)
	}
	var errb bytes.Buffer
	stop := func(err error) bool { return errors.Is(err, claudecode.ErrFatal) }
	if code := runTasks(context.Background(), fatal, t.TempDir(), tasks, []string{"technical", "novice"}, stop, &errb); code != 1 || calls != 1 {
		t.Errorf("exit %d after %d calls, want 1 after 1: %s", code, calls, errb.String())
	}
	calls = 0
	if code := runTasks(context.Background(), fatal, t.TempDir(), tasks, []string{"technical", "novice"}, nil, &errb); code != 1 || calls != 2 {
		t.Errorf("without stop: exit %d after %d calls, want 1 after 2", code, calls)
	}
}
