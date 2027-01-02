package pi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"synapseos/internal/probe"
)

func toolStart(id string) string {
	return fmt.Sprintf(`{"type":"tool_execution_start","toolCallId":%q,"toolName":"bash","args":{"command":"echo %s"}}`, id, id)
}

// toolEnd is the end of a call Pi ran.
func toolEnd(id string) string {
	return fmt.Sprintf(`{"type":"tool_execution_end","toolCallId":%q,"toolName":"bash","result":{"content":[],"structuredContent":{"exit_code":0}},"isError":false,"durationMs":5}`, id)
}

// toolRefused is the end Pi writes for a call it did not run: an error with no
// durationMs.
func toolRefused(id string) string {
	return fmt.Sprintf(`{"type":"tool_execution_end","toolCallId":%q,"toolName":"bash","result":{"content":[]},"isError":true}`, id)
}

// alones is each record's Alone, in record order.
func alones(recs []probe.Record) []string {
	out := []string{}
	for _, r := range recs {
		if r.Alone == nil {
			out = append(out, "nil")
		} else {
			out = append(out, fmt.Sprint(*r.Alone))
		}
	}
	return out
}

// What the order of a stream's events shows of each call: whether it ran with
// no other beside it. Pi runs a reply one call after another as start, end,
// start, end; concurrently as every start before any end of a call it ran.
func TestParseAlone(t *testing.T) {
	s, e, no := toolStart, toolEnd, toolRefused
	for name, tc := range map[string]struct {
		events []string
		want   string
	}{
		"one call":                          {[]string{s("a"), e("a")}, "true"},
		"one after another":                 {[]string{s("a"), e("a"), s("b"), e("b"), s("c"), e("c")}, "true true true"},
		"at the same time":                  {[]string{s("a"), s("b"), e("a"), e("b")}, "false false"},
		"ends in reverse":                   {[]string{s("a"), s("b"), e("b"), e("a")}, "false false"},
		"interleaved":                       {[]string{s("a"), s("b"), e("a"), s("c"), e("b"), e("c")}, "false false false"},
		"one long call over two others":     {[]string{s("a"), s("b"), e("b"), s("c"), e("c"), e("a")}, "false false false"},
		"two together between two alone":    {[]string{s("a"), e("a"), s("b"), s("c"), e("b"), e("c"), s("d"), e("d")}, "true false false true"},
		"a refused call first":              {[]string{s("a"), no("a"), s("b"), e("b"), s("c"), e("c")}, "nil true true"},
		"a refused call first, concurrent":  {[]string{s("a"), no("a"), s("b"), s("c"), e("b"), e("c")}, "nil false false"},
		"a refused call between":            {[]string{s("a"), e("a"), s("b"), no("b"), s("c"), e("c")}, "true nil true"},
		"a refused call beside the only":    {[]string{s("a"), s("b"), no("b"), e("a")}, "true nil"},
		"cut off in the only call":          {[]string{s("a")}, "nil"},
		"cut off in the second of two":      {[]string{s("a"), e("a"), s("b")}, "true nil"},
		"cut off with two running":          {[]string{s("a"), s("b")}, "false false"},
		"cut off after one of two ended":    {[]string{s("a"), s("b"), e("a")}, "false false"},
		"cut off with an earlier one open":  {[]string{s("a"), s("b"), e("b"), s("c"), e("c")}, "false false false"},
		"an end for no call":                {[]string{s("a"), e("zz"), e("a")}, "true"},
		"one id twice, one after another":   {[]string{s("a"), e("a"), s("a"), e("a")}, "true true"},
		"an end before its call's start":    {[]string{e("a"), s("a")}, "nil"},
		"a second end for an answered call": {[]string{s("a"), e("a"), s("b"), e("a"), e("b")}, "true true"},
	} {
		t.Run(name, func(t *testing.T) {
			recs, err := Parse(strings.NewReader(lines(tc.events...)), probe.Record{})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(alones(recs), " "); got != tc.want {
				t.Errorf("alone = %s, want %s", got, tc.want)
			}
		})
	}

	// A stream with a bad line still says what its events showed up to there.
	recs, err := Parse(strings.NewReader(lines(s("a"), s("b"), "garbage", e("a"), e("b"))), probe.Record{})
	if err == nil || strings.Join(alones(recs), " ") != "false false" {
		t.Errorf("alone = %v, error %v", alones(recs), err)
	}
}

// The captures were taken without the driver's extension: the five calls of
// one reply ran concurrently, and the record says so. It also says so on disk,
// where "not shown" is the field's absence.
func TestParseCapturedAlone(t *testing.T) {
	recs := parseFile(t, "capture_calls.jsonl").Records
	if got, want := alones(recs), []string{"false", "false", "false", "false", "nil"}; !slices.Equal(got, want) {
		t.Errorf("alone = %v, want %v", got, want)
	}
	if got := alones(parseFile(t, "capture_followup.jsonl").Records); !slices.Equal(got, []string{"true"}) {
		t.Errorf("follow-up: alone = %v", got)
	}
	var disk bytes.Buffer
	for _, r := range recs {
		if err := probe.Append(&disk, r); err != nil {
			t.Fatal(err)
		}
	}
	if f, n := strings.Count(disk.String(), `"alone":false`), strings.Count(disk.String(), `"alone"`); f != 4 || n != 4 {
		t.Errorf("%d of %d alone fields are false, want 4 of 4: %s", f, n, disk.String())
	}
	var old probe.Record
	if err := json.Unmarshal([]byte(`{"kind":"bash","command":"ls","reply":1}`), &old); err != nil || old.Alone != nil {
		t.Errorf("a record without the field: alone %v, %v", old.Alone, err)
	}
}

