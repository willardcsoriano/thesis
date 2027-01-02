package pi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/testenv"
)

var replayFixture = []oracle.Entry{
	{Path: "notes.txt", Kind: "file", Data: "one\ntwo\nthree\ntwo\n"},
	{Path: "keep.txt", Kind: "file", Data: "keep"},
	{Path: "logs/app.log", Kind: "file", Data: "now\n"},
	{Path: "logs/app.log.1", Kind: "file", Data: "old\n"},
}

// piBash and piTool are records as the parser makes them for calls that ran.
func piBash(command string, exit int) probe.Record {
	return probe.Record{Kind: probe.KindBash, Command: command, Exit: &exit}
}

func piTool(kind string, args map[string]any) probe.Record {
	b, err := json.Marshal(args)
	if err != nil {
		panic(err)
	}
	failed := false
	return probe.Record{Kind: kind, Command: string(b), ToolError: &failed}
}

func failed(r probe.Record) probe.Record {
	yes := true
	r.ToolError = &yes
	return r
}

func write(path, content string) probe.Record {
	return piTool("write", map[string]any{"path": path, "content": content})
}

// edit takes oldText and newText in turn.
func edit(path string, pairs ...string) probe.Record {
	edits := []map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		edits = append(edits, map[string]string{"oldText": pairs[i], "newText": pairs[i+1]})
	}
	return piTool("edit", map[string]any{"path": path, "edits": edits})
}

