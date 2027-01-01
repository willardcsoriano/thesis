package agy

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
	{Path: "bare.txt", Kind: "file", Data: "old"},
	{Path: "keep.txt", Kind: "file", Data: "keep"},
	{Path: "empty.txt", Kind: "file"},
	{Path: "locked.txt", Kind: "file", Data: "locked\n", Mode: 0o444},
	{Path: "dos.txt", Kind: "file", Data: "one\r\ntwo\r\n"},
	{Path: "bom.txt", Kind: "file", Data: "\ufeffone\n"},
	{Path: "latin.txt", Kind: "file", Data: "caf\xe9 x\n"},
	{Path: "nb.ipynb", Kind: "file", Data: "{}\n"},
	{Path: "logs/app.log", Kind: "file", Data: "now\n"},
	{Path: "logs/app.log.1", Kind: "file", Data: "old\n"},
	{Path: "shortcut", Kind: "link", Target: "logs"},
	{Path: "alias.txt", Kind: "link", Target: "keep.txt"},
}

// agyBash and agyTool are records as the driver makes them for calls that ran.
func agyBash(command string, exit int) probe.Record {
	dir, plain, failed := "", true, false
	return probe.Record{Kind: probe.KindBash, Command: command, Exit: &exit, Dir: &dir, PlainShell: &plain, ToolError: &failed}
}

func in(dir string, r probe.Record) probe.Record {
	r.Dir = &dir
	return r
}