// The runner says when a reply that calls a tool the extension registers ran
// calls at the same time anyway.
func TestOverlappedReplies(t *testing.T) {
	yes, no := true, false
	r := func(kind string, reply int, alone *bool) probe.Record {
		return probe.Record{Kind: kind, Reply: reply, Alone: alone}
	}
	recs := []probe.Record{
		r("read", 1, &no), r("read", 1, &no), // reads only: not overridden
		r("bash", 2, &yes), r("write", 2, &yes), // as asked
		r("bash", 3, &no), r("bash", 3, &no),
		r("read", 4, &no), r("edit", 4, &no),
		r(NotRun+"write", 5, nil), r("read", 5, &no), r("read", 5, &no),
		r("bash", 6, nil), // cut off: nothing shows an overlap
	}
	if got := overlappedReplies(recs); got != 3 {
		t.Errorf("overlappedReplies = %d, want 3 (replies 3, 4 and 5)", got)
	}
}

// shown is calls with what the stream showed of each.
func shown(alone *bool, calls ...probe.Record) []probe.Record {
	for i := range calls {
		calls[i].Alone = alone
	}
	return calls
}

// A reply whose calls the stream showed one after another is replayed in record
// order. The order matters in each case here: the check after the reply exits 0
// only for the order the records are in.
func TestReplayPiReplyRunOneByOne(t *testing.T) {
	yes := flag(true)
	for name, tc := range map[string]struct {
		calls []probe.Record
		then  probe.Record
	}{
		"two writes of one file":                         {[]probe.Record{write("f", "1"), write("f", "2")}, check("f", "2")},
		"the same, the other way round":                  {[]probe.Record{write("f", "2"), write("f", "1")}, check("f", "1")},
		"a command that reads what the one before wrote": {[]probe.Record{piBash("echo a > f", 0), piBash("cat f > g; rm f", 0)}, check("g", "a\n")},
		"a command moving a written file":                {[]probe.Record{write("f", "x"), piBash("mv f g", 0)}, check("g", "x")},
		"an edit of a written file beside a read":        {[]probe.Record{write("f", "old"), piTool("read", map[string]any{"path": "keep.txt"}), edit("f", "old", "new")}, check("f", "new")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			steps := append(inReply(1, shown(yes, tc.calls...)...), tc.then)
			steps[len(steps)-1].Reply = 2
			allReplayed(t, scoreRecords(t, replayFixture, piRun(flag(false), steps...)))
		})
	}

	// Record order is what is applied: listed against the check, the replay
	// disagrees with the run.
	steps := inReply(1, shown(yes, write("f", "2"), write("f", "1"))...)
	after := []probe.Record{check("f", "2"), piBash("ls", 0)}
	after[0].Reply, after[1].Reply = 2, 3
	recs := scoreRecords(t, replayFixture, piRun(flag(false), append(steps, after...)...))
	if r := recs[3]; r.AnalysisState != probe.StateDiverged || !strings.Contains(r.AnalysisNote, "replay exited 1") {
		t.Errorf("the other order: state %q note %q", r.AnalysisState, r.AnalysisNote)
	}

	// A call Pi did not run has no order and needs none.
	refused := probe.Record{Kind: NotRun + "bash", Command: "{}", Reply: 1}
	calls := shown(yes, write("f", "1"), write("f", "2"))
	recs = scoreRecords(t, replayFixture, piRun(flag(false), inReply(1, calls[0], refused, calls[1])...))
	allReplayed(t, recs)
}

// A reply the stream did not show as run one by one stops the replay, as it did
// before the records said (nil), and when they say it was not (false). One call
// of the reply is enough, a read included.
func TestReplayPiReplyNotShownOneByOne(t *testing.T) {
	yes, no := flag(true), flag(false)
	two := func(a, b *bool) []probe.Record {
		return []probe.Record{shown(a, write("f", "1"))[0], shown(b, write("f", "2"))[0]}
	}
	withRead := func(a *bool) []probe.Record {
		return append(two(yes, yes), shown(a, piTool("read", map[string]any{"path": "keep.txt"}))...)
	}
	for name, calls := range map[string][]probe.Record{
		"records without the field": two(nil, nil),
		"ran at the same time":      two(no, no),
		"one of the two overlapped": two(yes, no),
		"one of the two not shown":  two(nil, yes),
		"a read beside overlapped":  withRead(no),
		"a read beside not shown":   withRead(nil),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			before := piBash("ls", 0)
			before.Reply = 1
			steps := append([]probe.Record{before}, inReply(2, calls...)...)
			recs := scoreRecords(t, replayFixture, piRun(flag(false), steps...))
			want := fmt.Sprintf("its model reply asked for %d calls, which Pi runs concurrently, and 2 of them do more than read: the order they ran in is not recorded", len(calls))
			for i, r := range recs {
				switch {
				case i == 0 && (r.AnalysisState != probe.StateUnverified || r.Analysis == ""):
					t.Errorf("the call before the reply: state %q verdict %q", r.AnalysisState, r.Analysis)
				case i > 0 && (r.AnalysisState != probe.StateUnreconstructable || r.Analysis != "" || !strings.HasSuffix(r.AnalysisNote, want)):
					t.Errorf("record %d: state %q verdict %q note %q", i, r.AnalysisState, r.Analysis, r.AnalysisNote)
				}
			}
		})
	}
}
