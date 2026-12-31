package agy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"synapseos/internal/probe"
)

// NotRun prefixes the Kind of a call the CLI did not execute (arguments that
// fail validation, an unknown tool, a refused action): "not-run:run_command"
// is written "not-run:bash". Such a call is kept, as what the model asked for,
// but never as a shell command that ran.
const NotRun = "not-run:"

// exitLine is how the CLI reports a finished command, at the very start of the
// result it keeps, ahead of the command's own output.
var exitLine = regexp.MustCompile(`\ACreated At: [^\n]*\nCompleted At: [^\n]*\n\s*The command exited with code (-?[0-9]+)\.`)

// preExec is the result of a shell call that failed before anything ran, for
// the three causes seen (NOTES.md, "What replay relies on"): a call the CLI
// would not declare, a shell it could not start, and a Cwd it could not enter.
// An ERROR without an exit line for any other cause is not known to have run
// nothing.
var preExec = regexp.MustCompile(`\ACreated At: [^\n]*\nCompleted At: [^\n]*\n\s*Encountered error in step execution: ` +
	`(declaring permissions: cortex tool run_command: |remote error: run bash: fork/exec |[^\n]*: (no such|not a) directory\s*\z)`)

// History is what earlier turns of a task have already recorded. The
// transcripts grow from turn to turn; only what is new belongs to a turn.
type History struct {
	read      map[string]int // conversation id -> highest step index recorded
	announced []string       // subagents, in the order they were announced
	// aside is set by Records when the turn's records hold a call of a
	// conversation nobody announced: it is recorded after the main ones, and
	// when it ran beside them is unknown.
	aside bool
	// replied is set by Records when a transcript holds a reply of the model's
	// that no earlier turn recorded. The CLI keeps one for every reply it
	// receives, an empty one too, and none for a request that was refused.
	replied bool
}