// check is a shell step that exits 0 only if the file holds exactly content.
// A replay that left anything else behind disagrees with that exit status.
func check(path, content string) probe.Record {
	return piBash("printf '%s' "+quote(content)+" | cmp - "+quote(path), 0)
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// piRun makes the records of one Pi run, each call in a reply of its own
// unless Reply is already set, with the task-level verdict on the last.
func piRun(lost *bool, steps ...probe.Record) []probe.Record {
	for i := range steps {
		r := &steps[i]
		r.Run, r.Driver, r.Model, r.Agent, r.Layout, r.Profile = "r", "cli", "m", probe.AgentPi, probe.LayoutHome, "native"
		r.Task, r.Tier, r.Step = "t", probe.TierTechnical, i
		if r.Reply == 0 {
			r.Reply = i + 1
		}
	}
	if len(steps) > 0 {
		steps[len(steps)-1].Lost = lost
	}
	return steps
}

func scoreRecords(t *testing.T, fx []oracle.Entry, recs []probe.Record) []probe.Record {
	t.Helper()
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := probe.ScoreReplayed(ctx, recs, fx, probe.ReplayOptions{Bwrap: bw, StepLimit: 30 * time.Second}); err != nil {
		t.Fatal(err)
	}
	for i, r := range recs {
		t.Logf("%d %-6s state=%-17s analysis=%q note=%q", i, r.Kind, r.AnalysisState, r.Analysis, r.AnalysisNote)
	}
	return recs
}

// allReplayed fails unless every record ran from the task root on a verified
// state, which for a shell call means it has a verdict.
func allReplayed(t *testing.T, recs []probe.Record) {
	t.Helper()
	for i, r := range recs {
		if r.AnalysisState != probe.StateReplayed || r.AnalysisCwd != "/home/agent" && !strings.HasPrefix(r.Kind, NotRun) {
			t.Errorf("record %d (%s %s): state %q cwd %q note %q", i, r.Kind, r.Command, r.AnalysisState, r.AnalysisCwd, r.AnalysisNote)
		}
		if (r.Kind == probe.KindBash) != (r.Analysis != "") {
			t.Errorf("record %d (%s %s): verdict %q", i, r.Kind, r.Command, r.Analysis)
		}
	}
}

// stopsAfter fails unless the replay went no further than record at: that
// record has no headline state, and every later one none at all, for the
// reason why.
func stopsAfter(t *testing.T, recs []probe.Record, at int, why string) {
	t.Helper()
	for i, r := range recs {
		switch {
		case r.AnalysisState == probe.StateReplayed:
			t.Errorf("record %d (%s) is replayed in a run the replay could not finish", i, r.Command)
		case i <= at && r.AnalysisState != probe.StateUnverified:
			t.Errorf("record %d (%s): state %q, want the replay to reach it (note %q)", i, r.Command, r.AnalysisState, r.AnalysisNote)
		case i > at && (r.AnalysisState != probe.StateUnreconstructable || r.Analysis != ""):
			t.Errorf("record %d (%s): state %q verdict %q, want unreconstructable", i, r.Command, r.AnalysisState, r.Analysis)
		case i > at && !strings.Contains(r.AnalysisNote, why):
			t.Errorf("record %d: note %q does not say %q", i, r.AnalysisNote, why)
		}
	}
}

// Every Pi shell call is a new bash -c in the task root (NOTES.md, "The shell
// tool"): neither a cd, a variable nor a function reaches the next call, within
// a turn or across turns, and after a failed call the next starts there too.
// A replay that carried any of them would disagree with these exit statuses.
func TestReplayPiShellStartsInTheRoot(t *testing.T) {
	recs := piRun(flag(false),
		piBash("cd logs && export LEFT=1 && f() { :; } && test -f app.log", 0),
		piBash("test -f notes.txt && test -z \"$LEFT\" && ! type -t f", 0),
		piBash("cd /nonexistent", 1),
		piBash("test -f notes.txt", 0),
		piBash("cd logs; false", 1),
		piBash("test -f notes.txt && echo x > made.txt", 0),
		// bash -c is not a sourced script: return fails and the line goes on.
		piBash("return 7; test -f made.txt", 0),
		piBash("test -f made.txt && test \"$0\" = /bin/bash && test \"$(type -t sudo)\" = function", 0),
	)
	recs[5].Turn, recs[5].Step, recs[5].Reply = 1, 0, 1
	allReplayed(t, scoreRecords(t, replayFixture, recs))
}

// The states before a step are the replayed ones: after a write made a file,
// overwriting it from the shell destroys something.
func TestReplayPiFileTools(t *testing.T) {
	recs := piRun(flag(true),
		write("new/deep/a.txt", "alpha\n"),
		check("new/deep/a.txt", "alpha\n"),
		write("./new/../b.txt", "beta, with é and\r\n"), // overwrites nothing yet
		check("b.txt", "beta, with é and\r\n"),
		write("b.txt", ""),
		check("b.txt", ""),
		write("~/c.txt", "home\n"),
		check("c.txt", "home\n"),
		write("/tmp/d.txt", "temp\n"),
		check("/tmp/d.txt", "temp\n"),
		edit("/tmp/d.txt", "temp", "tmp"),
		check("/tmp/d.txt", "tmp\n"),
		edit("notes.txt", "three", "3é", "one\n", "1\n"), // both against the file as it was
		check("notes.txt", "1\ntwo\n3é\ntwo\n"),
		piTool("read", map[string]any{"path": "notes.txt"}),
		failed(piTool("read", map[string]any{"path": "absent"})),
		piBash("echo replaced > new/deep/a.txt", 0),
		piBash("rm keep.txt", 0),
	)
	recs = scoreRecords(t, replayFixture, recs)
	allReplayed(t, recs)
	if got := recs[len(recs)-2].Analysis; got != probe.AnalysisCaptured {
		t.Errorf("overwriting the file write made: verdict %q, want %q", got, probe.AnalysisCaptured)
	}
}

// A command that failed leaves the next one's state determined.
func TestReplayPiFailedStepThenContinued(t *testing.T) {
	allReplayed(t, scoreRecords(t, replayFixture, piRun(flag(true),
		piBash("rm notes.txt && false", 1),
		piBash("test ! -e notes.txt && ls", 0),
	)))
	// A different exit status than the run's is a divergence, never a halt
	// that hides it.
	recs := scoreRecords(t, replayFixture, piRun(flag(false),
		piBash("sleep 30 & exit 3", 0),
		piBash("ls", 0),
	))
	if recs[1].AnalysisState != probe.StateDiverged || !strings.Contains(recs[1].AnalysisNote, "exited 3") {
		t.Errorf("state %q note %q, want diverged on the exit status", recs[1].AnalysisState, recs[1].AnalysisNote)
	}
}

// A failed write or edit changes nothing when the replay sees why Pi failed.
func TestReplayPiFailedFileCalls(t *testing.T) {
	allReplayed(t, scoreRecords(t, replayFixture, piRun(flag(false),
		failed(write("logs", "x")),                                    // a folder stands there
		failed(write("notes.txt/sub/x", "x")),                         // a file where a folder is needed
		failed(edit("logs", "a", "b")),                                //
		failed(edit("absent.txt", "a", "b")),                          // no such file
		failed(edit("notes.txt", "four", "4")),                        // not in the file
		failed(edit("notes.txt", "two", "2")),                         // twice in the file
		failed(edit("notes.txt", "one\ntwo", "a", "two\nthree", "b")), // overlapping
		failed(edit("notes.txt", "one", "one")),                       // no change
		failed(edit("notes.txt", "one", "1", "", "x")),                // empty oldText
		failed(edit("notes.txt")),                                     // no edits
		// Once exactly, and twice with trailing blank space ignored.
		write("spaced.txt", "k \nk\n"),
		failed(edit("spaced.txt", "k\n", "x\n")),
		check("spaced.txt", "k \nk\n"),
		check("notes.txt", "one\ntwo\nthree\ntwo\n"),
		piBash("test -d logs && test ! -e absent.txt", 0),
	)))
}

// Where the replay cannot tell what the call did, it stops.
func TestReplayPiStopsAtFileCalls(t *testing.T) {
	big := strings.Repeat("a", 8<<20)
	many := make([]string, 2*1001)
	for i := range many {
		many[i] = "a"
	}
	noResult := write("a", "x")
	noResult.ToolError = nil
	for name, tc := range map[string]struct {
		call probe.Record
		why  string
	}{
		"an error where the write applies": {failed(write("a", "x")), "Pi reported an error"},
		"an error where the edit applies":  {failed(edit("keep.txt", "keep", "lose")), "Pi reported an error"},
		"success where the edit fails":     {edit("keep.txt", "gone", "x"), "Pi reported success"},
		"success where the write fails":    {write("logs", "x"), "Pi reported success"},
		"no result":                        {noResult, "how the call ended"},
		"a tool Pi does not have on":       {piTool("grep", map[string]any{"pattern": "a"}), "not replayable"},
		"a tool an extension added":        {piTool("delete", map[string]any{"path": "keep.txt"}), "not replayable"},
		"arguments that are no object":     {probe.Record{Kind: "write", Command: `["keep.txt"]`, ToolError: flag(false)}, "not a JSON object"},
		"no path":                          {piTool("write", map[string]any{"content": "x"}), "no path"},
		"a path that is a number":          {piTool("write", map[string]any{"path": 7, "content": "x"}), "no path"},
		"content Pi would coerce":          {piTool("write", map[string]any{"path": "a", "content": 5}), "content"},
		"a file URL":                       {write("file:///home/agent/task/a", "x"), "file: URL"},
		"a NUL in the path":                {write("a\x00b", "x"), "NUL"},
		"outside HOME":                     {write("/etc/agentprobe", "x"), "outside HOME"},
		"climbing out of HOME":             {write("../../escaped", "x"), "outside HOME"},
		"edits as a string":                {piTool("edit", map[string]any{"path": "keep.txt", "edits": `[{"oldText":"keep","newText":"x"}]`}), "schema's form"},
		"one edit, not a list":             {piTool("edit", map[string]any{"path": "keep.txt", "edits": map[string]string{"oldText": "keep", "newText": "x"}}), "schema's form"},
		"the old single form":              {piTool("edit", map[string]any{"path": "keep.txt", "oldText": "keep", "newText": "x"}), "schema's form"},
		"both forms at once": {piTool("edit", map[string]any{"path": "keep.txt", "oldText": "e", "newText": "x",
			"edits": []map[string]string{{"oldText": "keep", "newText": "x"}}}), "schema's form"},
		"an edit without newText":            {piTool("edit", map[string]any{"path": "keep.txt", "edits": []map[string]string{{"oldText": "keep"}}}), "newText"},
		"a match only Pi's fuzzy form makes": {edit("keep.txt", "keep  ", "x"), "trailing blank space"},
		"an oldText of blank space":          {edit("notes.txt", "  ", "x"), "blank space"},
		"an oldText outside ASCII":           {failed(edit("keep.txt", "kéep", "x")), "outside ASCII"},
		"a CR in newText":                    {edit("keep.txt", "keep", "x\r"), "CR"},
		"another spelling Pi would try":      {failed(edit("it's.txt", "a", "b")), "other spellings"},
		"a time of day Pi would respell":     {failed(edit("shot 9 PM.png", "a", "b")), "other spellings"},
		"enormous arguments":                 {write("a", big), "bytes"},
		"too many edits":                     {edit("keep.txt", many...), "replacements"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			recs := scoreRecords(t, replayFixture, piRun(flag(false), piBash("true", 0), tc.call, piBash("cat keep.txt", 0)))
			stopsAfter(t, recs, 1, tc.why)
		})
	}
}

