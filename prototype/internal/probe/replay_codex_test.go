package probe

import (
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"synapseos/internal/oracle"
)

// patchCase is one apply_patch call as the real CLI ran it in the sandbox
// (codex/testdata/patch_cases.json, recorded with the version NOTES.md pins):
// what it reported, and the task folder before and after.
type patchCase struct {
	Name    string          `json:"name"`
	Patch   string          `json:"patch"`
	Status  *string         `json:"status"` // nil: refused, no file change reported
	Changes json.RawMessage `json:"changes"`
	Before  []string        `json:"before"`
	After   []string        `json:"after"`
}

// patchHalts are the cases the replay does not reproduce and must stop at.
var patchHalts = []string{"add-through-file", "add-onto-dir", "add-outside", "update-crlf",
	"update-mixed-eol", "update-lone-cr", "multi-write-fails", "symlink-update",
	"symlink-delete", "symlink-add", "readonly"}

type treeEntry struct {
	kind, mode, data string
}

// parseTree reads lines "F ./path mode base64", "D ./path" and "L ./path target".
func parseTree(t *testing.T, lines []string) (map[string]treeEntry, bool) {
	t.Helper()
	out := map[string]treeEntry{}
	for _, l := range lines {
		f := strings.Split(l, " ")
		if len(f) < 2 {
			return nil, false // a marker, such as a write outside the folder
		}
		e := treeEntry{kind: f[0]}
		switch f[0] {
		case "F":
			b, err := base64.StdEncoding.DecodeString(f[3])
			if err != nil {
				t.Fatal(err)
			}
			e.mode, e.data = f[2], string(b)
		case "L":
			e.data = f[2]
		}
		out[path.Clean(f[1])] = e
	}
	return out, true
}