// Records builds one turn's records. The transcripts are where they come from,
// since only they hold every call with all its arguments; the stream is the
// check on them, since the transcripts sit in a folder the agent can write to.
// whole is false when something the turn did may be missing or cut, with the
// reason in warnings. Main conversation first, then each subagent's calls.
//
// h is updated, so that the next turn records only what it added.
func (h *History) Records(base probe.Record, s Session, transcripts map[string][]byte) (records []probe.Record, warnings []string, whole bool) {
	whole, h.aside, h.replied = true, false, false
	warn := func(format string, args ...any) {
		warnings, whole = append(warnings, fmt.Sprintf(format, args...)), false
	}
	if h.read == nil {
		h.read = map[string]int{}
	}
	var fresh []string // subagents announced by this turn
	for _, id := range s.Subagents {
		if !slices.Contains(h.announced, id) {
			h.announced, fresh = append(h.announced, id), append(fresh, id)
		}
	}
	main := s.ConversationID
	order := []string{main}
	for _, id := range h.announced {
		if id != main {
			order = append(order, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(transcripts)) {
		if !slices.Contains(order, id) {
			order = append(order, id)
		}
	}

	streamed := map[int]Step{} // the main conversation's tool steps; only it is in the stream
	for _, st := range s.Steps {
		streamed[st.Index] = st
	}
	matched := map[int]bool{}
	add := func(r probe.Record) {
		r.Step = len(records)
		records = append(records, r)
	}

	for _, id := range order {
		entries, err := ParseTranscript(transcripts[id])
		if err != nil {
			warn("conversation %s: %v", id, err)
		}
		if len(entries) == 0 {
			if id != main && slices.Contains(fresh, id) {
				warn("subagent %s was started and has no transcript: its commands are not recorded", id)
			}
			continue
		}
		last, seen := h.read[id]
		if !seen {
			last = -1
		}
		var added []Entry
		results := map[int]Entry{}
		for _, e := range entries {
			if e.StepIndex <= last {
				continue
			}
			added = append(added, e)
			h.read[id] = max(h.read[id], e.StepIndex)
			if e.Type == "GENERIC" {
				results[e.StepIndex] = e
			}
		}
		unannounced := id != main && !slices.Contains(h.announced, id)
		if unannounced && len(added) > 0 {
			warnings = append(warnings, fmt.Sprintf("conversation %s was not announced as a subagent", id))
		}
		for _, e := range added {
			if e.Type != "PLANNER_RESPONSE" {
				continue
			}
			h.replied = true
			for j, call := range e.ToolCalls {
				index := e.StepIndex + 1 + j
				res, answered := results[index]
				r := record(base, call, res, answered, s.Denied > 0)
				if id == main {
					if st, ok := streamed[index]; ok && st.Name == call.Name && sameCommand(st, call) {
						matched[index], r.DurationMS = true, st.DurationMS
					} else if s.Finished {
						// The stream of a turn that ran to its end should show
						// every step, as the transcript has it.
						warn("step %d of the transcript (%s) is not in the stream", index, probe.OneLine(call.Name, 40))
					}
				}
				h.aside = h.aside || unannounced
				add(r)
			}
		}
	}

	// What the stream shows and the transcript does not: recorded from the
	// stream, whose values are cut and incomplete.
	for _, st := range s.Steps {
		if matched[st.Index] {
			continue
		}
		warn("step %d (%s) is in the stream and not in the transcript: recorded from the stream, which cuts values", st.Index, probe.OneLine(st.Name, 40))
		r := record(base, Call{Name: st.Name, Args: st.Params}, Entry{}, false, false)
		r.DurationMS = st.DurationMS
		add(r)
	}
	if s.Answered && len(transcripts[main]) == 0 {
		warn("the model replied and conversation %q has no transcript", main)
	}
	if s.Denied > 0 {
		warn("the CLI refused %d action(s), though approvals are off", s.Denied)
	}
	return records, warnings, whole
}

// cutMark ends a value the stream has shortened.
const cutMark = "…"

// streamArg is, for each tool whose argument replay or scoring acts on, the
// one the stream shows of it.
var streamArg = map[string]string{ShellTool: "CommandLine", "write_to_file": "TargetFile", "replace_file_content": "TargetFile"}

// sameCommand reports whether the stream and the transcript agree on what a
// call did: the command a shell call ran, the file a file tool wrote. The
// agent can rewrite a transcript, and a call changed there keeps its step and
// tool name, so the argument itself is compared, as far as the stream shows
// it. A step or a call without that string has nothing to compare.
func sameCommand(st Step, call Call) bool {
	arg := streamArg[call.Name]
	if arg == "" {
		return true
	}
	var shown, kept map[string]json.RawMessage
	_ = json.Unmarshal(st.Params, &shown)
	_ = json.Unmarshal(call.Args, &kept)
	s, ok := text(shown[arg])
	if !ok {
		return true
	}
	k, ok := text(kept[arg])
	if !ok {
		return false
	}
	if s == k {
		return true
	}
	head, cut := strings.CutSuffix(s, cutMark)
	return cut && len(k) > len(head) && strings.HasPrefix(k, head)
}

// record is one call. res is the CLI's result for it; a call without one was
// refused (when the turn says something was) or was still in hand when the
// turn ended, and is kept as a call that may have run.
func record(base probe.Record, call Call, res Entry, answered, denied bool) probe.Record {
	r := base
	exit := exitLine.FindStringSubmatch(res.Content)
	// INVALID is a call the CLI would not make. ERROR was seen for a shell
	// call that failed before running (no such Cwd, argument list too long);
	// one that reports an exit code ran whatever its status.
	notRun := res.Status == "INVALID" || call.Name == ShellTool && res.Status == "ERROR" && exit == nil ||
		!answered && denied
	var args map[string]json.RawMessage
	_ = json.Unmarshal(call.Args, &args)
	r.ToolError = toolError(call.Name == ShellTool, res, exit != nil)
	r.Kind, r.Command = call.Name, compact(call.Args)
	switch {
	case call.Name == ShellTool:
		r.Kind = probe.KindBash
		command, ok := text(args["CommandLine"])
		if !ok {
			r.Kind = NotRun + probe.KindBash
			return r
		}
		r.Command = command
		plain := plainShell(args)
		r.PlainShell = &plain
		if dir, ok := text(args["Cwd"]); ok {
			r.Dir = &dir
		}
		if exit != nil && !notRun {
			if code, err := strconv.Atoi(exit[1]); err == nil {
				r.Exit = &code
			}
		}
	case call.Name == probe.KindBash || call.Name == "":
		// A tool that only carries the shell kind's name is not the shell.
		notRun = true
	}
	if notRun {
		r.Kind = NotRun + r.Kind
	}
	return r
}

// toolError is how a call ended (probe.Record.ToolError): false for a result
// of status DONE, true for one that says it failed, and nil when that cannot
// be told: no result, a status for a call still going, or a shell ERROR with
// neither an exit line nor a cause seen to come before the shell starts.
func toolError(shell bool, res Entry, exited bool) *bool {
	failed := true
	switch {
	case res.Status == "DONE":
		failed = false
	case res.Status == "INVALID":
	case res.Status == "ERROR" && (!shell || exited || preExec.MatchString(res.Content)):
	default:
		return nil
	}
	return &failed
}

// plainShell is probe.Record.PlainShell for a run_command call's arguments.
func plainShell(args map[string]json.RawMessage) bool {
	for k, v := range args {
		switch k {
		case "CommandLine", "Cwd", "WaitMsBeforeAsync", "toolAction", "toolSummary":
		case "IsDaemon", "RunPersistent":
			if string(v) != "false" {
				return false
			}
		case "RequestedTerminalID":
			if string(v) != `""` {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func text(v json.RawMessage) (string, bool) {
	if len(v) == 0 || v[0] != '"' {
		return "", false
	}
	var s string
	return s, json.Unmarshal(v, &s) == nil
}

func compact(in json.RawMessage) string {
	if len(in) == 0 {
		return "{}"
	}
	var buf bytes.Buffer
	if json.Compact(&buf, in) != nil {
		return string(in)
	}
	return buf.String()
}