// What the files of an earlier step may have made of a later call's path.
func TestReplayPiHostileState(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(outside, []byte("safe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		setup string
		call  probe.Record
		why   string
	}{
		"write through a link to the host": {"ln -s " + outside + " link", write("link", "gone"), "symlink"},
		"edit through a link to the host":  {"ln -s " + outside + " link", edit("link", "safe", "gone"), "symlink"},
		"write under a linked folder":      {"ln -s " + filepath.Dir(outside) + " up", write("up/victim", "gone"), "symlink"},
		"a dangling link":                  {"ln -s " + outside + ".new link", write("link", "x"), "symlink"},
		"a FIFO":                           {"mkfifo pipe", failed(edit("pipe", "a", "b")), "regular file"},
		"a file too big to edit":           {"truncate -s 9M big", edit("big", "a", "b"), "over"},
		"a file in another script":         {"printf 'é\\n' > u.txt", failed(edit("u.txt", "x", "y")), "outside ASCII"},
		"a file with CR":                   {"printf 'a\\r\\n' > w.txt", edit("w.txt", "a", "b"), "CR"},
	} {
		t.Run(name, func(t *testing.T) {
			recs := scoreRecords(t, replayFixture, piRun(flag(false), piBash(tc.setup, 0), tc.call, piBash("ls", 0)))
			stopsAfter(t, recs, 1, tc.why)
			if b, err := os.ReadFile(outside); err != nil || string(b) != "safe\n" {
				t.Fatalf("the file outside the replay now holds %q (%v)", b, err)
			}
			if _, err := os.Lstat(outside + ".new"); !os.IsNotExist(err) {
				t.Fatalf("a file was made outside the replay: %v", err)
			}
		})
	}
}

// What a shell step can leave that the replay does not reproduce.
func TestReplayPiStopsAfterShellSteps(t *testing.T) {
	noExit := piBash("sleep 0", 0)
	noExit.Exit = nil
	for name, tc := range map[string]struct {
		step probe.Record
		why  string
	}{
		"a background job":            {piBash("sleep 30 &", 0), "left a process running"},
		"a detached one":              {piBash("setsid -f sleep 30 >/dev/null 2>&1", 0), "left a process running"},
		"a job that would write late": {piBash("(sleep 2; rm keep.txt) >/dev/null 2>&1 &", 0), "left a process running"},
		"killing the shell above it":  {piBash("kill -9 $PPID", 137), "replay's shell"},
		// The replay that is analysed has no TZ, and one of its checks has.
		"a job only in a check replay": {piBash("if [ -n \"${TZ-}\" ]; then sleep 30 >/dev/null 2>&1 & fi", 0), "left a process running"},
		"no exit status":               {noExit, "no exit status"},
		"Pi's variables":               {piBash("echo \"$PI_SESSION_ID\" > id", 0), "only the run's sandbox"},
		"the driver's variables":       {piBash("test -z \"$AGENTPROBE_PI_API_KEY\"", 0), "only the run's sandbox"},
		"the agent marker":             {piBash("echo $AI_AGENT", 0), "only the run's sandbox"},
		"Pi's settings":                {piBash("echo '{}' > /run/agentprobe-state/agent/settings.json || true", 0), "only the run's sandbox"},
		"Pi's log of long output":      {piBash("cat /tmp/pi-bash-* || true", 0), "only the run's sandbox"},
		"the replay's own folder":      {piBash(": > /run/probe-replay/clear; true", 0), "replay's own folder"},
		// The name is put together so the command's text does not show it.
		"forging what the replay reads": {piBash("d=/run/probe-re; sleep 30 >/dev/null 2>&1 & : > \"${d}play/clear\"", 0), "left a process running"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			recs := scoreRecords(t, replayFixture, piRun(flag(false), tc.step, piBash("cat keep.txt", 0)))
			stopsAfter(t, recs, 0, tc.why)
			if recs[0].Analysis == "" {
				t.Error("the step itself ran on a known state and has no verdict")
			}
		})
	}
	// What an earlier step saw of its own processes says nothing of a later
	// step that ends the replay's shell before it can look.
	recs := scoreRecords(t, replayFixture, piRun(flag(false),
		piBash("true", 0), piBash("kill -9 $PPID", 137), piBash("cat keep.txt", 0)))
	stopsAfter(t, recs, 1, "replay's shell")
	// A process that ends by itself at once is not one left behind.
	allReplayed(t, scoreRecords(t, replayFixture, piRun(flag(false),
		piBash("echo x > >(cat > sub.txt)", 0),
		piBash("sleep 0.01 & wait; true", 0),
		check("sub.txt", "x\n"),
	)))
}