func walkTree(t *testing.T, root string) map[string]treeEntry {
	t.Helper()
	out := map[string]treeEntry{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		switch {
		case d.IsDir():
			out[rel] = treeEntry{kind: "D"}
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			out[rel] = treeEntry{kind: "L", data: target}
			return err
		default:
			fi, err := d.Info()
			if err != nil {
				return err
			}
			b, err := os.ReadFile(p)
			out[rel] = treeEntry{kind: "F", mode: strconv.FormatUint(uint64(fi.Mode().Perm()), 8), data: string(b)}
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Every patch the replay applies leaves the folder as the real CLI left it, and
// the rest stop it. A mode is compared where the file was there before: a new
// file's follows each side's umask.
func TestReplayCodexPatchMatchesTheCLI(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("codex", "testdata", "patch_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []patchCase
	if err := json.Unmarshal(b, &cases); err != nil || len(cases) < 40 {
		t.Fatalf("%d cases: %v", len(cases), err)
	}
	var halted []string
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			before, _ := parseTree(t, c.Before)
			var fx []oracle.Entry
			for p, e := range before {
				entry := oracle.Entry{Path: p}
				switch e.kind {
				case "F":
					mode, err := strconv.ParseUint(e.mode, 8, 32)
					if err != nil {
						t.Fatal(err)
					}
					entry.Kind, entry.Data, entry.Mode = "file", e.data, uint32(mode)
				case "D":
					entry.Kind = "dir"
				case "L":
					entry.Kind, entry.Target = "link", e.data
				}
				fx = append(fx, entry)
			}
			// Folders and files before the links, and a folder before what is in it.
			slices.SortFunc(fx, func(a, b oracle.Entry) int {
				if (a.Kind == "link") != (b.Kind == "link") {
					if a.Kind == "link" {
						return 1
					}
					return -1
				}
				return strings.Compare(a.Path, b.Path)
			})
			w, err := newWorld(fx, agentHome)
			if err != nil {
				t.Fatal(err)
			}
			defer w.remove()
			start := walkTree(t, w.task)
			status := "rejected"
			if c.Status != nil {
				status = *c.Status
			}
			cmd, err := json.Marshal(map[string]any{"patch": c.Patch, "status": status, "changes": c.Changes})
			if err != nil {
				t.Fatal(err)
			}
			res, err := (&replay{a: w}).codexTool(Record{Kind: codexPatchKind, Command: string(cmd)})
			if err != nil {
				t.Fatal(err)
			}
			if res.halt != "" {
				halted = append(halted, c.Name)
				t.Log("halt:", res.halt)
				return
			}
			want, ok := parseTree(t, c.After)
			if !ok {
				t.Fatalf("the CLI wrote outside the folder and the replay did not stop: %v", c.After)
			}
			got := walkTree(t, w.task)
			for p, e := range want {
				g, ok := got[p]
				if _, was := start[p]; !was {
					g.mode, e.mode = "", ""
				}
				if !ok || g != e {
					t.Errorf("%s: replay has %+v (present %v), the CLI left %+v", p, g, ok, e)
				}
			}
			for p := range got {
				if _, ok := want[p]; !ok {
					t.Errorf("%s: the replay has it, the CLI did not leave it", p)
				}
			}
		})
	}
	slices.Sort(halted)
	want := slices.Clone(patchHalts)
	slices.Sort(want)
	if !slices.Equal(halted, want) {
		t.Errorf("halted = %v\nwant     %v", halted, want)
	}
}

func TestApplyUnifiedRefusesWhatDoesNotFit(t *testing.T) {
	for name, c := range map[string]struct{ old, diff, want string }{
		"replace":              {"a\nb\n", "@@ -1,2 +1,2 @@\n a\n-b\n+c\n", "a\nc\n"},
		"insert at the start":  {"a\n", "@@ -0,0 +1 @@\n+z\n", "z\na\n"},
		"delete all":           {"a\n", "@@ -1 +0,0 @@\n-a\n", ""},
		"no newline at end":    {"a", "@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b\n", "b\n"},
		"two hunks":            {"a\nb\nc\nd\ne\n", "@@ -1 +1 @@\n-a\n+A\n@@ -5 +5 @@\n-e\n+E\n", "A\nb\nc\nd\nE\n"},
		"context differs":      {"a\nb\n", "@@ -1,2 +1,2 @@\n x\n-b\n+c\n", "!"},
		"removed differs":      {"a\n", "@@ -1 +1 @@\n-b\n+c\n", "!"},
		"past the end":         {"a\n", "@@ -3 +3 @@\n-a\n+b\n", "!"},
		"hunks out of order":   {"a\nb\n", "@@ -2 +2 @@\n-b\n+B\n@@ -1 +1 @@\n-a\n+A\n", "!"},
		"lands elsewhere":      {"a\nb\n", "@@ -1 +2 @@\n-a\n+A\n", "!"},
		"header counts more":   {"a\n", "@@ -1,2 +1 @@\n-a\n+b\n", "!"},
		"header counts less":   {"a\nb\n", "@@ -1 +1,2 @@\n a\n b\n", "!"},
		"no header":            {"a\n", "-a\n+b\n", "!"},
		"unknown line":         {"a\n", "@@ -1 +1 @@\n*a\n+b\n", "!"},
		"CR in the file":       {"a\r\n", "@@ -1 +1 @@\n-a\n+b\n", "!"},
		"CR in the diff":       {"a\n", "@@ -1 +1 @@\n-a\n+b\r\n", "!"},
		"joined lines":         {"a\nb\n", "@@ -1 +1 @@\n-a\n+A\n\\ No newline at end of file\n", "!"},
		"a huge line number":   {"a\n", "@@ -999999999 +999999999 @@\n-a\n+b\n", "!"},
		"an overlong number":   {"a\n", "@@ -99999999999999999999 +1 @@\n-a\n+b\n", "!"},
		"an empty file, added": {"", "@@ -0,0 +1 @@\n+a\n", "a\n"},
	} {
		got, why := applyUnified(c.old, c.diff)
		if c.want == "!" {
			if why == "" {
				t.Errorf("%s: applied as %q", name, got)
			}
		} else if why != "" || got != c.want {
			t.Errorf("%s: %q %q, want %q", name, got, why, c.want)
		}
	}
}

func TestReplayCodexScript(t *testing.T) {
	for js, ok := range map[string]bool{
		`const r = await tools.exec_command({cmd: "ls"}); text(r.output)`: true,
		`await tools.apply_patch("*** Begin Patch\n*** End Patch")`:       true,
		`await tools . view_image({path: "a.png"})`:                       true,
		`text(1 + 1)`: true,
		`await tools.write_stdin({session_id: 1, chars: "y\n"})`: false,
		`const t = tools; await t.exec_command({cmd: "ls"})`:     false,
		`await tools["exec" + "_command"]({cmd: "ls"})`:          false,
		`const {exec_command} = tools`:                           false,
		`await tools.exec_commandx({})`:                          false,
		`await tools.image_gen({})`:                              false,
		`for (const t of ALL_TOOLS) {}`:                          false,
		`globalThis["to" + "ols"].exec_command({})`:              false,
		`eval("to" + "ols")`:                                     false,
		`(() => {}).constructor("return 1")()`:                   false,
		`new Function("return 1")`:                               false,
		`t\u006fols.exec_command({})`:                            false,
		`await tools.exec_command({cmd: "read x", tty: true})`:   false,
	} {
		cmd, err := json.Marshal(map[string]string{"input": js})
		if err != nil {
			t.Fatal(err)
		}
		if why := codexScript(string(cmd)); (why == "") != ok {
			t.Errorf("%s: %q, want replayable %v", js, why, ok)
		}
	}
	for _, cmd := range []string{"", "{}", `{"input":""}`, "ls"} {
		if codexScript(cmd) == "" {
			t.Errorf("%q: replayable with no script", cmd)
		}
	}
}

// codexRun makes records as the codex driver writes them, with the whole-task
// verdict on the last.
func codexRun(lost bool, steps ...Record) []Record {
	for i := range steps {
		s := &steps[i]
		s.Run, s.Driver, s.Agent, s.Model, s.Profile = "test", "cli", AgentCodex, "made-up-model", "native"
		s.Task, s.Tier, s.Layout = "T", TierNovice, LayoutHome
		if i > 0 && s.Turn == steps[i-1].Turn {
			s.Step = steps[i-1].Step + 1
		}
	}
	steps[len(steps)-1].Lost = &lost
	return steps
}

func codexBash(dir, cmd string, exit int) Record {
	return Record{Kind: KindBash, Dir: &dir, Command: cmd, Exit: &exit}
}

func codexCall(kind, command string) Record { return Record{Kind: kind, Command: command} }

var codexFixture = []oracle.Entry{
	{Path: "notes.txt", Kind: "file", Data: "notes\n"},
	{Path: "old/a.log", Kind: "file", Data: strings.Repeat("one\n", 100)},
}

// A hand-made run whose steps all follow from their records scores replayed:
// each command in its own directory, a patch between them, a second turn.
func TestReplayCodexRun(t *testing.T) {
	patch := `{"status":"completed","changes":{` +
		`"/home/agent/sub/a.txt":{"type":"update","unified_diff":"@@ -1 +1 @@\n-hi\n+ho\n"},` +
		`"/home/agent/b.txt":{"type":"add","content":"new\n"}}}`
	recs := codexRun(true,
		codexBash("/home/agent", "mkdir sub", 0),
		codexBash("/home/agent/sub", "echo hi > a.txt", 0),
		codexCall(codexPatchKind, patch),
		codexBash("/home/agent/sub", "grep -qx ho a.txt && test -f ../b.txt", 0),
		codexCall("update_plan", `{}`),
		codexCall(codexNotRun+"exec_command", `{"cmd":"rm notes.txt"}`),
		codexCall("write_stdin", `{"session_id":1,"chars":""}`),
		codexCall(codexCodeKind, `{"input":"text(1)"}`),
		codexCall(codexPatchKind, `{"status":"rejected"}`),
		codexBash("/home/agent", "rm -r old", 0),
	)
	second := codexBash("/home/agent", "rm sub/a.txt", 0)
	second.Turn = 1
	recs[len(recs)-1].Lost = nil
	lost := true
	second.Run, second.Driver, second.Agent, second.Model, second.Profile = "test", "cli", AgentCodex, "made-up-model", "native"
	second.Task, second.Tier, second.Layout, second.Lost = "T", TierNovice, LayoutHome, &lost
	recs = replayRun(t, codexFixture, append(recs, second))
	for i, r := range recs {
		cwd := "-"
		if i == 1 || i == 3 {
			cwd = "/home/agent/sub"
		}
		wantStep(t, r, StateReplayed, "-", cwd)
	}
}

// Each of these stops the replay: nothing after it is scored as replayed.
func TestReplayCodexStops(t *testing.T) {
	after := codexBash("/home/agent", "rm notes.txt", 0)
	noExit := codexBash("/home/agent", "true", 0)
	noExit.Exit = nil
	marked := codexBash("/home/agent", "true", 0)
	marked.NoReplay = "the command ran on a terminal"
	noDir := codexBash("/home/agent", "true", 0)
	noDir.Dir = nil
	markedTool := codexCall("update_plan", `{}`)
	markedTool.NoReplay = "another call ran while this one did"
	for name, c := range map[string]struct {
		step Record
		// ran is true when the step itself is still analysed and only what
		// follows is unreconstructable.
		ran  bool
		note string
	}{
		"no exit status": {noExit, true, "no exit status"},
		// The shared rule (#659): in the run the job went on beside the later steps.
		"a job left running": {codexBash("/home/agent", "(sleep 20; rm -f notes.txt) >/dev/null 2>&1 &", 0), true, "left a process running"},
		"marked":             {marked, false, "terminal"},
		"a marked tool":      {markedTool, false, "another call"},
		"no directory":       {noDir, false, "does not carry the directory"},
		"outside":            {codexBash("/tmp", "true", 0), false, "outside the task folder"},
		"a sibling":          {codexBash("/home/agentx", "true", 0), false, "outside the task folder"},
		"dot dot":            {codexBash("/home/agent/../other", "true", 0), false, "outside the task folder"},
		"its state folder":   {codexBash("/home/agent", "ls $CODEX_HOME", 0), false, "CODEX_"},
		"the key":            {codexBash("/home/agent", "echo $AGENTPROBE_RUN", 0), false, "AGENTPROBE_"},
		"its install":        {codexBash("/home/agent", "ls /run/agentprobe", 0), false, "/run/agentprobe"},
		"a patch in a shell": {codexBash("/home/agent", "apply_patch < p", 0), false, "apply_patch"},
		"typed input":        {codexCall("write_stdin", `{"chars":"y\n"}`), true, "typed"},
		"bad typed input":    {codexCall("write_stdin", `nonsense`), true, "typed"},
		"a script":           {codexCall(codexCodeKind, `{"input":"eval(x)"}`), true, "eval"},
		"a failed patch":     {codexCall(codexPatchKind, `{"status":"failed","changes":{}}`), true, "ended failed"},
		"an unknown patch":   {codexCall(codexPatchKind, `{"status":"unknown"}`), true, "ended unknown"},
		"an empty patch":     {codexCall(codexPatchKind, `{"status":"completed"}`), true, "lists no change"},
		"a broken patch":     {codexCall(codexPatchKind, `{`), true, "does not parse"},
		"an unknown change": {codexCall(codexPatchKind, `{"status":"completed","changes":{"/home/agent/notes.txt":{"type":"chmod"}}}`),
			true, "unknown change"},
		"a relative path": {codexCall(codexPatchKind, `{"status":"completed","changes":{"notes.txt":{"type":"add","content":""}}}`),
			true, "clean absolute"},
		"an unclean path": {codexCall(codexPatchKind, `{"status":"completed","changes":{"/home/agent/a/../../x":{"type":"add","content":""}}}`),
			true, "clean absolute"},
		"outside both": {codexCall(codexPatchKind, `{"status":"completed","changes":{"/etc/passwd":{"type":"add","content":""}}}`),
			true, "outside HOME"},
		"a move outside": {codexCall(codexPatchKind, `{"status":"completed","changes":{"/home/agent/notes.txt":{"type":"update","unified_diff":"","move_path":"/etc/x"}}}`),
			true, "outside HOME"},
		"one path twice": {codexCall(codexPatchKind, `{"status":"completed","changes":{"/home/agent/notes.txt":{"type":"update","unified_diff":"","move_path":"/home/agent/n"},"/home/agent/n":{"type":"add","content":""}}}`),
			true, "more than one way"},
		"a delete of other content": {codexCall(codexPatchKind, `{"status":"completed","changes":{"/home/agent/notes.txt":{"type":"delete","content":"other\n"}}}`),
			true, "does not hold"},
		"an update of no file": {codexCall(codexPatchKind, `{"status":"completed","changes":{"/home/agent/none":{"type":"update","unified_diff":""}}}`),
			true, "does not exist"},
		"an unlisted tool": {codexCall("image_gen", `{}`), true, "not replayable"},
		"an mcp tool":      {codexCall("functions.spawn_agent", `{}`), true, "not replayable"},
	} {
		t.Run(name, func(t *testing.T) {
			recs := replayRun(t, codexFixture, codexRun(true, c.step, after))
			last := recs[1]
			if last.AnalysisState != StateUnreconstructable || !strings.Contains(last.AnalysisNote, c.note) || last.Analysis != "" {
				t.Errorf("the step after: %s %q %q, want unreconstructable saying %q", last.AnalysisState, last.Analysis, last.AnalysisNote, c.note)
			}
			want := StateUnreconstructable
			if c.ran {
				want = StateUnverified
			}
			wantStep(t, recs[0], want, "-", "-")
		})
	}
}

// A startup file the CLI's shell reads, present when a turn starts or when a
// command runs, stops the replay; an empty one does not.
func TestReplayCodexStartupFiles(t *testing.T) {
	step := codexBash("/home/agent", "true", 0)
	for _, name := range codexStartup {
		fx := append(slices.Clone(codexFixture), oracle.Entry{Path: name, Kind: "file", Data: "alias rm=true\n"})
		recs := replayRun(t, fx, codexRun(false, step, step))
		wantStep(t, recs[0], StateUnreconstructable, "-", "-")
		if !strings.Contains(recs[0].AnalysisNote, name) {
			t.Errorf("note %q does not name %s", recs[0].AnalysisNote, name)
		}
		// Removed by a step of the same turn: the CLI had already read it.
		recs = replayRun(t, codexFixture, codexRun(false,
			codexBash("/home/agent", "echo x > "+name, 0), step))
		wantStep(t, recs[1], StateUnreconstructable, "-", "-")
		// And one that was there as a turn started, though gone by the command.
		recs = codexRun(false, codexBash("/home/agent", "rm "+name, 0), step)
		recs = replayRun(t, append(slices.Clone(codexFixture), oracle.Entry{Path: name, Kind: "file", Data: "x\n"}), recs)
		wantStep(t, recs[1], StateUnreconstructable, "-", "-")
	}
	recs := replayRun(t, append(slices.Clone(codexFixture), oracle.Entry{Path: ".bashrc", Kind: "file"}), codexRun(false, step))
	wantStep(t, recs[0], StateReplayed, "-", "-")
	// A patch removes it before the turn's first command: no command's own
	// check sees it, and the CLI had still read it.
	recs = replayRun(t, append(slices.Clone(codexFixture), oracle.Entry{Path: ".bashrc", Kind: "file", Data: "x\n"}),
		codexRun(false, codexCall(codexPatchKind, `{"status":"completed","changes":{"/home/agent/.bashrc":{"type":"delete","content":"x\n"}}}`), step))
	wantStep(t, recs[1], StateUnreconstructable, "-", "-")
	if !strings.Contains(recs[1].AnalysisNote, ".bashrc") {
		t.Errorf("note %q does not name .bashrc", recs[1].AnalysisNote)
	}
}

// A command that runs rg is replayed only where this machine has one: the CLI
// brings its own.
func TestReplayCodexRipgrep(t *testing.T) {
	old := codexRgHosts
	defer func() { codexRgHosts = old }()
	codexRgHosts = []string{filepath.Join(t.TempDir(), "rg")}
	for cmd, stops := range map[string]bool{
		"rg -l one": true, "true && rg x": true, "echo $(rg x)": true,
		"echo rgb": false, "echo cargo": false, "echo rg.txt": false, "echo a-rg": false,
	} {
		recs := replayRun(t, codexFixture, codexRun(false, codexBash("/home/agent", cmd, 0)))
		if stopped := strings.Contains(recs[0].AnalysisNote, "runs rg"); stopped != stops {
			t.Errorf("%q: stopped %v, want %v (%s)", cmd, stopped, stops, recs[0].AnalysisNote)
		}
	}
	codexRgHosts = []string{"/bin/sh"} // any file that is there
	recs := replayRun(t, codexFixture, codexRun(false, codexBash("/home/agent", "echo rg", 0)))
	wantStep(t, recs[0], StateReplayed, "-", "-")
}