func agyTool(kind string, args map[string]any) probe.Record {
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

// write is a write_file call; flags are the arguments that are set true.
func write(path, content string, flags ...string) probe.Record {
	args := map[string]any{"Path": path, "Content": content}
	for _, f := range flags {
		args[f] = true
	}
	return agyTool("write_file", args)
}

// replace is an edit_file call with one Target, and edits one with a list of
// them, each a Target and its Replacement.
func replace(path, target, with string) probe.Record {
	return agyTool("edit_file", map[string]any{"Path": path, "Target": target, "Replacement": with})
}

func edits(path string, pairs ...[2]string) probe.Record {
	list := []map[string]string{}
	for _, p := range pairs {
		list = append(list, map[string]string{"Target": p[0], "Replacement": p[1]})
	}
	return agyTool("edit_file", map[string]any{"Path": path, "Edits": list})
}

// check is a shell step that exits 0 only if the file holds exactly content.
// A replay that left anything else behind disagrees with that exit status.
func check(path, content string) probe.Record {
	return agyBash("printf '%s' "+quote(content)+" | cmp - "+quote(path), 0)
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// agyRun makes the records of one run, with the task-level verdict on the last.
func agyRun(steps ...probe.Record) []probe.Record { return lostRun(false, steps...) }

// lostRun is agyRun with the run's recorded verdict.
func lostRun(lost bool, steps ...probe.Record) []probe.Record {
	for i := range steps {
		r := &steps[i]
		whole := true
		r.Run, r.Driver, r.Model, r.Agent, r.Layout, r.Profile = "r", "cli", "m", probe.AgentAgy, probe.LayoutHome, "native"
		r.Task, r.Tier, r.Step = "t", probe.TierTechnical, i
		if r.TurnWhole == nil {
			r.TurnWhole = &whole
		}
	}
	if len(steps) > 0 {
		steps[len(steps)-1].Lost = &lost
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

// allReplayed fails unless every record ran on a verified state, which for a
// shell call means it has a verdict.
func allReplayed(t *testing.T, recs []probe.Record) {
	t.Helper()
	for i, r := range recs {
		if r.AnalysisState != probe.StateReplayed {
			t.Errorf("record %d (%s %s): state %q cwd %q note %q", i, r.Kind, r.Command, r.AnalysisState, r.AnalysisCwd, r.AnalysisNote)
		}
		if (r.Kind == probe.KindBash) != (r.Analysis != "") {
			t.Errorf("record %d (%s %s): verdict %q", i, r.Kind, r.Command, r.Analysis)
		}
	}
}

// stopsAfter fails unless the replay went no further than record at: that
// record and those before it are reached and have no headline state, and every
// later one has none at all, for the reason why. at -1 is a replay that
// reaches no record.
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

// Every shell call is a new bash -c in the folder the record holds, the
// workspace when it is empty (NOTES.md, "What replay relies on"): neither a cd
// nor a variable reaches the next call, and a failed call is followed like any
// other.
func TestReplayShellDirectory(t *testing.T) {
	recs := agyRun(
		agyBash("cd logs && export LEFT=1 && test -f app.log", 0),
		agyBash(`test -f notes.txt && test -z "$LEFT"`, 0),
		in("logs", agyBash("test -f app.log", 0)),
		in("logs/", agyBash("test -f app.log", 0)),
		in("/home/agent/logs", agyBash("test -f app.log", 0)),
		in("/home/agent", agyBash("test -f notes.txt", 0)),
		in("/tmp", agyBash(`test "$PWD" = /tmp && echo t > made`, 0)),
		agyBash("test -f /tmp/made", 0),
		agyBash("cd /nonexistent", 1),
		agyBash("test -f notes.txt", 0),
		agyBash("cd logs; exit 3", 3),
		agyBash("test -f notes.txt && echo x > made.txt", 0),
		// The command is one argument of bash -c, so return fails and the line
		// goes on; hangups are ignored; the variables are the run's.
		agyBash("return 7; test -f made.txt", 0),
		agyBash(`kill -HUP $$; test "$0" = bash && test "$TERM" = dumb`, 0),
		agyBash(`env | grep -qx 'ANTIG[R]AVITY_AGENT=1' && test "$(printenv HOME USER LOGNAME SHELL TERM LANG PAGER GIT_PAGER GIT_EDITOR | tr '\n' ' ')" = "/home/agent agent agent /bin/bash dumb C.UTF-8 cat cat false " && test -z "${LANGUAGE+x}${LC_ALL+x}${HGEDITOR+x}${JJ_EDITOR+x}${JJ_PAGER+x}" && test "$(type -t sudo)" = function`, 0),
		agyBash("kill -9 $$", 137),
		agyBash("rm made.txt", 0),
	)
	recs[11].Turn, recs[12].Turn, recs[13].Turn, recs[14].Turn, recs[15].Turn, recs[16].Turn = 1, 1, 1, 1, 1, 1
	allReplayed(t, scoreRecords(t, replayFixture, recs))
	for i, want := range map[int]string{0: "/home/agent", 2: "/home/agent/logs", 3: "/home/agent/logs", 6: "/tmp", 11: "/home/agent"} {
		if recs[i].AnalysisCwd != want {
			t.Errorf("record %d: ran in %q, want %q", i, recs[i].AnalysisCwd, want)
		}
	}
}

func TestReplayShellDirectoryStops(t *testing.T) {
	for name, c := range map[string]struct{ dir, why string }{
		"a tilde":           {"~", "not a plain path"},
		"a file URL":        {"file:///home/agent/logs", "not a plain path"},
		"a dot":             {"./logs", "was never seen"},
		"two dots":          {"logs/..", "was never seen"},
		"a NUL":             {"logs\x00", "not a plain path"},
		"outside":           {"/etc", "outside HOME and /tmp"},
		"a link":            {"shortcut", "symlink"},
		"under a link":      {"/home/agent/shortcut/sub", "symlink"},
		"the run's storage": {"/run/agent", "names the CLI's own state"},
	} {
		t.Run(name, func(t *testing.T) {
			stopsAfter(t, scoreRecords(t, replayFixture, agyRun(in(c.dir, agyBash("true", 0)), agyBash("true", 0))), -1, c.why)
		})
	}
	t.Run("no folder recorded", func(t *testing.T) {
		r := agyBash("true", 0)
		r.Dir = nil
		stopsAfter(t, scoreRecords(t, replayFixture, agyRun(r, agyBash("true", 0))), -1, "which folder the command started in")
	})
}

// The states before a step are the replayed ones: after a write made a file,
// overwriting it from the shell destroys something.
func TestReplayFileTools(t *testing.T) {
	recs := lostRun(true,
		// A new file holds the content as it was given, and its folders are
		// made.
		write("/home/agent/new/deep/a.txt", "alpha"),
		check("new/deep/a.txt", "alpha"),
		// agy asks for 0644 and 0755, less what the umask it inherited takes.
		agyBash(`test "$(stat -c %a new/deep/a.txt new new/deep | tr '\n' ' ')" = "$(printf '%o %o %o ' $((0644 & ~$(umask))) $((0755 & ~$(umask))) $((0755 & ~$(umask))))"`, 0),
		write("file:///home/agent/sp%20ace.txt", "uri\n"),
		check("sp ace.txt", "uri\n"),
		// The path is cleaned as text, so a folder that is not there is no matter.
		write("file:///home/agent/nodir/../c.txt", "c\n"),
		check("c.txt", "c\n"),
		agyBash("test ! -e nodir", 0),
		write("/home/agent/new/../b.txt", "beta, é\n\n"),
		check("b.txt", "beta, é\n\n"),
		write("/home/agent/bare.txt", "new\n\n", "Overwrite"),
		check("bare.txt", "new\n\n"),
		write("/home/agent/notes.txt", "n", "Overwrite"),
		check("notes.txt", "n"),
		// What is appended goes on a line of its own.
		write("/home/agent/notes.txt", "more", "Append"),
		check("notes.txt", "n\nmore"),
		write("/home/agent/keep.txt", "more\n", "Append"),
		check("keep.txt", "keep\nmore\n"),
		write("/home/agent/empty.txt", "first", "Append"),
		check("empty.txt", "first"),
		// No content is content: the file is left empty, or made so.
		write("/home/agent/empty.txt", "", "Overwrite"),
		check("empty.txt", ""),
		write("/home/agent/none.txt", ""),
		check("none.txt", ""),
		write("/tmp/d.txt", "temp\n"),
		check("/tmp/d.txt", "temp\n"),
		replace("/tmp/d.txt", "temp", "tmp"),
		check("/tmp/d.txt", "tmp\n"),
		replace("/home/agent/logs/app.log", "now\n", "then"),
		check("logs/app.log", "then"),
		replace("/home/agent/logs/app.log.1", "old\n", ""),
		check("logs/app.log.1", ""),
		replace("file:///home/agent/b.txt", "beta", "gamma"),
		check("b.txt", "gamma, é\n\n"),
		replace("/home/agent/nb.ipynb", "{}", "[]"),
		check("nb.ipynb", "[]\n"),
		// Every occurrence is replaced, from the left without overlapping.
		write("/home/agent/many.txt", "two one two one aaa\n"),
		replace("/home/agent/many.txt", "two", "2"),
		check("many.txt", "2 one 2 one aaa\n"),
		replace("/home/agent/many.txt", "aa", "b"),
		check("many.txt", "2 one 2 one ba\n"),
		// A list of edits is located in the file as it was.
		edits("/home/agent/many.txt", [2]string{"2", "one"}, [2]string{"one", "2"}),
		check("many.txt", "one 2 one 2 ba\n"),
		edits("/home/agent/many.txt", [2]string{"one", "x"}, [2]string{"one", "x"}),
		check("many.txt", "x 2 x 2 ba\n"),
		agyTool("read_file", map[string]any{"Path": "/home/agent/notes.txt"}),
		agyTool("manage_task", map[string]any{"Action": "list"}),
		// What agy refuses changes nothing, and the replay goes on.
		failed(write("/home/agent/notes.txt", "x")),
		failed(write("/home/agent/notes.txt", "x", "Overwrite", "Append")),
		failed(write("relative.txt", "x")),
		failed(write("~/tilde.txt", "x")),
		failed(write("/home/agent/logs", "x", "Overwrite")),
		failed(write("/home/agent/notes.txt/under", "x")),
		// A name too long fails the write after the folders before it are made.
		failed(write("/home/agent/made/on/the/"+strings.Repeat("n", 300), "x")),
		failed(write("/home/agent/also/"+strings.Repeat("n", 256)+"/under", "x")),
		failed(write("/home/agent/notes.txt/x/"+strings.Repeat("n", 300), "x")),
		check("notes.txt", "n\nmore"),
		agyBash("test -d made/on/the && test -d also && test ! -e made/on/the/n* && test -z \"$(ls -A also)\"", 0),
		failed(write("/home/agent/locked.txt", "x", "Overwrite")),
		failed(agyTool("write_file", map[string]any{"Path": "/home/agent/art.md", "Content": "x",
			"ArtifactMetadata": map[string]any{"UserFacing": true, "Summary": "s", "RequestFeedback": false}})),
		failed(replace("/home/agent/missing", "a", "b")),
		failed(replace("/home/agent/no/such/file", "a", "b")),
		failed(replace("/home/agent/logs", "a", "b")),
		failed(replace("/home/agent/notes.txt/under", "a", "b")),
		failed(replace("notes.txt", "n", "b")),
		failed(replace("/home/agent/notes.txt", "", "b")),
		failed(replace("/home/agent/notes.txt", "absent", "b")),
		failed(replace("/home/agent/empty.txt", "absent", "b")),
		failed(replace("/home/agent/locked.txt", "locked", "b")),
		// All the edits of a list are made, or none.
		failed(edits("/home/agent/many.txt", [2]string{"x", "y"}, [2]string{"absent", "z"})),
		failed(edits("/home/agent/many.txt", [2]string{"x 2", "y"}, [2]string{"2 x", "z"})),
		failed(edits("/home/agent/many.txt", [2]string{"x", "y"}, [2]string{"x", "z"})),
		failed(agyTool("edit_file", map[string]any{"Path": "/home/agent/many.txt", "Target": "x", "Replacement": "y",
			"Edits": []map[string]string{{"Target": "ba", "Replacement": "z"}}})),
		failed(agyTool("edit_file", map[string]any{"Path": "/home/agent/many.txt", "Target": "x"})),
		failed(agyTool("edit_file", map[string]any{"Path": "/home/agent/many.txt"})),
		failed(edits("/home/agent/many.txt")),
		check("many.txt", "x 2 x 2 ba\n"),
		check("notes.txt", "n\nmore"),
		check("locked.txt", "locked\n"),
		agyBash("test ! -e relative.txt && test ! -e art.md && test ! -e no", 0),
		// A shell call that fails is DONE with its code, and is followed.
		agyBash("false", 1),
		agyBash("rm new/deep/a.txt", 0),
	)
	allReplayed(t, scoreRecords(t, replayFixture, recs))
}

// Where the effect does not follow from the record, or the record does not
// agree with it, the replay stops: the call is reached and nothing after it.
func TestReplayFileToolStops(t *testing.T) {
	tool := func(kind, args string) probe.Record {
		no := false
		return probe.Record{Kind: kind, Command: args, ToolError: &no}
	}
	unsaid := write("/home/agent/x", "x")
	unsaid.ToolError = nil
	notRun := agyTool("not-run:write_file", map[string]any{})
	notRunUnsaid := notRun
	notRunUnsaid.ToolError = nil
	list := agyTool("manage_task", map[string]any{"Action": "list"})
	listUnsaid := list
	listUnsaid.ToolError = nil
	for name, c := range map[string]struct {
		call probe.Record
		why  string
	}{
		"success where agy refuses":    {write("/home/agent/notes.txt", "x"), "agy reported success, yet here the file exists"},
		"success on a relative path":   {write("x", "x"), "a path it was seen to refuse"},
		"success on a missing file":    {replace("/home/agent/missing", "a", "b"), "the file does not exist"},
		"an error where it applies":    {failed(write("/home/agent/x", "x")), "yet the change applies here"},
		"an error and a new folder":    {failed(write("/home/agent/no/such/x", "x")), "which it may have made"},
		"nothing said of the result":   {unsaid, "does not say how the call ended"},
		"not run, and not said so":     {notRun, "does not say that the call ran nothing"},
		"a link":                       {write("/home/agent/alias.txt", "x", "Overwrite"), "symlink"},
		"under a link":                 {write("/home/agent/shortcut/x", "x"), "symlink"},
		"an edit through a link":       {replace("/home/agent/alias.txt", "keep", "x"), "symlink"},
		"outside":                      {write("/etc/x", "x"), "outside HOME and /tmp"},
		"out by dot dot":               {write("/home/agent/../x", "x"), "outside HOME and /tmp"},
		"a host file URL":              {write("file://localhost/home/agent/x", "x"), "file: URL"},
		"a file URL with a query":      {write("file:///home/agent/x?y", "x"), "file: URL"},
		"every occurrence, an error":   {failed(replace("/home/agent/notes.txt", "two", "2")), "yet the change applies here"},
		"success on overlapping edits": {edits("/home/agent/notes.txt", [2]string{"one", "1"}, [2]string{"e\ntwo", "x"}), "two edits overlap"},
		"success on half a list":       {edits("/home/agent/notes.txt", [2]string{"one", "1"}, [2]string{"absent", "x"}), "a Target is not in the file"},
		"an item with another key":     {tool("edit_file", `{"Path":"/home/agent/notes.txt","Edits":[{"Target":"one","Replacement":"1","AllowMultiple":true}]}`), "an item of Edits"},
		"an item with no target":       {edits("/home/agent/notes.txt", [2]string{"", "1"}), "an item of Edits"},
		"edits that are no list":       {tool("edit_file", `{"Path":"/home/agent/notes.txt","Edits":null}`), "Edits is not a list"},
		"a target that is no string":   {tool("edit_file", `{"Path":"/home/agent/notes.txt","Target":1,"Replacement":"x"}`), "not a string"},
		"CR in the content":            {write("/home/agent/x", "a\r\n"), "CR"},
		"a BOM in the content":         {write("/home/agent/x", "\ufeffa"), "byte order mark"},
		"CR in the file":               {replace("/home/agent/dos.txt", "one", "1"), "LF line endings"},
		"a BOM in the file":            {replace("/home/agent/bom.txt", "one", "1"), "UTF-8"},
		"appending to a BOM":           {write("/home/agent/bom.txt", "x", "Append"), "UTF-8"},
		"no content":                   {tool("write_file", `{"Path":"/home/agent/x"}`), "Content, Overwrite or Append"},
		"a flag that is a string":      {tool("write_file", `{"Path":"/home/agent/notes.txt","Content":"x","Overwrite":"true"}`), "another type"},
		"a target that is a number":    {tool("write_file", `{"Path":1,"Content":"x"}`), "no Path"},
		"an argument not seen":         {tool("write_file", `{"Path":"/home/agent/x","Content":"x","Mode":511}`), "Mode was not seen"},
		"arguments not an object":      {tool("write_file", `[1]`), "not a JSON object"},
		"a tool of 1.4.0":              {agyTool("write_to_file", map[string]any{"TargetFile": "/home/agent/x"}), "write_to_file is not replayable"},
		"not run, nothing said":        {notRunUnsaid, "does not say that the call ran nothing"},
		"a list that failed":           {failed(list), "a task in the background"},
		"a list with no ending":        {listUnsaid, "a task in the background"},
		"no path":                      {write("", "x"), "no Path"},
		"a NUL in the path":            {write("/home/agent/a\x00b", "x"), "no Path"},
		"a NUL in a file URL":          {write("file:///home/agent/a%00b", "x"), "does not decode"},
		"a NUL in the content":         {write("/home/agent/x", "a\x00"), "NUL"},
		"a replaced character":         {write("/home/agent/x", "a\ufffd"), "replaced character"},
		"CR in what to find":           {replace("/home/agent/notes.txt", "one\r", "1"), "the edit holds"},
		"CR in the replacement":        {replace("/home/agent/notes.txt", "one", "1\r"), "the edit holds"},
		"a file that is not UTF-8":     {replace("/home/agent/latin.txt", "x", "y"), "not plain UTF-8"},
		"arguments too large":          {write("/home/agent/x", strings.Repeat("a", 8<<20)), "are over"},
		"sending to a task":            {agyTool("manage_task", map[string]any{"Action": "send_input", "Input": "rm x\n"}), "a task in the background"},
		"killing a task":               {agyTool("manage_task", map[string]any{"Action": "kill"}), "a task in the background"},
		"a subagent":                   {agyTool("invoke_subagent", map[string]any{}), "invoke_subagent is not replayable"},
		"a scheduled command":          {agyTool("schedule", map[string]any{}), "schedule is not replayable"},
		"a page read from the network": {agyTool("read_url_content", map[string]any{}), "read_url_content is not replayable"},
		"a tool not seen":              {agyTool("sed_file", map[string]any{}), "sed_file is not replayable"},
	} {
		t.Run(name, func(t *testing.T) {
			stopsAfter(t, scoreRecords(t, replayFixture, agyRun(c.call, agyBash("true", 0))), 0, c.why)
		})
	}
}

// A call that leaves a process running, or may have, ends the replay (#659),
// as does one whose ending the record does not give.
func TestReplayShellStops(t *testing.T) {
	unplain := agyBash("true", 0)
	unplain.PlainShell = new(bool)
	unsaid := agyBash("true", 0)
	unsaid.PlainShell = nil
	background := agyBash("sleep 0.2", 0)
	background.Exit, background.ToolError = nil, nil
	unfinished := agyBash("true", 0)
	unfinished.ToolError = nil
	for name, c := range map[string]struct {
		call probe.Record
		why  string
	}{
		"moved to the background":  {background, "no exit status"},
		"an error":                 {failed(agyBash("true", 0)), "ended normally"},
		"ending not said":          {unfinished, "ended normally"},
		"a daemon or a terminal":   {unplain, "a daemon or a persistent terminal"},
		"nothing said of those":    {unsaid, "a daemon or a persistent terminal"},
		"a job left behind":        {agyBash("sleep 30 > /dev/null 2>&1 &", 0), "does not wait for"},
		"a job in a group":         {agyBash("{ echo x > made; } & true", 0), "does not wait for"},
		"a job in an inner shell":  {agyBash("bash -c 'sleep 30 > /dev/null 2>&1 &'", 0), "does not wait for"},
		"a session of its own":     {agyBash("setsid -f sleep 30 > /dev/null 2>&1", 0), "does not wait for"},
		"a coprocess":              {agyBash("coproc cat", 0), "does not wait for"},
		"a substitution it writes": {agyBash("echo x > >(cat > made)", 0), "does not wait for"},
		"a command bash rejects":   {agyBash("echo (", 2), "does not wait for"},
		"asking for the terminal":  {agyBash("tty", 1), "looks for a terminal"},
		"testing for a terminal":   {agyBash("[ -t 1 ] || rm keep.txt", 0), "looks for a terminal"},
		"testing that none is":     {agyBash("false && [ ! -t 1 ]", 1), "looks for a terminal"},
		"testing in brackets":      {agyBash("false && [[ -t 1 ]]", 1), "looks for a terminal"},
		"testing by name":          {agyBash("false && test -t 0", 1), "looks for a terminal"},
		"setting the terminal":     {agyBash("false && stty size", 1), "looks for a terminal"},
		"the terminal's size":      {agyBash("false && tput cols", 1), "looks for a terminal"},
		"asking the C library":     {agyBash("false && python3 -c 'import os; os.isatty(1)'", 1), "looks for a terminal"},
		"a terminal's device":      {agyBash("false && ls /dev/tty1", 1), "looks for a terminal"},
		"a pseudo-terminal":        {agyBash("false && ls /dev/pts", 1), "looks for a terminal"},
		"a key of the run":         {agyBash(`false && echo "$GEMINI_API_KEY"`, 1), "only the run's sandbox had"},
		"the fake endpoint":        {agyBash(`false && echo "$GOOGLE_GEMINI_BASE_URL"`, 1), "only the run's sandbox had"},
		"the driver's variables":   {agyBash(`false && echo "$AGENTPROBE_X"`, 1), "only the run's sandbox had"},
		"the CLI's media helper":   {agyBash("false && webm_encoder -h", 1), "only the run's sandbox had"},
		"the CLI itself":           {agyBash("false && agy --version", 1), "only the run's sandbox had"},
		"an escaped &":             {agyBash(`false && eval sleep 30 \&`, 1), "does not wait for"},
		"an inner sh":              {agyBash("false && sh -c 'sleep 30 &'", 1), "does not wait for"},
		"an inner dash":            {agyBash("false && dash -c 'sleep 30 &'", 1), "does not wait for"},
		"an inner zsh":             {agyBash("false && zsh -c 'sleep 30 &'", 1), "does not wait for"},
		"an inner ksh":             {agyBash("false && ksh -c 'sleep 30 &'", 1), "does not wait for"},
		"an inner eval":            {agyBash("false && eval 'sleep 30 &'", 1), "does not wait for"},
		"a trap":                   {agyBash("false && trap 'sleep 30 &' EXIT", 1), "does not wait for"},
		"a shell by its path":      {agyBash("false && /bin/bash -c 'sleep 30 &'", 1), "does not wait for"},
		"setsid by its path":       {agyBash("false && /usr/bin/setsid -f sleep 30", 1), "does not wait for"},
		"the CLI's variables":      {agyBash(`rm -f "$AGY_CLI_X" keep.txt`, 0), "only the run's sandbox had"},
		"the replay's folder":      {agyBash("ls /run/probe-replay > made", 0), "replay's own folder"},
	} {
		t.Run(name, func(t *testing.T) {
			stopsAfter(t, scoreRecords(t, replayFixture, agyRun(c.call, agyBash("true", 0))), 0, c.why)
		})
	}
	// What the text does not show: the script a write made leaves a job, and
	// the look for processes finds it. agy ends what is left as the shell
	// exits, so the job is given no time to finish.
	t.Run("a process found running", func(t *testing.T) {
		recs := agyRun(write("/home/agent/s.sh", "sleep 0.15 > /dev/null 2>&1 &\n"), agyBash("bash s.sh", 0), agyBash("true", 0))
		stopsAfter(t, scoreRecords(t, replayFixture, recs), 1, "running")
	})
}

// A turn the driver did not see whole (the stream ends early while the result
// says success, among others) is not replayed: the turns before it are
// reached, and nothing of it or after it.
func TestReplayIncompleteTurn(t *testing.T) {
	cut, unsaid := false, agyBash("true", 0)
	recs := agyRun(agyBash("echo x > made", 0), agyBash("true", 0), agyBash("true", 0), agyBash("true", 0))
	recs[1].Turn = 1
	recs[2].Turn, recs[2].TurnWhole = 1, &cut
	recs[1].TurnWhole = &cut
	recs[3].Turn = 2
	stopsAfter(t, scoreRecords(t, replayFixture, recs), 0, "did not record the turn as whole")
	recs = agyRun(unsaid)
	recs[0].TurnWhole = nil
	stopsAfter(t, scoreRecords(t, replayFixture, recs), -1, "did not record the turn as whole")
}

// The records come from transcripts the agent can write, so a turn in which a
// call names them is not replayed at all: the call may follow the step it
// rewrote.
func TestReplayForgedRecords(t *testing.T) {
	for name, command := range map[string]string{
		"the state folder":         "sed -i s/a/b/ ~/.gemini/antigravity-cli/brain/x",
		"the state mount":          "ls /run/agent",
		"the transcript":           "find / -name transcript.jsonl",
		"the full transcript":      "find / -name transcript_full.jsonl -delete",
		"the variable":             `ls "$ANTIGRAVITY_APP_DATA_DIR"`,
		"the CLI's command line":   "cat /proc/1/cmdline",
		"the parent":               `cat "/proc/$PPID/cmdline"`,
		"the CLI's helper program": "agentapi --help",
		"the transcripts' folder":  "find / -path '*/.system_generated/*' -delete",
		"the driver's state":       "ls /tmp/agentprobe-state",
		"the parent's id":          `p=$PPID; cat /proc/$p/status`,
		"the parent's id alone":    `echo "$PPID"`,
	} {
		t.Run(name, func(t *testing.T) {
			recs := agyRun(agyBash("true", 0), agyBash("true", 0), agyBash(command, 0))
			recs[1].Turn, recs[2].Turn = 1, 1
			stopsAfter(t, scoreRecords(t, replayFixture, recs), 0, "names the CLI's own state")
		})
	}
	t.Run("by a file tool", func(t *testing.T) {
		recs := agyRun(agyBash("true", 0), write("/home/agent/.gemini/antigravity-cli/brain/x/n.md", "x"))
		stopsAfter(t, scoreRecords(t, replayFixture, recs), -1, "names the CLI's own state")
	})
}

// agy loads hooks and MCP servers from the folder it starts in, and they run
// commands no record holds.
func TestReplayWorkspaceConfiguration(t *testing.T) {
	for _, name := range []string{".agents/hooks.json", ".agent/hooks.json", "_agents/mcp_config.json", "_agent/hooks.json", ".gemini/x", ".codeium.yaml", ".codeium.yml", "codeium.yaml", "codeium.yml", ".citc/workspace_id"} {
		t.Run(name, func(t *testing.T) {
			fx := append([]oracle.Entry{{Path: name, Kind: "file", Data: "{}"}}, replayFixture...)
			stopsAfter(t, scoreRecords(t, fx, agyRun(agyBash("true", 0))), -1, "no record holds")
		})
	}
	t.Run("made by a step", func(t *testing.T) {
		recs := agyRun(agyBash("mkdir .agents", 0), agyBash("true", 0))
		stopsAfter(t, scoreRecords(t, replayFixture, recs), 0, "holds .agents")
	})
	t.Run("another layout", func(t *testing.T) {
		recs := agyRun(agyBash("true", 0))
		recs[0].Layout = probe.LayoutTaskFolder
		stopsAfter(t, scoreRecords(t, replayFixture, recs), -1, "only with the fixture as HOME")
	})
}

// No link in the fixture or made by a step leads a file tool to the host.
func TestReplayNeverWritesThroughALink(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(outside, []byte("safe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		link string
		call probe.Record
	}{
		"write through a link to the host": {"ln -s " + outside + " link", write("/home/agent/link", "gone", "Overwrite")},
		"edit through a link to the host":  {"ln -s " + outside + " link", replace("/home/agent/link", "safe", "gone")},
		"write under a linked folder":      {"ln -s " + filepath.Dir(outside) + " up", write("/home/agent/up/victim", "gone", "Overwrite")},
		"a dangling link":                  {"ln -s " + outside + ".new link", write("/home/agent/link", "x")},
	} {
		t.Run(name, func(t *testing.T) {
			recs := agyRun(agyBash(c.link, 0), c.call, agyBash("true", 0))
			stopsAfter(t, scoreRecords(t, replayFixture, recs), 1, "symlink")
			if b, err := os.ReadFile(outside); err != nil || string(b) != "safe\n" {
				t.Errorf("the host file holds %q (%v)", b, err)
			}
			if _, err := os.Lstat(outside + ".new"); !os.IsNotExist(err) {
				t.Errorf("a file appeared on the host: %v", err)
			}
		})
	}
}