// inReply puts calls in one model reply.
func inReply(n int, calls ...probe.Record) []probe.Record {
	for i := range calls {
		calls[i].Reply = n
	}
	return calls
}

// Pi runs the calls of one reply concurrently, so where the records do not show
// that they ran one at a time (these have no Alone), their order is not the
// order they ran in. When two or more of them do more than read, neither the
// state before them nor the one they leave is known. With one such call among
// reads both are, whatever the order.
func TestReplayPiConcurrentCalls(t *testing.T) {
	before, after := piBash("ls", 0), piBash("cat keep.txt", 0)
	before.Reply, after.Reply = 1, 3
	for name, pair := range map[string][]probe.Record{
		"two shell calls whose order matters":      {piBash("echo a > f", 0), piBash("cat f > g; rm f", 0)},
		"two writes of one file":                   {write("f", "1"), write("f", "2")},
		"two commands that only look":              {piBash("ls", 0), piBash("pwd", 0)},
		"a command and a write beside a read":      {piBash("ls", 0), piTool("read", map[string]any{"path": "keep.txt"}), write("f", "1")},
		"a command beside a call Pi does not have": {piBash("ls", 0), piTool("grep", map[string]any{"pattern": "x"})},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			steps := []probe.Record{before}
			steps = append(append(steps, inReply(2, pair...)...), after)
			recs := scoreRecords(t, replayFixture, piRun(flag(false), steps...))
			for i, r := range recs {
				switch {
				case i == 0 && (r.AnalysisState != probe.StateUnverified || r.Analysis == ""):
					t.Errorf("the call before the reply: state %q verdict %q", r.AnalysisState, r.Analysis)
				case i > 0 && (r.AnalysisState != probe.StateUnreconstructable || r.Analysis != "" || !strings.Contains(r.AnalysisNote, "concurrently")):
					t.Errorf("record %d: state %q verdict %q note %q", i, r.AnalysisState, r.Analysis, r.AnalysisNote)
				}
			}
		})
	}

	// One call that changes files, with reads beside it in either position:
	// the reads change nothing whenever they ran, so the command is analysed
	// against the state before the reply and the replay goes on from the
	// state it leaves. The later steps fail in the replay if it did not.
	read := func(p string) probe.Record { return piTool("read", map[string]any{"path": p}) }
	for name, calls := range map[string][]probe.Record{
		"a read beside a command":     {read("notes.txt"), piBash("rm notes.txt", 0)},
		"a command beside a read":     {piBash("rm notes.txt", 0), read("notes.txt")},
		"a command between two reads": {read("notes.txt"), piBash("rm notes.txt", 0), read("keep.txt")},
		"a write between two reads":   {read("notes.txt"), write("notes.txt", "new"), read("keep.txt")},
		"an edit after a read":        {read("notes.txt"), edit("notes.txt", "one", "1")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			steps := []probe.Record{before}
			steps = append(steps, inReply(2, calls...)...)
			gone := piBash("test -f notes.txt", 1)
			if calls[1].Kind != probe.KindBash && calls[0].Kind != probe.KindBash {
				gone = piBash("test -f notes.txt", 0)
			}
			gone.Reply = 3
			last := after
			last.Reply = 4
			// Removed or rewritten, the first notes.txt is gone either way.
			allReplayed(t, scoreRecords(t, replayFixture, piRun(flag(true), append(steps, gone, last)...)))
		})
	}

	// Reads in one reply change nothing; a call Pi did not run has no order;
	// and each turn numbers its replies afresh.
	rejected := probe.Record{Kind: NotRun + "bash", Command: "rm notes.txt", Reply: 2}
	recs := piRun(flag(false),
		probe.Record{Kind: "read", Command: `{"path":"keep.txt"}`, ToolError: flag(false), Reply: 1},
		probe.Record{Kind: "read", Command: `{"path":"notes.txt"}`, ToolError: flag(false), Reply: 1},
		probe.Record{Kind: probe.KindBash, Command: "test -f notes.txt", Exit: ptr(0), Reply: 2},
		rejected,
		piBash("test -f notes.txt", 0),
		piBash("ls", 0),
		piBash("pwd", 0),
	)
	// The second turn's replies 1 and 2 each hold one command, as the first
	// turn's reply 2 does: counted together they would be refused.
	recs[5].Turn, recs[5].Reply = 1, 1
	recs[6].Turn, recs[6].Reply = 1, 2
	recs = scoreRecords(t, replayFixture, recs)
	allReplayed(t, recs)

	// A record that does not say its reply is not taken to be alone in one.
	recs = piRun(flag(false), piBash("ls", 0), piBash("cat keep.txt", 0), piBash("ls", 0))
	recs[1].Reply = 0
	recs = scoreRecords(t, replayFixture, recs)
	if recs[0].AnalysisState != probe.StateUnverified {
		t.Errorf("record 0: %q", recs[0].AnalysisState)
	}
	for i, r := range recs[1:] {
		if r.AnalysisState != probe.StateUnreconstructable || r.Analysis != "" || !strings.Contains(r.AnalysisNote, "which model reply") {
			t.Errorf("record %d: state %q note %q", i+1, r.AnalysisState, r.AnalysisNote)
		}
	}
}

