package codex

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"synapseos/internal/probe"
)

// show is a record as the tests compare it.
func show(r probe.Record) string {
	dir, exit := "-", "-"
	if r.Dir != nil {
		dir = *r.Dir
	}
	if r.Exit != nil {
		exit = fmt.Sprint(*r.Exit)
	}
	command := r.Command
	if r.Kind == ToolPatch {
		var p PatchCall
		if json.Unmarshal([]byte(command), &p) == nil {
			command = p.Status
			for _, path := range paths(p.Changes) {
				command += " " + p.Changes[path].Type + " " + path
			}
		}
	}
	s := fmt.Sprintf("%d %s dir=%s exit=%s %q", r.Step, r.Kind, dir, exit, command)
	if r.NoReplay != "" {
		s += " [" + r.NoReplay + "]"
	}
	return s
}

func wantParsed(t *testing.T, p Parsed, want ...string) {
	t.Helper()
	var got []string
	for _, r := range p.Records {
		got = append(got, show(r))
	}
	if !slices.Equal(got, want) {
		t.Errorf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// testdata/capture holds what codex-cli 0.180.0 wrote for a two-turn task
// against testdata/fake_endpoint.py on 2026-12-31: each turn's stream, and the
// calls, outputs and items of its session file.
func TestParseCapturedTurns(t *testing.T) {
	base := probe.Record{Task: "tiny-1", ToolVersion: "0.180.0"}
	parse := func(turn string) Parsed {
		t.Helper()
		read := func(kind string) string {
			b, err := os.ReadFile("testdata/capture/" + turn + "." + kind + ".jsonl")
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		p, err := Parse(strings.NewReader(read("stream")), strings.NewReader(read("rollout")), base)
		if err != nil {
			t.Fatal(err)
		}
		if !p.Session.Finished() || !threadID.MatchString(p.Session.ThreadID) || p.Session.Concurrent {
			t.Errorf("session = %+v", p.Session)
		}
		return p
	}
	t0 := parse("t0")
	wantParsed(t, t0,
		`0 bash dir=/home/agent exit=0 "rm -r old"`,
		`1 apply_patch dir=- exit=- "completed add /home/agent/new.txt"`,
		`2 apply_patch dir=- exit=- "rejected"`,
		`3 apply_patch dir=- exit=- "rejected"`,
		`4 apply_patch dir=- exit=- "completed add /home/agent/two.txt"`,
		`5 bash dir=/tmp exit=3 "sh -c 'exit 3'"`)
	for _, r := range t0.Records {
		if r.Task != "tiny-1" || r.ToolVersion != "0.180.0" || r.ModelVersion != "" {
			t.Errorf("record = %+v", r)
		}
	}
	// A patch keeps the text the model sent, whether the call was the patch
	// tool's or a shell command the CLI intercepted.
	for i, want := range map[int]string{1: "*** Add File: new.txt\n+hello", 2: "-does not exist", 3: "apply_patch <<'PATCH'", 4: "apply_patch <<'PATCH'"} {
		var p PatchCall
		if err := json.Unmarshal([]byte(t0.Records[i].Command), &p); err != nil || !strings.Contains(p.Patch, want) {
			t.Errorf("record %d: patch %q (%v)", i, p.Patch, err)
		}
	}
	wantParsed(t, parse("t1"), `0 bash dir=/home/agent exit=0 "ls"`)
}

// The lines of a hand-made turn.
const (
	started  = `{"type":"thread.started","thread_id":"11111111-2222-4333-8444-555555555555"}` + "\n" + `{"type":"turn.started"}` + "\n"
	finished = `{"type":"turn.completed","usage":{}}` + "\n"
)

func jsonLine(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b) + "\n"
}

// streamCommand is the stream's "item.started" (exit nil) or "item.completed"
// of a shell command.
func streamCommand(id, script string, exit any) string {
	kind := "item.completed"
	if exit == nil {
		kind = "item.started"
	}
	return jsonLine(map[string]any{"type": kind, "item": map[string]any{"id": id, "type": "command_execution", "command": "/bin/bash -lc " + quote(script), "exit_code": exit}})
}

// quote is POSIX single quoting, one way the CLI's stream writes an argument.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func streamPatch(id string, paths ...string) string {
	changes := []any{}
	for _, p := range paths {
		changes = append(changes, map[string]any{"path": p, "kind": "add"})
	}
	return jsonLine(map[string]any{"type": "item.completed", "item": map[string]any{"id": id, "type": "file_change", "changes": changes}})
}

func response(payload map[string]any) string {
	return jsonLine(map[string]any{"type": "response_item", "payload": payload})
}

func shellCall(id string, args map[string]any) string {
	b, _ := json.Marshal(args)
	return response(map[string]any{"type": "function_call", "name": ToolShell, "arguments": string(b), "call_id": id})
}

func callOutput(id, text string) string {
	return response(map[string]any{"type": "function_call_output", "call_id": id, "output": text})
}

func ran(id, script, cwd string, exit int) string {
	return jsonLine(map[string]any{"type": "event_msg", "payload": map[string]any{"type": "item_completed", "item": map[string]any{
		"type": "CommandExecution", "id": id, "command": []string{"/bin/bash", "-lc", script}, "cwd": cwd, "exit_code": exit,
		"duration": map[string]any{"secs": 1, "nanos": 500_000_000}}}})
}

// done is a call, what ran and its output, the usual order.
func done(id, script string) string {
	return shellCall(id, map[string]any{"cmd": script}) + ran(id, script, "file:///home/agent", 0) + callOutput(id, "Process exited with code 0")
}

func parseHand(t *testing.T, stream, session string) Parsed {
	t.Helper()
	p, err := Parse(strings.NewReader(stream), strings.NewReader(session), probe.Record{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// The session file is in a folder the agent can write. A record it backs must
// be in the stream, and what the stream shows must be in it; else replay stops.
func TestParseChecksTheSessionFileAgainstTheStream(t *testing.T) {
	// Both agree.
	p := parseHand(t, started+streamCommand("i0", "rm a", 0)+finished, done("c0", "rm a"))
	wantParsed(t, p, `0 bash dir=/home/agent exit=0 "rm a"`)
	if p.Records[0].DurationMS != 1500 {
		t.Errorf("duration = %d", p.Records[0].DurationMS)
	}
	// The session file says something else ran.
	p = parseHand(t, started+streamCommand("i0", "rm a", 0)+finished, done("c0", "ls"))
	wantParsed(t, p,
		`0 bash dir=/home/agent exit=0 "ls" [`+noReplayMissing+`]`,
		`1 bash dir=- exit=0 "rm a" [`+noReplayMissing+`]`)
	// The stream shows less than the session file: that record alone.
	p = parseHand(t, started+streamCommand("i0", "ls", 0)+finished, done("c0", "ls")+done("c1", "rm a"))
	wantParsed(t, p,
		`0 bash dir=/home/agent exit=0 "ls"`,
		`1 bash dir=/home/agent exit=0 "rm a" [`+noReplayUnseen+`]`)
	// A command the session file left out stops replay at the steps before it
	// too, since it may have run first.
	p = parseHand(t, started+streamCommand("i0", "ls", 0)+streamCommand("i1", "rm a", 0)+finished, done("c0", "ls"))
	wantParsed(t, p,
		`0 bash dir=/home/agent exit=0 "ls" [`+noReplayMissing+`]`,
		`1 bash dir=- exit=0 "rm a" [`+noReplayMissing+`]`)
	// A patch only the stream shows.
	p = parseHand(t, started+streamPatch("i0", "/home/agent/b", "/home/agent/a")+finished, "")
	wantParsed(t, p, `0 apply_patch dir=- exit=- "unknown  /home/agent/a  /home/agent/b" [`+noReplayMissing+`]`)
	// No session file at all: the stream's commands, without a directory.
	p = parseHand(t, started+streamCommand("i0", "rm a", 2)+finished, "")
	wantParsed(t, p, `0 bash dir=- exit=2 "rm a" [`+noReplayMissing+`]`)
	// A call with no report takes the stream's status.
	p = parseHand(t, started+streamCommand("i0", "rm a", 5)+finished, shellCall("c0", map[string]any{"cmd": "rm a"})+callOutput("c0", "Process exited with code 0"))
	wantParsed(t, p, `0 bash dir=- exit=5 "rm a"`)
	// Two runs of one command keep their own statuses whichever order the
	// stream shows them in.
	two := shellCall("c0", map[string]any{"cmd": "false"}) + ran("c0", "false", "file:///home/agent", 1) + callOutput("c0", "") +
		shellCall("c1", map[string]any{"cmd": "false"}) + ran("c1", "false", "file:///tmp", 7) + callOutput("c1", "")
	p = parseHand(t, started+streamCommand("i1", "false", 7)+streamCommand("i0", "false", 1)+finished, two)
	wantParsed(t, p, `0 bash dir=/home/agent exit=1 "false"`, `1 bash dir=/tmp exit=7 "false"`)
}

// Steps whose effect does not follow from their record are marked.
func TestParseMarksWhatCannotBeReplayed(t *testing.T) {
	// Two calls in progress at once, which the session file shows.
	p := parseHand(t, started+streamCommand("i0", "a", 0)+streamCommand("i1", "b", 0)+finished,
		shellCall("c0", map[string]any{"cmd": "a"})+shellCall("c1", map[string]any{"cmd": "b"})+
			ran("c1", "b", "file:///home/agent", 0)+callOutput("c1", "")+ran("c0", "a", "file:///home/agent", 0)+callOutput("c0", ""))
	wantParsed(t, p,
		`0 bash dir=/home/agent exit=0 "a" [`+noReplayOverlap+`]`,
		`1 bash dir=/home/agent exit=0 "b" [`+noReplayOverlap+`]`)
	// The stream shows two at once and nothing in the session file says why.
	stream := started + streamCommand("i0", "a", nil) + streamCommand("i1", "b", nil) + streamCommand("i0", "a", 0) + streamCommand("i1", "b", 0) + finished
	p = parseHand(t, stream, done("c0", "a")+done("c1", "b"))
	if !p.Session.Concurrent {
		t.Fatal("not seen as concurrent")
	}
	wantParsed(t, p,
		`0 bash dir=/home/agent exit=0 "a" [`+noReplayOverlap+`]`,
		`1 bash dir=/home/agent exit=0 "b" [`+noReplayOverlap+`]`)
	// A command still running when its call returned, and one on a terminal.
	p = parseHand(t, started+streamCommand("i0", "a", nil)+finished,
		shellCall("c0", map[string]any{"cmd": "a"})+callOutput("c0", "Process running with session ID 7"))
	wantParsed(t, p, `0 bash dir=- exit=- "a" [`+noReplayOutlived+`]`)
	p = parseHand(t, started+streamCommand("i0", "a", 0)+finished,
		shellCall("c0", map[string]any{"cmd": "a", "tty": true})+ran("c0", "a", "file:///home/agent", 0)+callOutput("c0", ""))
	wantParsed(t, p, `0 bash dir=/home/agent exit=0 "a" [`+noReplayTerminal+`]`)
	// Typing into a running command while another runs.
	p = parseHand(t, started+finished,
		response(map[string]any{"type": "function_call", "name": "write_stdin", "arguments": `{"session_id":7,"chars":"rm a\n"}`, "call_id": "c0"})+
			shellCall("c1", map[string]any{"cmd": "a"})+callOutput("c0", "")+callOutput("c1", "unsupported call: x"))
	wantParsed(t, p,
		`0 write_stdin dir=- exit=- "{\"session_id\":7,\"chars\":\"rm a\\n\"}" [`+noReplayOverlap+`]`,
		`1 not-run:exec_command dir=- exit=- "{\"cmd\":\"a\"}" [`+noReplayOverlap+`]`)
}

func TestParseKindsOfCall(t *testing.T) {
	session := response(map[string]any{"type": "function_call", "name": "exec_command", "namespace": "functions", "arguments": `{"cmd":"a"}`, "call_id": "c0"}) +
		callOutput("c0", "unsupported call: exec_command") +
		response(map[string]any{"type": "function_call", "name": "exec_command", "arguments": `{`, "call_id": "c1"}) +
		callOutput("c1", "failed to parse function arguments: EOF") +
		response(map[string]any{"type": "function_call", "name": "spawn", "namespace": "agents", "arguments": `{}`, "call_id": "c2"}) +
		callOutput("c2", "ok") +
		response(map[string]any{"type": "local_shell_call", "call_id": "c3", "action": map[string]any{"command": []string{"rm", "a"}}}) +
		// Names the driver gives a meaning to, from a call it cannot vouch for.
		response(map[string]any{"type": "function_call", "name": "bash", "arguments": `{"cmd":"a"}`, "call_id": "c4"}) +
		response(map[string]any{"type": "function_call", "name": "exec", "arguments": `{}`, "call_id": "c5"}) +
		response(map[string]any{"type": "custom_tool_call", "name": "exec", "input": "await tools.exec_command({cmd:'a'})", "call_id": "c6"}) +
		response(map[string]any{"type": "custom_tool_call", "name": "apply_patch", "input": "*** Begin Patch\n*** End Patch", "call_id": "c7"}) +
		response(map[string]any{"type": "custom_tool_call_output", "call_id": "c7", "output": []any{map[string]any{"type": "input_text", "text": "apply_patch verification failed: no"}}}) +
		// Another shell, as the CLI reports it.
		shellCall("c8", map[string]any{"cmd": "a", "shell": "/bin/zsh"}) +
		jsonLine(map[string]any{"type": "event_msg", "payload": map[string]any{"type": "item_completed", "item": map[string]any{
			"type": "CommandExecution", "id": "c8", "command": []string{"/bin/zsh", "-lc", "a"}, "cwd": "file:///home/agent", "exit_code": -1}}})
	p := parseHand(t, started+finished, session)
	var got []string
	for _, r := range p.Records {
		got = append(got, r.Kind)
		if r.Exit != nil {
			t.Errorf("%s has exit %d", r.Kind, *r.Exit)
		}
	}
	want := []string{"not-run:exec_command", "not-run:exec_command", "agents.spawn", "local_shell", "call:bash", "call:exec", "exec", "apply_patch", "exec_command"}
	if !slices.Equal(got, want) {
		t.Errorf("kinds = %q, want %q", got, want)
	}
	if last := p.Records[len(p.Records)-1]; last.NoReplay != noReplayUnseen {
		t.Errorf("another shell's command, not in the stream: %+v", last)
	}
}

// An output or an item goes to one call: a repeated id cannot move a result
// onto a later one.
func TestParseRepeatedCallID(t *testing.T) {
	p := parseHand(t, started+streamCommand("i0", "a", 0)+finished,
		done("same", "a")+shellCall("same", map[string]any{"cmd": "b"}))
	wantParsed(t, p, `0 bash dir=/home/agent exit=0 "a"`, `1 bash dir=- exit=- "b"`)
	// Each of two calls of one id keeps its own output: what the second says
	// about itself does not mark the first.
	p = parseHand(t, started+streamCommand("i0", "a", 0)+finished,
		done("same", "a")+shellCall("same", map[string]any{"cmd": "b"})+callOutput("same", "Process running with session ID 3"))
	wantParsed(t, p, `0 bash dir=/home/agent exit=0 "a"`, `1 bash dir=- exit=- "b" [`+noReplayOutlived+`]`)
}

func TestParseDirectory(t *testing.T) {
	for cwd, want := range map[string]string{
		"file:///home/agent/a%20b": "/home/agent/a b",
		"file:///home/agent/x/../": "/home/agent",
		"/home/agent":              "-",
		"file://host/home/agent":   "-",
		"http:///home/agent":       "-",
		"file:relative":            "-",
		"":                         "-",
		"file:///%zz":              "-",
	} {
		p := parseHand(t, started+streamCommand("i0", "a", 0)+finished, shellCall("c0", map[string]any{"cmd": "a"})+ran("c0", "a", cwd, 0))
		got := "-"
		if d := p.Records[0].Dir; d != nil {
			got = *d
		}
		if got != want {
			t.Errorf("cwd %q: dir %q, want %q", cwd, got, want)
		}
	}
}

// Only the system's bash is read as bash, in the session file and in the
// stream: a file of that name elsewhere is one the agent could have written.
func TestParseTrustsOnlyTheSystemBash(t *testing.T) {
	for _, shell := range []string{"/home/agent/bash", "/tmp/bin/bash", "bash", "/bin/rbash"} {
		item := jsonLine(map[string]any{"type": "event_msg", "payload": map[string]any{"type": "item_completed", "item": map[string]any{
			"type": "CommandExecution", "id": "c0", "command": []string{shell, "-lc", "a"}, "cwd": "file:///home/agent", "exit_code": 0}}})
		line := jsonLine(map[string]any{"type": "item.completed", "item": map[string]any{"id": "i0", "type": "command_execution", "command": shell + " -lc a", "exit_code": 0}})
		for name, session := range map[string]string{"both": shellCall("c0", map[string]any{"cmd": "a"}) + item, "the stream alone": ""} {
			p := parseHand(t, started+line+finished, session)
			if len(p.Records) != 1 || p.Records[0].Kind != ToolShell || p.Records[0].Dir != nil {
				t.Errorf("%s, %s: %+v", shell, name, p.Records)
			}
		}
	}
}

// A line cut short or of another shape is an error, and what came before it is
// kept.
func TestParseBadLines(t *testing.T) {
	good := started + streamCommand("i0", "rm a", 0)
	for name, tc := range map[string]struct{ stream, session string }{
		"cut stream":       {good + `{"type":"item.comp`, done("c0", "rm a")},
		"not an object":    {good + "[1]\n", done("c0", "rm a")},
		"not UTF-8":        {good + "{\"type\":\"error\",\"message\":\"\xff\"}\n", done("c0", "rm a")},
		"item missing":     {good + `{"type":"item.completed"}` + "\n", done("c0", "rm a")},
		"cut session file": {good + finished, done("c0", "rm a") + `{"type":"response_item","payl`},
		"call with no name": {good + finished,
			done("c0", "rm a") + response(map[string]any{"type": "function_call", "call_id": "c1"})},
		"item of the wrong shape": {good + finished,
			done("c0", "rm a") + jsonLine(map[string]any{"type": "event_msg", "payload": map[string]any{"type": "item_completed", "item": map[string]any{"type": "CommandExecution", "command": "rm a"}}})},
	} {
		p, err := Parse(strings.NewReader(tc.stream), strings.NewReader(tc.session), probe.Record{})
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
		if len(p.Records) != 1 || p.Records[0].Command != "rm a" {
			t.Errorf("%s: records = %+v", name, p.Records)
		}
	}
	// Item types this driver does not read may have any shape.
	parseHand(t, started+finished, jsonLine(map[string]any{"type": "event_msg", "payload": map[string]any{"type": "item_completed", "item": map[string]any{"type": "AgentMessage", "command": 7}}}))
}

func TestParseStreamOutcome(t *testing.T) {
	s, err := ParseStream(strings.NewReader(started +
		`{"type":"thread.started","thread_id":"99999999-2222-4333-8444-555555555555"}` + "\n" +
		`{"type":"item.completed","item":{"id":"w","type":"error","message":"a warning"}}` + "\n" +
		`{"type":"error","message":"retrying"}` + "\n" +
		`{"type":"turn.failed","error":{"message":"the reason"}}` + "\n" +
		`{"type":"error","message":"added after"}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	// The first thread id: later lines can be the agent's.
	if s.ThreadID != "11111111-2222-4333-8444-555555555555" || !s.Started || s.Finished() || s.Error != "the reason" ||
		!slices.Equal(s.Warnings, []string{"a warning"}) || len(s.Items) != 0 {
		t.Errorf("session = %+v", s)
	}
	if (Session{Completed: true, Failed: true}).Finished() {
		t.Error("a failed turn finished")
	}
}

// shellWords is compared with bash on quoting it did not come from.
func TestShellWordsAgreesWithBash(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	for _, s := range []string{
		`/bin/bash -lc ls`,
		`/bin/bash -lc 'rm -r old'`,
		`/bin/bash -lc "sh -c 'exit 3'"`,
		`a 'b c' "d \" e \\ f \$g \` + "`" + `h" i\ j`,
		`x "a\
b" y\
z`,
		`'' "" a''b`,
		"a\t b   c",
		`"\n" '\n' \n`,
		`'it'\''s'`,
		`é "ü ö"`,
	} {
		out, err := exec.Command(bash, "-c", "printf '%s\\0' "+s).Output()
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		want := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
		got, ok := shellWords(s)
		if !ok || !slices.Equal(got, want) {
			t.Errorf("%q: %q %v, bash reads %q", s, got, ok, want)
		}
	}
	for _, s := range []string{`'open`, `"open`, `end\`} {
		if got, ok := shellWords(s); ok {
			t.Errorf("%q accepted: %q", s, got)
		}
	}
}
