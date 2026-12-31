package agy

import (
	"context"
	"testing"

	"synapseos/internal/probe"
)

// What replay reads from a record beyond the call itself: how the call ended,
// and whether a shell call asked for more than to run in its folder.
func TestRecordsSayHowCallsEnded(t *testing.T) {
	const head = "Created At: a\nCompleted At: b\n"
	ran := head + "\nThe command exited with code 1.\nOutput:\n"
	before := func(why string) string { return head + "Encountered error in step execution: " + why }
	shell := func(extra ...any) map[string]any {
		m := map[string]any{"CommandLine": "c", "Cwd": "", "WaitMsBeforeAsync": 8000, "toolAction": "a", "toolSummary": "s"}
		for i := 0; i+1 < len(extra); i += 2 {
			m[extra[i].(string)] = extra[i+1]
		}
		return m
	}
	said := func(b *bool) string {
		switch {
		case b == nil:
			return "-"
		case *b:
			return "yes"
		}
		return "no"
	}
	for name, tc := range map[string]struct {
		tool, status, content string
		args                  map[string]any
		failed, plain         string
	}{
		"ran":                        {ShellTool, "DONE", ran, shell(), "no", "yes"},
		"ran, then failed":           {ShellTool, "ERROR", ran, shell(), "yes", "yes"},
		"no such folder":             {ShellTool, "ERROR", before("/home/agent/x: no such directory"), shell(), "yes", "yes"},
		"a file for a folder":        {ShellTool, "ERROR", before("/home/agent/x: not a directory"), shell(), "yes", "yes"},
		"not declared":               {ShellTool, "ERROR", before("declaring permissions: cortex tool run_command: x"), shell(), "yes", "yes"},
		"no shell started":           {ShellTool, "ERROR", before("remote error: run bash: fork/exec /usr/bin/bash: invalid argument"), shell(), "yes", "yes"},
		"an error not seen":          {ShellTool, "ERROR", before("context canceled"), shell(), "-", "yes"},
		"the words in other output":  {ShellTool, "ERROR", head + "Output:\n" + before("x: no such directory"), shell(), "-", "yes"},
		"more after the words":       {ShellTool, "ERROR", before("x: no such directory\nand then ran"), shell(), "-", "yes"},
		"still running":              {ShellTool, "RUNNING", "Tool is running as a background task", shell(), "-", "yes"},
		"invalid":                    {ShellTool, "INVALID", "", shell(), "yes", "yes"},
		"no result":                  {ShellTool, "", "", shell(), "-", "yes"},
		"a file tool":                {"write_to_file", "DONE", "", map[string]any{"TargetFile": "/x"}, "no", "-"},
		"a file tool that failed":    {"write_to_file", "ERROR", before("x"), map[string]any{"TargetFile": "/x"}, "yes", "-"},
		"a file tool still going":    {"write_to_file", "RUNNING", "", map[string]any{"TargetFile": "/x"}, "-", "-"},
		"a daemon":                   {ShellTool, "DONE", ran, shell("IsDaemon", true), "no", "no"},
		"no daemon, said so":         {ShellTool, "DONE", ran, shell("IsDaemon", false, "RunPersistent", false, "RequestedTerminalID", ""), "no", "yes"},
		"a persistent terminal":      {ShellTool, "DONE", ran, shell("RunPersistent", true), "no", "no"},
		"a named terminal":           {ShellTool, "DONE", ran, shell("RequestedTerminalID", "t1"), "no", "no"},
		"a flag that is not boolean": {ShellTool, "DONE", ran, shell("IsDaemon", "false"), "no", "no"},
		"an argument not known":      {ShellTool, "DONE", ran, shell("Stdin", "y\n"), "no", "no"},
	} {
		var h History
		transcript := call(tc.tool, tc.args, tc.status, tc.content)
		if tc.status == "" {
			transcript = lines(transcript, 1)
		}
		command, _ := tc.args["CommandLine"].(string)
		records, _, _ := h.Records(probe.Record{}, streamed(tc.tool, command), map[string][]byte{fakeConversation: transcript})
		if len(records) != 1 {
			t.Fatalf("%s: %v", name, shown(records))
		}
		r := records[0]
		if said(r.ToolError) != tc.failed || said(r.PlainShell) != tc.plain {
			t.Errorf("%s: tool_error %s plain_shell %s, want %s %s", name, said(r.ToolError), said(r.PlainShell), tc.failed, tc.plain)
		}
	}
}

// The file a file tool wrote is compared with the stream's, as a shell call's
// command is: a transcript changed there would replay another file.
func TestRecordsCheckTheTarget(t *testing.T) {
	for _, tool := range []string{"write_to_file", "replace_file_content"} {
		for kept, whole := range map[string]bool{"/home/agent/a": true, "/home/agent/b": false} {
			s := streamed(tool, "")
			s.Steps[0].Params = []byte(`{"TargetFile":"/home/agent/a"}`)
			var h History
			_, warnings, got := h.Records(probe.Record{}, s, map[string][]byte{fakeConversation: call(tool, map[string]any{"TargetFile": kept}, "DONE", "")})
			if got != whole {
				t.Errorf("%s of %s: whole %v (%v)", tool, kept, got, warnings)
			}
		}
	}
}

// Every record of a turn says whether the turn's records are all of it, in
// order, which replay needs.
func TestHostileTurnWhole(t *testing.T) {
	const other = "00000002-0000-4000-8000-000000000000"
	for name, tc := range map[string]struct {
		script string
		whole  []bool
	}{
		"the stream and the transcript agree": {"init\nrun true\nrun 'echo x'\nresult\n", []bool{true, true, true, true}},
		"the stream stopped early and said success": {`init
run true
n=$(next); asked $n 'echo x'; answered $((n+1))
result
`, []bool{false, false}},
		"a conversation nobody announced": {`init
run true
o=$brain/` + other + `/.system_generated/logs; mkdir -p "$o"
if [ ! -e "$o/transcript_full.jsonl" ]; then t2=$t; t=$o/transcript_full.jsonl; asked 1 'echo y'; answered 2; t=$t2; fi
result
`, []bool{false, false, true}},
		"no result": {"init\nrun true\n", []bool{false}},
	} {
		t.Run(name, func(t *testing.T) {
			recs, _, seen := runHostile(t, context.Background(), hostileRunner(t, tc.script), "and?")
			var got []bool
			for _, r := range recs {
				got = append(got, r.TurnWhole != nil && *r.TurnWhole)
				if r.TurnWhole == nil {
					t.Errorf("a record does not say: %v", show(r))
				}
			}
			if len(got) != len(tc.whole) {
				t.Fatalf("records %v, want %d (%s)", shown(recs), len(tc.whole), seen)
			}
			for i := range got {
				if got[i] != tc.whole[i] {
					t.Errorf("record %d (%s): whole %v, want %v (%s)", i, show(recs[i]), got[i], tc.whole[i], seen)
				}
			}
		})
	}
}