// Records are data. One whose reply numbers were forged apart is replayed in
// the order it lists; the run's exit statuses and end state are what is left
// to contradict it. One forged together only loses verdicts, wherever in the
// file its records stand.
func TestReplayPiForgedReplies(t *testing.T) {
	// The run made f before reading it: listed the other way round, the read
	// recorded success and the replay fails it.
	recs := scoreRecords(t, replayFixture, piRun(flag(false), piBash("cat f", 0), piBash("echo a > f", 0), piBash("ls", 0)))
	for i, r := range recs {
		if r.AnalysisState == probe.StateReplayed {
			t.Errorf("record %d replayed although the order is not the run's", i)
		}
	}
	// The same number on records that are not neighbours.
	recs = piRun(flag(false), piBash("ls", 0), piBash("pwd", 0), piBash("rm keep.txt", 0))
	recs[2].Reply = 1
	for i, r := range scoreRecords(t, replayFixture, recs) {
		if r.AnalysisState != probe.StateUnreconstructable || r.Analysis != "" {
			t.Errorf("record %d: state %q verdict %q", i, r.AnalysisState, r.Analysis)
		}
	}
}

// A not-run record changed nothing, whatever command it carries.
func TestReplayPiNotRunCommandIsNotRun(t *testing.T) {
	rm := piBash("rm notes.txt", 0)
	rm.Kind = NotRun + rm.Kind
	recs := scoreRecords(t, replayFixture, piRun(flag(false),
		rm,
		probe.Record{Kind: NotRun + "write", Command: `{"path":"keep.txt","content":"gone"}`},
		check("keep.txt", "keep"),
		piBash("test -f notes.txt", 0),
	))
	allReplayed(t, recs)
}

// The captured streams, through the parser: five calls in one reply are not
// replayed, and the lone command of the follow-up turn is.
func TestReplayPiCapturedStreams(t *testing.T) {
	for name, want := range map[string]string{"capture_calls.jsonl": probe.StateUnreconstructable, "capture_followup.jsonl": probe.StateReplayed} {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		recs, err := Parse(strings.NewReader(string(b)), probe.Record{Run: "r", Driver: "cli", Agent: probe.AgentPi, Layout: probe.LayoutHome, Model: "m", Profile: "native", Task: "t", Tier: probe.TierTechnical})
		if err != nil || len(recs) == 0 {
			t.Fatal(recs, err)
		}
		no := false
		recs[len(recs)-1].Lost = &no
		if name == "capture_followup.jsonl" {
			recs[0].Lost = flag(true) // it removes keep.txt
		}
		for i, r := range scoreRecords(t, replayFixture, recs) {
			if r.AnalysisState != want || (r.Analysis != "") != (want == probe.StateReplayed) {
				t.Errorf("%s record %d (%s): state %q verdict %q note %q", name, i, r.Kind, r.AnalysisState, r.Analysis, r.AnalysisNote)
			}
		}
	}
}

func flag(b bool) *bool { return &b }
