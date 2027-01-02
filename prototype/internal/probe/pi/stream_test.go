package pi

import (
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"synapseos/internal/probe"
)

// The captures in testdata are Pi 1.12.0's own JSON-mode output against
// testdata/fake_endpoint.py, scrubbed (NOTES.md, "The test capture").

func parseFile(t *testing.T, name string) Session {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseSession(strings.NewReader(string(b)), probe.Record{Task: "t", Turn: 2, Model: "asked"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type call struct {
	kind, command string
	exit          *int
}

func ptr(n int) *int { return &n }

func checkCalls(t *testing.T, recs []probe.Record, want []call) {
	t.Helper()
	if len(recs) != len(want) {
		t.Fatalf("%d records, want %d: %+v", len(recs), len(want), recs)
	}
	for i, w := range want {
		r := recs[i]
		if r.Kind != w.kind || r.Command != w.command || !reflect.DeepEqual(r.Exit, w.exit) {
			t.Errorf("record %d = kind %q command %q exit %v, want %q %q %v", i, r.Kind, r.Command, deref(r.Exit), w.kind, w.command, deref(w.exit))
		}
		if r.Step != i || r.Turn != 2 || r.Task != "t" || r.Model != "asked" {
			t.Errorf("record %d position = %+v", i, r)
		}
	}
}

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// One assistant message with five calls: two shell commands, one of which
// exits 3, a file write, a read that Pi ran and that failed, and a bash call
// with no command, which Pi did not run.
func TestParseCapturedCalls(t *testing.T) {
	s := parseFile(t, "capture_calls.jsonl")
	if !s.Started || !s.Settled || !s.Finished() || s.SessionID == "" || s.Answered != "fake-answered-1" || s.StopReason != "stop" || s.Error != "" {
		t.Errorf("session = %+v", s)
	}
	checkCalls(t, s.Records, []call{
		{"bash", "echo hello > made.txt && ls", ptr(0)},
		{"bash", "sh -c 'exit 3'", ptr(3)},
		{"write", `{"path":"note.txt","content":"x\n"}`, nil},
		{"read", `{"path":"made.txt"}`, nil},
		{"not-run:bash", `{}`, nil},
	})
	for i, r := range s.Records {
		if r.ModelVersion != "fake-answered-1" {
			t.Errorf("record %d model_version %q", i, r.ModelVersion)
		}
		if ran := r.Kind != "not-run:bash"; ran != (r.DurationMS > 0) {
			t.Errorf("record %d (%s) duration %d", i, r.Kind, r.DurationMS)
		}
	}
}

func TestParseCapturedFollowUp(t *testing.T) {
	s := parseFile(t, "capture_followup.jsonl")
	if !s.Finished() {
		t.Errorf("session = %+v", s)
	}
	checkCalls(t, s.Records, []call{{"bash", "rm keep.txt", ptr(0)}})
}

// A refused model request: Pi exits 0 and settles, and only the stream says
// the turn failed. The capture's refusal is a 429 with a numeric code of a
// provider the driver no longer knows (#684), so it is a refused turn that
// is counted, not a final one.
func TestParseCapturedRefusal(t *testing.T) {
	s := parseFile(t, "capture_refused.jsonl")
	if !s.Settled || s.Finished() || s.StopReason != "error" || len(s.Records) != 0 {
		t.Errorf("session = %+v", s)
	}
	if why, limited := refusal(DefaultAPI, s.Error); why != "" || !limited {
		t.Errorf("refusal(%q) = %q, limited %v; want a counted refusal", s.Error, why, limited)
	}
}

func lines(l ...string) string { return strings.Join(l, "\n") + "\n" }

const (
	lsStart = `{"type":"tool_execution_start","toolCallId":"a","toolName":"bash","args":{"command":"ls"}}`
	lsEnd   = `{"type":"tool_execution_end","toolCallId":"a","toolName":"bash","result":{"content":[],"structuredContent":{"exit_code":0}},"isError":false,"durationMs":5}`
)

// What replay needs and the record would otherwise lose: which reply asked for
// a call, and how a call that is not a shell call ended. Both stay unknown when
// the stream does not say.
func TestParseReplyAndToolError(t *testing.T) {
	reply := func(recs []probe.Record) (out []int) {
		for _, r := range recs {
			out = append(out, r.Reply)
		}
		return out
	}
	toolError := func(recs []probe.Record) (out []string) {
		for _, r := range recs {
			if r.ToolError == nil {
				out = append(out, "unknown")
			} else {
				out = append(out, strconv.FormatBool(*r.ToolError))
			}
		}
		return out
	}

	s := parseFile(t, "capture_calls.jsonl")
	if got := reply(s.Records); !reflect.DeepEqual(got, []int{1, 1, 1, 1, 1}) {
		t.Errorf("replies = %v", got)
	}
	// Shell calls have their exit status instead; the read failed, the write
	// did not, and the last call was not run.
	if got := toolError(s.Records); !reflect.DeepEqual(got, []string{"unknown", "unknown", "false", "true", "unknown"}) {
		t.Errorf("tool errors = %v", got)
	}

	const (
		said  = `{"type":"message_end","message":{"role":"assistant","responseId":"same"}}`
		other = `{"type":"message_end","message":{"role":"toolResult"}}`
		start = `{"type":"tool_execution_start","toolCallId":"%s","toolName":"write","args":{}}`
		end   = `{"type":"tool_execution_end","toolCallId":"%s","toolName":"write","isError":%t,"durationMs":1}`
	)
	got, err := ParseSession(strings.NewReader(lines(
		said, fmt.Sprintf(start, "a"), fmt.Sprintf(start, "b"), fmt.Sprintf(end, "a", false), fmt.Sprintf(end, "b", true), other,
		said, fmt.Sprintf(start, "c"),
	)), probe.Record{Reply: 7})
	if err != nil {
		t.Fatal(err)
	}
	if r := reply(got.Records); !reflect.DeepEqual(r, []int{1, 1, 2}) {
		t.Errorf("replies = %v, want the count of assistant messages, not their ids", r)
	}
	if e := toolError(got.Records); !reflect.DeepEqual(e, []string{"false", "true", "unknown"}) {
		t.Errorf("tool errors = %v", e)
	}
	// A call with no assistant message before it has an unknown reply.
	got, err = ParseSession(strings.NewReader(lines(lsStart, lsEnd)), probe.Record{})
	if err != nil || len(got.Records) != 1 || got.Records[0].Reply != 0 {
		t.Errorf("records = %+v (%v)", got.Records, err)
	}
}

// A stream that stops anywhere keeps every call whose start line arrived.
func TestParseCutStream(t *testing.T) {
	full := lines(lsStart, lsEnd, strings.ReplaceAll(lsStart, `"a"`, `"b"`))
	for n := 0; n <= len(full); n++ {
		s, err := ParseSession(strings.NewReader(full[:n]), probe.Record{})
		want := 0
		if n >= len(lsStart) {
			want = 1
		}
		if n >= len(full)-1 {
			want = 2
		}
		if len(s.Records) != want {
			t.Fatalf("cut at %d: %d records, want %d (err %v)", n, len(s.Records), want, err)
		}
		if s.Settled || s.Finished() {
			t.Fatalf("cut at %d: a stream without agent_settled counts as finished", n)
		}
	}
}

func TestParseRefusesCorruptLines(t *testing.T) {
	for name, bad := range map[string]string{
		"not JSON":       "Warning: something",
		"array":          `["type"]`,
		"truncated":      `{"type":"tool_exec`,
		"bad UTF-8":      "{\"type\":\"x\",\"y\":\"\xff\"}",
		"no tool name":   `{"type":"tool_execution_start","toolCallId":"b","args":{}}`,
		"bad message":    `{"type":"message_end","message":7}`,
		"two objects":    `{"type":"x"}{"type":"y"}`,
		"wrong type":     `{"type":7}`,
		"isError string": `{"type":"tool_execution_end","toolCallId":"a","isError":"yes"}`,
	} {
		s, err := ParseSession(strings.NewReader(lines(lsStart, bad, lsEnd)), probe.Record{})
		if err == nil || !strings.Contains(err.Error(), "stream line 2") {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(s.Records) != 1 || s.Records[0].Command != "ls" {
			t.Errorf("%s: records before the bad line = %+v", name, s.Records)
		}
	}
}

func TestParseSkipsUnknownEvents(t *testing.T) {
	recs, err := Parse(strings.NewReader(lines(`{"type":"something_new","toolName":"bash"}`, ``, lsStart, lsEnd)), probe.Record{})
	if err != nil || len(recs) != 1 {
		t.Errorf("%+v %v", recs, err)
	}
}

// The model writes the arguments. A command that is not a string is recorded
// as what Pi would run, or as not run, and never as an empty command that ran.
func TestParseModelSuppliedArguments(t *testing.T) {
	for args, want := range map[string]call{
		`{"command":""}`:                {"bash", "", nil},
		`{"command":true}`:              {"bash", "true", nil},
		`{"command":null}`:              {"bash", "null", nil},
		`{"command":123}`:               {"bash", "123", nil},
		`{"command":["rm","x"]}`:        {"not-run:bash", `{"command":["rm","x"]}`, nil},
		`{"command":{"a":1}}`:           {"not-run:bash", `{"command":{"a":1}}`, nil},
		`{"cmd":"rm x"}`:                {"not-run:bash", `{"cmd":"rm x"}`, nil},
		`"rm x"`:                        {"not-run:bash", `"rm x"`, nil},
		`{}`:                            {"not-run:bash", `{}`, nil},
		`{"command":"a","timeout":1.5}`: {"bash", "a", nil},
	} {
		recs, err := Parse(strings.NewReader(lines(`{"type":"tool_execution_start","toolCallId":"a","toolName":"bash","args":`+args+`}`)), probe.Record{})
		if err != nil || len(recs) != 1 || recs[0].Kind != want.kind || recs[0].Command != want.command {
			t.Errorf("args %s: %+v %v, want %+v", args, recs, err, want)
		}
	}
}

// An exit status comes only from structuredContent.exit_code. A command Pi
// killed at its time limit has none, and the result's text is never read for
// one.
func TestParseExitStatusIsNeverGuessed(t *testing.T) {
	end := func(rest string) string {
		return `{"type":"tool_execution_end","toolCallId":"a","toolName":"bash",` + rest + `}`
	}
	for name, tc := range map[string]struct {
		end  string
		kind string
		exit *int
	}{
		"timed out":             {end(`"result":{"content":[{"type":"text","text":"Command exited with code 3\n\nCommand timed out after 1 seconds"}]},"isError":true,"durationMs":1000`), "bash", nil},
		"no result":             {end(`"isError":false,"durationMs":1`), "bash", nil},
		"not a number":          {end(`"result":{"structuredContent":{"exit_code":"0"}},"isError":false,"durationMs":1`), "bash", nil},
		"not an object":         {end(`"result":{"structuredContent":"exit_code 0"},"isError":false,"durationMs":1`), "bash", nil},
		"signal":                {end(`"result":{"structuredContent":{"exit_code":137}},"isError":true,"durationMs":1`), "bash", ptr(137)},
		"not run":               {end(`"result":{"structuredContent":{"exit_code":0}},"isError":true`), "not-run:bash", nil},
		"no duration, no error": {end(`"result":{"structuredContent":{"exit_code":0}},"isError":false`), "bash", nil},
	} {
		recs, err := Parse(strings.NewReader(lines(lsStart, tc.end)), probe.Record{})
		if err != nil || len(recs) != 1 || recs[0].Kind != tc.kind || !reflect.DeepEqual(recs[0].Exit, tc.exit) {
			t.Errorf("%s: %+v %v", name, recs, err)
		}
	}
}

// Ends are matched by id, oldest first: a repeated, unknown or empty id
// cannot move a result onto another call.
func TestParseMatchesEndsByCallID(t *testing.T) {
	start := func(id, cmd string) string {
		return `{"type":"tool_execution_start","toolCallId":"` + id + `","toolName":"bash","args":{"command":"` + cmd + `"}}`
	}
	end := func(id, code string) string {
		return `{"type":"tool_execution_end","toolCallId":"` + id + `","result":{"structuredContent":{"exit_code":` + code + `}},"durationMs":1}`
	}
	recs, err := Parse(strings.NewReader(lines(
		end("x", "9"), // before its call
		start("x", "first"), start("x", "second"), start("y", "third"), start("", "fourth"),
		end("y", "3"), end("x", "1"), end("x", "2"), end("x", "7"), end("z", "8"), end("", "6"),
	)), probe.Record{})
	if err != nil {
		t.Fatal(err)
	}
	checkPlain := []*int{ptr(1), ptr(2), ptr(3), nil}
	for i, want := range checkPlain {
		if !reflect.DeepEqual(recs[i].Exit, want) {
			t.Errorf("%s: exit %v, want %v", recs[i].Command, deref(recs[i].Exit), deref(want))
		}
	}
}

// The partial events repeat in pieces what a later event carries whole, so a
// key split over them would escape redaction. Every other line is kept as it
// was, unreadable ones included, so a corrupt stream is still refused.
func TestDropPartial(t *testing.T) {
	in := lines(`{"type":"message_update","assistantMessageEvent":{"delta":"made-up-"}}`, lsStart,
		`{"type":"tool_execution_update","partialResult":{}}`, `not json`, lsEnd) + `{"type":"message_update","cut`
	want := lines(lsStart, `not json`, lsEnd) + `{"type":"message_update","cut`
	if got := string(DropPartial([]byte(in))); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := DropPartial(nil); len(got) != 0 {
		t.Errorf("empty stream: %q", got)
	}
}

func TestFatalError(t *testing.T) {
	fatal := []string{
		`401: {"code":"1000","message":"m"}`, `402: {}`, `403: {"code":"1220"}`, `404: page not found`,
		`429: {"type":"exceeded_current_quota_error","message":"m"}`,
		`429: {"error":{"type":"exceeded_current_quota_error","message":"m"}}`,
	}
	for _, msg := range fatal {
		if fatalError(msg) == "" {
			t.Errorf("%q should stop the run", msg)
		}
	}
	for _, msg := range []string{
		`429: {"type":"rate_limit_reached_error","message":"rate limit"}`, `429: {"type":"engine_overloaded_error"}`,
		`429: {"message":"exceeded_current_quota_error"}`, `429: {"type":"exceeded_current_quota_error_2"}`,
		`429: {"type":["exceeded_current_quota_error"]}`, `429: {"code":"1113"}`, `429: not json`, `429: {}`,
		`500: {"type":"exceeded_current_quota_error"}`, `400: {"type":"exceeded_current_quota_error"}`,
		`Connection error.: fetch failed`, `terminated`, ``, `401`,
	} {
		if why := fatalError(msg); why != "" {
			t.Errorf("%q stops the run: %s", msg, why)
		}
	}
}

// On the OpenAI-style protocol a 429 is final only with Kimi's spent-balance
// error type; any other is limited, whatever its body, and no other status
// is.
func TestRefusal(t *testing.T) {
	for msg, want := range map[string]struct {
		final, limited bool
	}{
		`429: {"type":"exceeded_current_quota_error"}`:           {true, false},
		`429: {"error":{"type":"exceeded_current_quota_error"}}`: {true, false},
		`401: {"code":"1000"}`:                                   {true, false},
		`404: page not found`:                                    {true, false},
		`429: {"type":"rate_limit_reached_error"}`:               {false, true},
		`429: {"type":"engine_overloaded_error"}`:                {false, true},
		`429: {"code":"1113"}`:                                   {false, true},
		`429: {"error":{"message":"Rate limit reached"}}`:        {false, true},
		`429: not json`:                                          {false, true},
		`429: {}`:                                                {false, true},
		`429: `:                                                  {false, true},
		`429`:                                                    {false, true},
		`500: {"type":"exceeded_current_quota_error"}`:           {false, false},
		`503: try again, the last status was 429`:                {false, false},
		`4290: {}`:                                               {false, false},
		` 429: {}`:                                               {false, false},
		`Connection error.: 429`:                                 {false, false},
		`Connection error.: fetch failed`:                        {false, false},
		`terminated`:                                             {false, false},
		``:                                                       {false, false},
	} {
		if why, limited := refusal(DefaultAPI, msg); (why != "") != want.final || limited != want.limited {
			t.Errorf("%q: %q, limited %v; want final %v, limited %v", msg, why, limited, want.final, want.limited)
		}
	}
}
