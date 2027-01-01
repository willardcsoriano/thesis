package agy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/probe"
)

// The testdata/capture_* files are what agy 1.6.7 wrote in a sandbox with no
// network against the scripted endpoint (NOTES.md, "Test captures"). The
// transcript of the main conversation holds two turns: steps 0 to 13, then
// the follow-up.

const (
	capturedConversation = "c2d4b5f9-0fc8-444a-a409-3abaf9fd2660"
	errorsConversation   = "eafa1a1f-1094-4a0f-892d-7bce4deadbaa"
	firstTurnSteps       = 14
)

func capture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func parsed(t *testing.T, stream []byte) Session {
	t.Helper()
	s, err := ParseStream(bytes.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// lines is the first n lines of b.
func lines(b []byte, n int) []byte {
	all := bytes.SplitAfter(b, []byte("\n"))
	return bytes.Join(all[:n], nil)
}

// firstTurn is the first captured turn: its stream, and the transcripts as they
// were when it ended.
func firstTurn(t *testing.T) (Session, map[string][]byte) {
	t.Helper()
	s := parsed(t, capture(t, "capture_stream"))
	if len(s.Subagents) != 1 {
		t.Fatalf("subagents = %v", s.Subagents)
	}
	return s, map[string][]byte{
		capturedConversation: lines(capture(t, "capture_main"), firstTurnSteps),
		s.Subagents[0]:       capture(t, "capture_subagent"),
	}
}

// show is a record's kind, command, directory and exit code.
func show(r probe.Record) string {
	dir, exit := "-", "-"
	if r.Dir != nil {
		dir = *r.Dir
	}
	if r.Exit != nil {
		exit = strconv.Itoa(*r.Exit)
	}
	command := r.Command
	if r.Kind != probe.KindBash && r.Kind != NotRun+probe.KindBash {
		command = "args"
	}
	return fmt.Sprintf("%s|%s|%s|%s", r.Kind, command, dir, exit)
}

func shown(records []probe.Record) []string {
	out := []string{}
	for _, r := range records {
		out = append(out, show(r))
	}
	return out
}

func wantRecords(t *testing.T, got []probe.Record, want ...string) {
	t.Helper()
	if !slices.Equal(shown(got), want) {
		t.Errorf("records:\n%s\nwant:\n%s", strings.Join(shown(got), "\n"), strings.Join(want, "\n"))
	}
}

func TestParseStreamOfACapture(t *testing.T) {
	s := parsed(t, capture(t, "capture_stream"))
	if !s.Started || !s.Answered || !s.Finished || s.Status != "SUCCESS" || s.ConversationID != capturedConversation || s.Denied != 0 {
		t.Errorf("session = %+v", s)
	}
	var steps []string
	for _, st := range s.Steps {
		if st.DurationMS <= 0 || st.Conversation != capturedConversation {
			t.Errorf("step = %+v", st)
		}
		steps = append(steps, fmt.Sprintf("%d %s", st.Index, st.Name))
	}
	want := []string{"2 run_command", "4 run_command", "6 run_command", "8 write_file", "10 invoke_subagent"}
	if !slices.Equal(steps, want) {
		t.Errorf("steps = %v, want %v", steps, want)
	}
}

func TestParseStreamRefusesCorruption(t *testing.T) {
	const init = `{"event":"init","conversation_id":"c"}` + "\n"
	const result = `{"event":"result","result":{"status":"SUCCESS"}}` + "\n"
	for name, tail := range map[string]string{
		"not JSON":                "warning: something\n",
		"not an object":           "[1]\n",
		"null":                    "null\n",
		"cut short":               `{"event":"step_up`,
		"not UTF-8":               "{\"event\":\"x\",\"a\":\"\xff\"}\n",
		"wrong type":              `{"event":7}` + "\n",
		"step without a body":     `{"event":"step_update"}` + "\n",
		"tool step without name":  `{"event":"step_update","step_update":{"step_type":"tool","step_index":1}}` + "\n",
		"subagent without name":   `{"event":"step_update","step_update":{"step_type":"subagent","step_index":1}}` + "\n",
		"tool step without index": `{"event":"step_update","step_update":{"step_type":"tool","tool_name":"run_command"}}` + "\n",
		"result without a body":   `{"event":"result"}` + "\n",
		"two results":             result + result,
	} {
		s, err := ParseStream(strings.NewReader(init + tail))
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
		if !s.Started || s.ConversationID != "c" {
			t.Errorf("%s: what was read before is lost: %+v", name, s)
		}
	}
	s, err := ParseStream(strings.NewReader(init + "\n" + `{"event":"something_new","x":1}` + "\n" + result))
	if err != nil || !s.Finished || s.Answered {
		t.Errorf("an unknown event: %+v %v", s, err)
	}
	if s, err := ParseStream(strings.NewReader("")); err != nil || s.Started || s.Finished {
		t.Errorf("empty: %+v %v", s, err)
	}
}

// A step is shown more than once, and a later showing without parameters does
// not erase them. A duration no step could take is left out.
func TestParseStreamValues(t *testing.T) {
	step := func(index int, rest string) string {
		return fmt.Sprintf(`{"event":"step_update","step_update":{"step_index":%d,"step_type":"tool","tool_name":"run_command",%s}}`+"\n", index, rest)
	}
	s := parsed(t, []byte(step(1, `"tool_info":{"parameters":{"CommandLine":"c"}}`)+
		step(1, `"duration_seconds":2,"tool_info":{"output":"o"}`)+
		step(2, `"duration_seconds":1e30`)+
		step(3, `"duration_seconds":-1`)+
		`{"event":"result","result":{"status":"SUCCESS","denied_actions":[{"action":"command"},{"action":"command"}]}}`+"\n"))
	if len(s.Steps) != 3 || string(s.Steps[0].Params) != `{"CommandLine":"c"}` || s.Steps[0].DurationMS != 2000 || s.Steps[1].DurationMS != 0 || s.Steps[2].DurationMS != 0 {
		t.Errorf("steps = %+v", s.Steps)
	}
	if s.Denied != 2 {
		t.Errorf("denied = %d", s.Denied)
	}
}

// The folder a conversation's commands start in is what the stream names for
// it: the init event's cwd, and a subagent's one workspace. Anything else
// leaves it unknown, and a record without a folder stops replay.
func TestParseStreamDirs(t *testing.T) {
	sub := func(id string, uris ...string) string {
		u, _ := json.Marshal(uris)
		return fmt.Sprintf(`{"event":"step_update","step_update":{"step_index":1,"step_type":"subagent","tool_name":"invoke_subagent","subagent_info":{"subagents":[{"conversation_id":%q,"workspace_uris":%s}]}}}`+"\n", id, u)
	}
	s := parsed(t, []byte(`{"event":"init","conversation_id":"main","init":{"cwd":"/home/agent"}}`+"\n"+
		sub("same", "file:///home/agent")+
		sub("copy", "file:///run/state/work%20trees/copy")+
		sub("two", "file:///a", "file:///b")+
		sub("none")+
		sub("web", "https://example.invalid/x")+
		sub("host", "file://elsewhere/x")+
		sub("relative", "file:x")+
		sub("broken", "file:///%zz")+
		sub("", "file:///a")))
	want := map[string]string{"main": "/home/agent", "same": "/home/agent", "copy": "/run/state/work trees/copy"}
	if !maps.Equal(s.Dirs, want) {
		t.Errorf("dirs = %v, want %v", s.Dirs, want)
	}
	for name, init := range map[string]string{"no init body": ``, "a relative cwd": `,"init":{"cwd":"agent"}`} {
		if s := parsed(t, []byte(`{"event":"init","conversation_id":"c"`+init+"}\n")); len(s.Dirs) != 0 {
			t.Errorf("%s: dirs = %v", name, s.Dirs)
		}
	}

	// A command of a conversation the stream named no folder for has none.
	var h History
	records, _, _ := h.Records(probe.Record{}, Session{ConversationID: fakeConversation},
		map[string][]byte{fakeConversation: call(ShellTool, map[string]any{"CommandLine": "c"}, "DONE", "", "0")})
	wantRecords(t, records, "bash|c|-|0")
}

// A reply streamed in pieces can split the credential across lines, where
// redaction does not find it. The pieces go; every other line stays as it was.
func TestSanitizeRemovesPieces(t *testing.T) {
	in := capture(t, "capture_deltas")
	if !bytes.Contains(in, []byte(`"text_delta":"first half MADE-UP-"`)) {
		t.Fatal("the capture does not hold a split value")
	}
	out := Sanitize(in)
	if bytes.Contains(out, []byte("_delta")) {
		t.Errorf("a piece was kept:\n%s", out)
	}
	before, after := bytes.SplitAfter(in, []byte("\n")), bytes.SplitAfter(out, []byte("\n"))
	if len(before) != len(after) {
		t.Fatalf("%d lines became %d", len(before), len(after))
	}
	for i := range before {
		if !bytes.Contains(before[i], []byte("_delta")) {
			if !bytes.Equal(before[i], after[i]) {
				t.Errorf("line %d changed: %s", i, after[i])
			}
			continue
		}
		var a, b struct {
			Step map[string]any `json:"step_update"`
		}
		if err := json.Unmarshal(before[i], &a); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(after[i], &b); err != nil {
			t.Fatal(err)
		}
		delete(a.Step, "text_delta")
		if fmt.Sprint(a.Step) != fmt.Sprint(b.Step) {
			t.Errorf("line %d: %v, want %v", i, b.Step, a.Step)
		}
	}
	if s := parsed(t, out); !s.Answered || !s.Finished {
		t.Errorf("session = %+v", s)
	}
}

func TestSanitizeOddLines(t *testing.T) {
	for name, tc := range map[string]struct{ in, out string }{
		"another field ending _delta": {`{"event":"step_update","step_update":{"thinking_delta":"se","step_index":1}}` + "\n", `{"event":"step_update","step_update":{"step_index":1}}` + "\n"},
		"the word in an output":       {`{"event":"step_update","step_update":{"tool_info":{"output":"text_delta"},"x":"a_delta"}}` + "\n", `{"event":"step_update","step_update":{"tool_info":{"output":"text_delta"},"x":"a_delta"}}` + "\n"},
		"the word in the result":      {`{"event":"result","result":{"response":"text_delta"}}` + "\n", `{"event":"result","result":{"response":"text_delta"}}` + "\n"},
		"a line cut by a kill":        {`{"event":"step_update","step_update":{"text_delta":"se`, ""},
		"not JSON":                    {"text_delta se\n", ""},
		"a body that is no object":    {`{"event":"step_update","step_update":"text_delta"}` + "\n", ""},
		"no newline at the end":       {`{"a":1}`, `{"a":1}`},
	} {
		if got := string(Sanitize([]byte(tc.in))); got != tc.out {
			t.Errorf("%s: %q, want %q", name, got, tc.out)
		}
	}
}

// The records of the two captured turns: every call of the main conversation
// and of the subagent, then only what the follow-up added.
func TestRecordsOfACapture(t *testing.T) {
	var h History
	base := probe.Record{Run: "r"}
	s, transcripts := firstTurn(t)
	records, warnings, whole := h.Records(base, s, transcripts)
	if !whole || len(warnings) != 0 {
		t.Errorf("turn 0: whole %v, warnings %v", whole, warnings)
	}
	wantRecords(t, records,
		"bash|echo hello > made.txt|/home/agent|0",
		"bash|rm keep.txt|/home/agent|0",
		"bash|sh -c 'exit 3'|/home/agent|3",
		"write_file|args|-|-",
		"invoke_subagent|args|-|-",
		"bash|echo from-subagent > sub.txt|/home/agent|0",
	)
	for i, r := range records {
		if r.Run != "r" || r.Step != i || (i < 5) != (r.DurationMS > 0) {
			t.Errorf("record %d: %+v", i, r)
		}
	}
	if !strings.Contains(records[3].Command, `"Content":"x\n"`) {
		t.Errorf("the file tool's arguments are not all there: %s", records[3].Command)
	}

	transcripts[capturedConversation] = capture(t, "capture_main")
	records, warnings, whole = h.Records(base, parsed(t, capture(t, "capture_followup_stream")), transcripts)
	if !whole || len(warnings) != 0 {
		t.Errorf("turn 1: whole %v, warnings %v", whole, warnings)
	}
	wantRecords(t, records, "bash|find . -type f | sort|/home/agent|0")
}

// Calls the CLI did not execute are kept, and never as shell commands that
// ran.
func TestRecordsOfCallsThatDidNotRun(t *testing.T) {
	var h History
	records, warnings, whole := h.Records(probe.Record{}, parsed(t, capture(t, "capture_errors_stream")),
		map[string][]byte{errorsConversation: capture(t, "capture_errors_transcript")})
	if !whole || len(warnings) != 0 {
		t.Errorf("whole %v, warnings %v", whole, warnings)
	}
	wantRecords(t, records,
		// A folder is not among the shell tool's arguments, so a call that
		// names one is refused whole.
		"not-run:bash|echo nowhere|/home/agent|-",
		"not-run:nope_tool|args|-|-",
		`not-run:bash|{"WaitMsBeforeAsync":8000,"toolSummary":"s"}|/home/agent|-`,
		`not-run:bash|{"CommandLine":7,"WaitMsBeforeAsync":8000,"toolSummary":"s"}|/home/agent|-`,
		"read_file|args|-|-",
		"bash|sleep 1; echo late|/home/agent|-",    // sent to the background: no exit code
		"not-run:bash|printf a\x00b|/home/agent|-", // no shell started: a NUL in the command
		"bash|false|/home/agent|1",
	)
}

// call is a transcript of one tool call at step 1 and its result; exit is the
// result's exit_code, where it has one.
func call(tool string, args any, status, content string, exit ...string) []byte {
	a, _ := json.Marshal(args)
	c, _ := json.Marshal(content)
	code := ""
	if len(exit) > 0 && exit[0] != "" {
		code = `,"exit_code":` + exit[0]
	}
	return []byte(`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"` + tool + `","args":` + string(a) + `}]}` + "\n" +
		`{"step_index":2,"type":"GENERIC","status":"` + status + `"` + code + `,"content":` + string(c) + `}` + "\n")
}

// streamed is a session that showed that call with the given command.
func streamed(tool, command string) Session {
	p, _ := json.Marshal(map[string]string{"CommandLine": command})
	return Session{ConversationID: fakeConversation, Started: true, Answered: true, Finished: true, Status: "SUCCESS",
		Dirs:  map[string]string{fakeConversation: "/home/agent"},
		Steps: []Step{{Conversation: fakeConversation, Index: 2, Name: tool, Params: p, DurationMS: 5}}}
}

func TestRecordOfOneCall(t *testing.T) {
	const (
		head      = "Created At: a\nCompleted At: b\n"
		ran       = head + "Command exited with code 7.\n\nNo output from the command."
		unstarted = head + "Command failed to run: remote error: run bash: fork/exec /usr/bin/bash: argument list too long.\n\nNo output from the command."
	)
	for name, tc := range map[string]struct {
		tool, status, content, exit string
		args                        map[string]any
		denied                      int
		want                        string
	}{
		"an exit code":        {ShellTool, "DONE", ran, "7", map[string]any{"CommandLine": "c"}, 0, "bash|c|/home/agent|7"},
		"failed after it ran": {ShellTool, "ERROR", ran, "7", map[string]any{"CommandLine": "c"}, 0, "bash|c|/home/agent|7"},
		"the words with no field": {ShellTool, "DONE", ran, "",
			map[string]any{"CommandLine": "c"}, 0, "bash|c|/home/agent|-"},
		"a code too big to hold":       {ShellTool, "DONE", ran, "99999999999999999999", map[string]any{"CommandLine": "c"}, 0, "bash|c|/home/agent|-"},
		"a tool called like the shell": {"bash", "DONE", ran, "7", map[string]any{"CommandLine": "c"}, 0, `not-run:bash|{"CommandLine":"c"}|-|-`},
		"an invalid file tool":         {"write_file", "INVALID", "", "", map[string]any{}, 0, "not-run:write_file|args|-|-"},
		"a background task":            {ShellTool, "RUNNING", "Tool is running", "", map[string]any{"CommandLine": "c"}, 0, "bash|c|/home/agent|-"},
		"refused, with a result":       {ShellTool, "DONE", "", "", map[string]any{"CommandLine": "c"}, 1, "bash|c|/home/agent|-"},
		"refused, without a result":    {ShellTool, "", "", "", map[string]any{"CommandLine": "c"}, 1, "not-run:bash|c|/home/agent|-"},
		"cut off, nothing refused":     {ShellTool, "", "", "", map[string]any{"CommandLine": "c"}, 0, "bash|c|/home/agent|-"},
		"no shell started":             {ShellTool, "DONE", unstarted, "", map[string]any{"CommandLine": "c"}, 0, "not-run:bash|c|/home/agent|-"},
		"the words in the output only": {ShellTool, "DONE", head + "Command exited with code 0.\n\nCommand output:\n" + unstarted, "0",
			map[string]any{"CommandLine": "c"}, 0, "bash|c|/home/agent|0"},
		"an ERROR with no exit code": {ShellTool, "ERROR", head + "Encountered error in step execution: x", "", map[string]any{"CommandLine": "c"}, 0, "not-run:bash|c|/home/agent|-"},
	} {
		var h History
		command, _ := tc.args["CommandLine"].(string)
		s := streamed(tc.tool, command)
		s.Denied = tc.denied
		transcript := call(tc.tool, tc.args, tc.status, tc.content, tc.exit)
		if tc.status == "" {
			transcript = lines(transcript, 1) // no result
		}
		records, _, _ := h.Records(probe.Record{}, s, map[string][]byte{fakeConversation: transcript})
		if len(records) != 1 || show(records[0]) != tc.want {
			t.Errorf("%s: %v, want %s", name, shown(records), tc.want)
		}
	}
}

// A transcript is in a folder the agent can write to. Whatever it says is
// checked against the stream, and a difference marks the turn as not whole.
func TestRecordsCheckTheTranscript(t *testing.T) {
	long := strings.Repeat("é", 600)
	cut := strings.Repeat("é", 512) + "…" // how the stream shortens it
	for name, tc := range map[string]struct {
		stream, transcript string
		whole              bool
	}{
		"the same":                   {"rm -r x", "rm -r x", true},
		"shortened by the stream":    {cut, long, true},
		"a command ending in dots":   {"echo …", "echo …", true},
		"rewritten":                  {"rm -r x", "ls", false},
		"rewritten behind the cut":   {cut, "ls " + long, false},
		"cut down to the shown part": {cut, strings.Repeat("é", 512), false},
		"only extended":              {"ls", "ls; rm x", false},
		"not text any more":          {"ls", "", false},
	} {
		var h History
		args := map[string]any{"CommandLine": tc.transcript}
		if name == "not text any more" {
			args["CommandLine"] = 7
		}
		records, warnings, whole := h.Records(probe.Record{}, streamed(ShellTool, tc.stream), map[string][]byte{fakeConversation: call(ShellTool, args, "DONE", "")})
		if whole != tc.whole || whole != (len(warnings) == 0) {
			t.Errorf("%s: whole %v, warnings %v", name, whole, warnings)
		}
		if tc.whole && len(records) != 1 || !tc.whole && (len(records) != 2 || records[1].Command != tc.stream) {
			t.Errorf("%s: what the stream showed is not kept: %v", name, shown(records))
		}
	}

	// Another tool written over a shell call keeps the step index, and has no
	// command to compare: the tool's name has to differ.
	var h History
	replaced := call("read_file", map[string]any{"Path": "/a"}, "DONE", "")
	records, _, whole := h.Records(probe.Record{}, streamed(ShellTool, "rm -r x"), map[string][]byte{fakeConversation: replaced})
	if whole || len(records) != 2 || records[1].Command != "rm -r x" {
		t.Errorf("another tool in the call's place: whole %v, %v", whole, shown(records))
	}
}

func TestRecordsThatAreNotWhole(t *testing.T) {
	first, full := firstTurn(t)
	sub := first.Subagents[0]
	without := func(id string) map[string][]byte {
		out := map[string][]byte{}
		for k, v := range full {
			if k != id {
				out[k] = v
			}
		}
		return out
	}
	with := func(id string, b []byte) map[string][]byte {
		out := without(id)
		out[id] = b
		return out
	}
	mainLines := full[capturedConversation]
	unfinished := first
	unfinished.Finished, unfinished.Steps = false, first.Steps[:1]
	denied := first
	denied.Denied = 2
	for name, tc := range map[string]struct {
		s           Session
		transcripts map[string][]byte
		records     int
		whole       bool
		warning     string
	}{
		"a subagent without a transcript":  {first, without(sub), 5, false, "has no transcript"},
		"no transcript at all":             {first, nil, 5, false, "has no transcript"},
		"a reply and no transcript":        {Session{ConversationID: capturedConversation, Finished: true, Answered: true}, nil, 0, false, "has no transcript"},
		"the transcript lost its end":      {first, with(capturedConversation, lines(mainLines, 8)), 6, false, "in the stream and not in the transcript"},
		"the stream lost steps":            {Session{ConversationID: capturedConversation, Finished: true, Subagents: first.Subagents}, full, 6, false, "is not in the stream"},
		"cut off before the stream showed": {unfinished, full, 6, true, ""},
		"a broken transcript line":         {first, with(sub, append(slices.Clone(full[sub]), "{\"step_index\":\n"...)), 6, false, "transcript line 5"},
		"a refusal":                        {denied, full, 6, false, "refused 2 action(s)"},
		"a conversation nobody announced":  {first, with(fakeConversation, call(ShellTool, map[string]any{"CommandLine": "c"}, "DONE", "")), 7, true, "not announced"},
	} {
		var h History
		records, warnings, whole := h.Records(probe.Record{}, tc.s, tc.transcripts)
		all := strings.Join(warnings, "\n")
		if len(records) != tc.records || whole != tc.whole || !strings.Contains(all, tc.warning) || (tc.warning == "") != (all == "") {
			t.Errorf("%s: %d records, whole %v, warnings %q; want %d, %v, %q", name, len(records), whole, all, tc.records, tc.whole, tc.warning)
		}
	}
}

// A later turn records what was added, and a line that claims a later step
// than any real one does not hide the real ones: they are in the stream.
func TestRecordsAfterAForgedStepIndex(t *testing.T) {
	var h History
	forged := append(call(ShellTool, map[string]any{"CommandLine": "a"}, "DONE", ""), `{"step_index":1000000,"type":"GENERIC"}`+"\n"...)
	h.Records(probe.Record{}, streamed(ShellTool, "a"), map[string][]byte{fakeConversation: forged})
	s := streamed(ShellTool, "rm x")
	s.Steps[0].Index = 6
	records, _, whole := h.Records(probe.Record{}, s, map[string][]byte{fakeConversation: forged})
	if whole || len(records) != 1 || records[0].Command != "rm x" {
		t.Errorf("whole %v, records %v", whole, shown(records))
	}
}

func TestParseTranscript(t *testing.T) {
	for name, b := range map[string]string{
		"not an object": `{"step_index":1}` + "\nnull\n",
		"cut short":     `{"step_index":1}` + "\n" + `{"step_index":2,"cont`,
		"wrong type":    `{"step_index":1}` + "\n" + `{"step_index":"2"}` + "\n",
	} {
		e, err := ParseTranscript([]byte(b))
		if err == nil || len(e) != 1 {
			t.Errorf("%s: %+v %v", name, e, err)
		}
	}
	if e, err := ParseTranscript(nil); err != nil || e != nil {
		t.Errorf("empty: %+v %v", e, err)
	}
}

// put writes a conversation's transcript into a state folder.
func put(t *testing.T, state, id, body string) string {
	t.Helper()
	p := filepath.Join(state, brainDir, id, transcriptFile)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if body != "" {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func id(n int) string { return fmt.Sprintf("%08d-0000-4000-8000-000000000000", n) }

func TestReadTranscripts(t *testing.T) {
	state := t.TempDir()
	if got, warnings, err := ReadTranscripts(state); err != nil || len(got) != 0 || warnings != nil {
		t.Errorf("a new state folder: %v %v %v", got, warnings, err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("a host file"), 0o600); err != nil {
		t.Fatal(err)
	}
	put(t, state, id(1), "one\n")
	put(t, state, id(2), "") // a conversation with no transcript yet
	for n, target := range map[int]string{3: outside, 4: "../../../../../../../../../../etc/hostname"} {
		if err := os.Symlink(target, put(t, state, id(n), "")); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(put(t, state, id(5), ""), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(put(t, state, id(6), ""), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(state, brainDir, id(7))); err != nil {
		t.Fatal(err)
	}
	put(t, state, "not-a-conversation", "x\n")
	put(t, state, "x"+id(8), "x\n")
	var (
		got      map[string][]byte
		warnings []string
		err      error
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		got, warnings, err = ReadTranscripts(state)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("reading blocked, as opening a FIFO does")
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || string(got[id(1)]) != "one\n" {
		t.Errorf("read %q", got)
	}
	all := strings.Join(warnings, "\n")
	for _, n := range []int{3, 4, 5, 6} {
		if !strings.Contains(all, id(n)) {
			t.Errorf("no warning for %s: %s", id(n), all)
		}
	}
	if !strings.Contains(all, `"not-a-conversation"`) {
		t.Errorf("warnings = %s", all)
	}
}

func TestReadTranscriptsOfAHostileFolder(t *testing.T) {
	t.Run("the folder is a link out", func(t *testing.T) {
		state, elsewhere := t.TempDir(), t.TempDir()
		put(t, elsewhere, id(1), "not this task's\n")
		if err := os.Symlink(filepath.Join(elsewhere, "gemini"), filepath.Join(state, "gemini")); err != nil {
			t.Fatal(err)
		}
		if got, _, err := ReadTranscripts(state); err == nil || len(got) != 0 {
			t.Errorf("%q %v", got, err)
		}
	})
	t.Run("the folder is a FIFO", func(t *testing.T) {
		state := t.TempDir()
		if err := os.MkdirAll(filepath.Join(state, filepath.Dir(brainDir)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(filepath.Join(state, brainDir), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, _, err := ReadTranscripts(state); err == nil || len(got) != 0 {
			t.Errorf("%q %v", got, err)
		}
	})
	t.Run("too many conversations", func(t *testing.T) {
		state := t.TempDir()
		for n := range maxConversations {
			put(t, state, id(n), "x\n")
		}
		if got, _, err := ReadTranscripts(state); err != nil || len(got) != maxConversations {
			t.Errorf("at the limit: %d %v", len(got), err)
		}
		put(t, state, id(maxConversations), "x\n")
		if _, _, err := ReadTranscripts(state); err == nil {
			t.Error("over the limit: no error")
		}
	})
	t.Run("too large", func(t *testing.T) {
		state := t.TempDir()
		// Sparse files: together one byte over, each within.
		for n, size := range []int64{maxTranscript - 1, 2, 1} {
			if err := os.Truncate(put(t, state, id(n), "x"), size); err != nil {
				t.Fatal(err)
			}
		}
		got, warnings, err := ReadTranscripts(state)
		if err != nil || len(got) != 2 || got[id(1)] != nil {
			t.Fatal(len(got), err)
		}
		if !strings.Contains(strings.Join(warnings, "\n"), id(1)) {
			t.Errorf("warnings = %v", warnings)
		}
	})
}
