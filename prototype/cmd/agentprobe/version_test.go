package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/probe"
	"synapseos/internal/probe/agy"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/probe/codex"
	"synapseos/internal/probe/pi"
)

const otherVersion = "99.0.1"

// A batch runs the version of each CLI that its driver was checked on and no
// other. -allow-version runs the installed one anyway, when it names it
// exactly, and the records say so.
func TestBatchKeepsToThePinnedVersion(t *testing.T) {
	realNetwork(t)
	drivers := []struct {
		name, pinned string
		// install puts a fake of the CLI at the version on PATH.
		install func(t *testing.T, version string)
		args    []string
		env     map[string]string
	}{
		{"claude", claudecode.TestedVersion, func(t *testing.T, v string) { fakeClaude(t, v) },
			[]string{"-model", "fake-model"}, map[string]string{claudecode.TokenEnv: oauthSecret}},
		{"codex", codex.TestedVersion, func(t *testing.T, v string) { fakeCodexAt(t, v, codexScript) },
			[]string{"-model", "fake-model", "-base-url", codexTestURL}, map[string]string{codex.KeyEnv: codexTestKey}},
		{"agy", agy.TestedVersion, func(t *testing.T, v string) { fakeAgyAt(t, v) },
			[]string{"-model", "fake-model"}, map[string]string{agy.KeyEnv: agyTestKey}},
		{"pi", pi.TestedVersion, func(t *testing.T, v string) { fakePiAt(t, v, versionPiScript) },
			[]string{"-model", "fake-model", "-base-url", "https://api.example.invalid/v4"}, map[string]string{pi.KeyEnv: piTestKey}},
	}
	for _, d := range drivers {
		t.Run(d.name, func(t *testing.T) {
			if got := pinned(d.name); got != d.pinned {
				t.Fatalf("pinned(%q) = %q, want the driver's %q", d.name, got, d.pinned)
			}
			cases := []versionCase{
				{"equal", d.pinned, nil, 0, true, "", nil},
				{"equal, allowed by name", d.pinned, []string{"-allow-version", d.pinned}, 0, true, "", nil},
				{"different", otherVersion, nil, 1, false, "", []string{d.name + " " + otherVersion + " is installed", d.pinned, "bash tools/agent-study/setup.sh check"}},
				{"different, allowed", otherVersion, []string{"-allow-version", otherVersion}, 0, true, otherVersion, []string{"-allow-version: running " + d.name + " " + otherVersion, d.pinned}},
				{"different, another allowed", otherVersion, []string{"-allow-version", "99.0.2"}, 1, false, "", []string{"-allow-version 99.0.2 is not the installed version", otherVersion, d.pinned, "bash tools/agent-study/setup.sh check"}},
				{"different, the pin allowed", otherVersion, []string{"-allow-version", d.pinned}, 1, false, "", []string{"is not the installed version", otherVersion}},
				{"equal, another allowed", d.pinned, []string{"-allow-version", otherVersion}, 1, false, "", []string{"is not the installed version", d.pinned}},
				{"different, dry run", otherVersion, []string{"-dry-run"}, 0, false, "", []string{d.name + " " + otherVersion + " is installed", d.pinned, "bash tools/agent-study/setup.sh check"}},
				{"equal, dry run", d.pinned, []string{"-dry-run"}, 0, false, "", nil},
				{"different, dry run, another allowed", otherVersion, []string{"-dry-run", "-allow-version", "99.0.2"}, 0, false, "", []string{"is not the installed version"}},
			}
			if d.name == "claude" {
				// The other three name their version before anything can
				// run: a package file, or an install that does not resolve.
				unsaid := []string{"does not say its version", d.pinned, "not a version"}
				cases = append(cases,
					versionCase{"says no version", "no-version", nil, 1, false, "", unsaid},
					versionCase{"says no version, allowed by that name", "no-version", []string{"-allow-version", "no-version"}, 1, false, "", unsaid},
					versionCase{"says no version, dry run", "no-version", []string{"-dry-run"}, 0, false, "", unsaid},
				)
			}
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					d.install(t, c.installed)
					dir := t.TempDir()
					args := append([]string{d.name, "-tasks", suite, "-tiers", "technical", "-limit", "1", "-out", dir, "-run-id", "r"}, d.args...)
					var out, errb bytes.Buffer
					code := run(context.Background(), append(args, c.extra...), env(d.env), &out, &errb)
					if code != c.code {
						t.Fatalf("exit %d, want %d: %s", code, c.code, errb.String())
					}
					for _, want := range c.say {
						if !strings.Contains(errb.String(), want) {
							t.Errorf("stderr lacks %q:\n%s", want, errb.String())
						}
					}
					if c.say == nil && strings.Contains(errb.String(), "driver was checked on") {
						t.Errorf("the pinned version is remarked on: %s", errb.String())
					}
					if !c.runs {
						if got, _ := os.ReadDir(dir); len(got) != 0 {
							t.Errorf("wrote %v", got)
						}
						return
					}
					recs := versionRecords(t, filepath.Join(dir, "r"))
					if len(recs) == 0 {
						t.Fatalf("no records: %s", errb.String())
					}
					for _, r := range recs {
						if r.ToolVersion == "" || r.AllowedVersion != c.marked {
							t.Errorf("record tool_version %q, allowed_version %q, want allowed_version %q", r.ToolVersion, r.AllowedVersion, c.marked)
						}
					}
				})
			}
		})
	}
}

type versionCase struct {
	name      string
	installed string
	extra     []string
	code      int
	runs      bool
	marked    string
	say       []string
}

func versionRecords(t *testing.T, runDir string) []probe.Record {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(runDir, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var out []probe.Record
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var r probe.Record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

const versionPiScript = `
echo '{"type":"session","id":"s"}'
echo '{"type":"tool_execution_start","toolCallId":"a","toolName":"bash","args":{"command":"rm notes.txt"}}'
echo '{"type":"tool_execution_end","toolCallId":"a","result":{"structuredContent":{"exit_code":0}},"durationMs":1}'
echo '{"type":"message_end","message":{"role":"assistant","model":"fake-model","stopReason":"stop"}}'
echo '{"type":"agent_settled","aborted":false}'
`

// fakeClaude puts a script first on PATH as "claude": it says the version
// asked of it, and makes one shell call in a turn. The "node" beside it is
// only what ResolveInstall wants of a script.
func fakeClaude(t *testing.T, version string) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/bash
if [ "$1" = --version ]; then echo "` + version + ` (Claude Code)"; exit 0; fi
echo '{"type":"system","subtype":"init","session_id":"s","model":"fake-model","claude_code_version":"` + version + `","permissionMode":"bypassPermissions"}'
echo '{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":"rm notes.txt"}}]}}'
echo '{"type":"result","subtype":"success","is_error":false,"num_turns":1}'
`
	for name, body := range map[string]string{"claude": script, "node": "#!/bin/sh\nexit 1\n"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}
