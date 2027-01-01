// Package codex is the Codex CLI driver of the agent command study
// (docs/agent-command-study.md, "Drivers"): it runs OpenAI's terminal coding
// agent headless inside bubblewrap, on a model provider the operator names or
// on a plan sign-in, and turns what the CLI reports into probe.Records.
//
// It mirrors internal/probe/pi and reuses claudecode's CLI-independent pieces
// (the task workdir, the jail, the network namespace, the redacting exec).
// The facts this package relies on about Codex were checked against
// codex-cli 0.180.0: its --help and sandboxed runs against a fake endpoint;
// NOTES.md lists each with its source.
//
// The CLI reports a turn twice. `codex exec --json` prints a stream of items
// with no arguments and no working directory, and the CLI writes a session
// file (the rollout) with each call the model made and each item's directory.
// Records are built from the rollout, and checked against the stream: the
// session file is in a folder the agent's commands can write, while they can
// add to the CLI's standard output but not take back what it wrote.
package codex

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"synapseos/internal/probe"
)

// The record kinds of Codex's own tools. A shell command is probe.KindBash.
const (
	// ToolPatch is a change the CLI applied itself, from the apply_patch
	// tool or from a shell call it intercepted. Command is a PatchCall.
	ToolPatch = "apply_patch"
	// ToolCode is a script of the code-mode "exec" tool, which the models
	// from gpt-5.6 on use. The commands and patches it ran are records of
	// their own.
	ToolCode = "exec"
	// ToolShell is a command that is not known to have run under bash:
	// another shell, or arguments the CLI refused.
	ToolShell = "exec_command"
	// NotRun prefixes the Kind of a call the CLI answered without running
	// anything: a tool that does not exist, or arguments it could not read.
	NotRun = "not-run:"
)

// The statuses a PatchCall can have besides the CLI's own "completed" and
// "failed".
const (
	PatchRejected = "rejected" // refused before anything was written
	PatchUnknown  = "unknown"  // no report of what it did
)

// The reasons a record carries in NoReplay.
const (
	noReplayOverlap  = "another call ran while this one did, so the state it saw is not known"
	noReplayOutlived = "the command was still running when its call returned"
	noReplayTerminal = "the command ran on a terminal"
	noReplayUnseen   = "the CLI's stream does not show what its session file says ran"
	noReplayMissing  = "the session file misses a command or patch this turn ran"
)

// PatchCall is the Command of a ToolPatch record. Changes is the CLI's own
// account of what it wrote, path by path.
type PatchCall struct {
	Patch   string                 `json:"patch,omitempty"`
	Status  string                 `json:"status"`
	Changes map[string]PatchChange `json:"changes,omitempty"`
}

// PatchChange is one path of a PatchCall: an "add" or a "delete" carries the
// file's whole content, an "update" a unified diff and, for a move, the new
// path.
type PatchChange struct {
	Type     string  `json:"type"`
	Content  *string `json:"content,omitempty"`
	Diff     *string `json:"unified_diff,omitempty"`
	MovePath *string `json:"move_path,omitempty"`
}

var threadID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Session is what one turn's stream says.
type Session struct {
	ThreadID  string // from thread.started; the id a follow-up resumes
	Started   bool   // turn.started: the CLI reached the agent loop
	Completed bool   // turn.completed
	Failed    bool   // turn.failed
	Error     string // the failure's text, else the last error line's
	// Replied: an item of the model's. An "error" item is the CLI's warning.
	Replied bool
	Items   []StreamItem
	// Concurrent: two commands or patches were in progress at once.
	Concurrent bool
	Warnings   []string
}

// Finished reports whether the turn ran to its end.
func (s Session) Finished() bool { return s.Completed && !s.Failed }

// StreamItem is a command or a patch as the stream shows it.
type StreamItem struct {
	ID      string
	Command string   // a command_execution's shell line, as one quoted string
	Paths   []string // a file_change's paths
	Exit    *int
	IsPatch bool
}

type streamEvent struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
	Item *struct {
		ID      string `json:"id"`
		Type    string `json:"type"`
		Command string `json:"command"`
		Exit    *int   `json:"exit_code"`
		Message string `json:"message"`
		Changes []struct {
			Path string `json:"path"`
		} `json:"changes"`
	} `json:"item"`
}

// lines calls f with each non-empty line. A line that is not a JSON object in
// valid UTF-8 is an error: a truncated or corrupted record must be noticed,
// not silently shortened.
func lines(what string, in io.Reader, f func([]byte) error) error {
	r := bufio.NewReader(in)
	for n := 1; ; n++ {
		raw, rerr := r.ReadBytes('\n')
		if t := bytes.TrimSpace(raw); len(t) > 0 {
			var err error
			switch {
			case !utf8.Valid(t):
				err = errors.New("not valid UTF-8")
			case t[0] != '{':
				err = errors.New("not a JSON object")
			default:
				err = f(t)
			}
			if err != nil {
				return fmt.Errorf("%s line %d: %w", what, n, err)
			}
		}
		if errors.Is(rerr, io.EOF) {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

// ParseStream reads one turn's `codex exec --json` output. What was read
// before a bad line comes back with the error.
func ParseStream(stream io.Reader) (Session, error) {
	var s Session
	open := map[string]bool{}
	index := map[string]int{}
	err := lines("stream", stream, func(raw []byte) error {
		var ev streamEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			return err
		}
		switch ev.Type {
		case "thread.started":
			// The first one: the CLI prints it before the agent can add
			// lines of its own.
			if s.ThreadID == "" {
				s.ThreadID = ev.ThreadID
			}
		case "turn.started":
			s.Started = true
		case "turn.completed":
			s.Completed = true
		case "turn.failed":
			s.Failed = true
			if ev.Error != nil {
				s.Error = ev.Error.Message
			}
		case "error":
			if !s.Failed {
				s.Error = ev.Message
			}
		case "item.started", "item.completed":
			it := ev.Item
			if it == nil {
				return fmt.Errorf("%s without an item", ev.Type)
			}
			if it.Type == "error" {
				s.Warnings = append(s.Warnings, it.Message)
				return nil
			}
			s.Replied = true
			if it.Type != "command_execution" && it.Type != "file_change" {
				return nil
			}
			i, seen := index[it.ID]
			if !seen {
				i = len(s.Items)
				index[it.ID] = i
				s.Items = append(s.Items, StreamItem{ID: it.ID})
			}
			item := &s.Items[i]
			item.Command, item.Exit, item.IsPatch = it.Command, it.Exit, it.Type == "file_change"
			item.Paths = nil
			for _, c := range it.Changes {
				item.Paths = append(item.Paths, c.Path)
			}
			slices.Sort(item.Paths)
			if ev.Type == "item.started" {
				open[it.ID] = true
				s.Concurrent = s.Concurrent || len(open) > 1
			} else {
				delete(open, it.ID)
			}
		}
		return nil
	})
	return s, err
}

// rollout is the part of one turn's session-file lines this package reads.
type rollout struct {
	order   []any // *call and *item, as written
	outputs []output
}

type call struct {
	id, name, args string
	custom         bool
	at             int // position in the file
	output         string
	done           int // position of its output; 0 while it has none
	item           *item
}

type output struct {
	id, text string
	at       int
}

type item struct {
	ID      string
	Type    string
	Command []string
	Cwd     string
	Exit    *int
	Millis  int64
	Changes map[string]PatchChange
	Status  string
	used    bool
}

func parseRollout(in io.Reader) (rollout, error) {
	var r rollout
	at := 0
	err := lines("session file", in, func(raw []byte) error {
		var l struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(raw, &l); err != nil {
			return err
		}
		if l.Type != "response_item" && l.Type != "event_msg" {
			return nil
		}
		var p struct {
			Type      string          `json:"type"`
			Name      string          `json:"name"`
			Namespace string          `json:"namespace"`
			Arguments json.RawMessage `json:"arguments"`
			Input     json.RawMessage `json:"input"`
			CallID    string          `json:"call_id"`
			Output    json.RawMessage `json:"output"`
			Item      json.RawMessage `json:"item"`
		}
		if err := json.Unmarshal(l.Payload, &p); err != nil {
			return err
		}
		at++
		switch {
		case l.Type == "event_msg":
			if p.Type != "item_completed" {
				return nil
			}
			it, err := parseItem(p.Item)
			if err != nil {
				return err
			}
			if it != nil {
				r.order = append(r.order, it)
			}
		case p.Type == "function_call" || p.Type == "custom_tool_call":
			c := &call{id: p.CallID, name: p.Name, custom: p.Type == "custom_tool_call", at: at}
			// "functions" is the namespace of the CLI's own tools: a call
			// that names it is the same call as one that does not.
			if p.Namespace != "" && p.Namespace != "functions" {
				c.name = p.Namespace + "." + p.Name
			}
			if c.name == "" {
				return fmt.Errorf("%s without a name", p.Type)
			}
			if c.custom {
				c.args = text(p.Input)
			} else {
				c.args = text(p.Arguments)
			}
			r.order = append(r.order, c)
		case strings.HasSuffix(p.Type, "_call_output"):
			r.outputs = append(r.outputs, output{id: p.CallID, text: text(p.Output), at: at})
		case strings.HasSuffix(p.Type, "_call"):
			// A call of a built-in kind (tool_search_call, local_shell_call):
			// kept under that name, so replay stops at any it does not know.
			r.order = append(r.order, &call{id: p.CallID, name: strings.TrimSuffix(p.Type, "_call"), args: compact(l.Payload), at: at})
		}
		return nil
	})
	return r, err
}

func parseItem(raw json.RawMessage) (*item, error) {
	var it struct {
		Type     string                 `json:"type"`
		ID       string                 `json:"id"`
		Command  []string               `json:"command"`
		Cwd      string                 `json:"cwd"`
		Exit     *int                   `json:"exit_code"`
		Status   string                 `json:"status"`
		Changes  map[string]PatchChange `json:"changes"`
		Duration *struct {
			Secs  int64 `json:"secs"`
			Nanos int64 `json:"nanos"`
		} `json:"duration"`
	}
	// The fields of other item types may have other shapes, so the type is
	// read alone first.
	var kind struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &kind); err != nil {
		return nil, fmt.Errorf("item_completed: %w", err)
	}
	if kind.Type != "CommandExecution" && kind.Type != "FileChange" {
		return nil, nil
	}
	if err := json.Unmarshal(raw, &it); err != nil {
		return nil, fmt.Errorf("item_completed: %w", err)
	}
	out := &item{ID: it.ID, Type: it.Type, Command: it.Command, Cwd: it.Cwd, Exit: exit(it.Exit), Changes: it.Changes, Status: it.Status}
	if d := it.Duration; d != nil && d.Secs >= 0 && d.Secs < 1e9 && d.Nanos >= 0 {
		out.Millis = d.Secs*1000 + d.Nanos/1e6
	}
	return out, nil
}

// text is a JSON string's value, the joined text of a list of text parts, or
// else the JSON as it stands.
func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return compact(raw)
}

func compact(in json.RawMessage) string {
	var buf bytes.Buffer
	if json.Compact(&buf, in) != nil {
		return string(in)
	}
	return buf.String()
}

func encode(v any) string {
	var buf bytes.Buffer
	e := json.NewEncoder(&buf)
	e.SetEscapeHTML(false)
	if e.Encode(v) != nil {
		return "{}" // unreachable: strings and maps of strings
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

type execArgs struct {
	Cmd     *string `json:"cmd"`
	TTY     bool    `json:"tty"`
	Chars   string  `json:"chars"`
	present bool
}

func args(c *call) execArgs {
	var a execArgs
	a.present = json.Unmarshal([]byte(c.args), &a) == nil
	return a
}

// effectful reports whether a call can change files.
func effectful(c *call) bool {
	switch c.name {
	case ToolShell, ToolPatch, ToolCode, "local_shell":
		return true
	case "write_stdin":
		a := args(c)
		return !a.present || a.Chars != ""
	}
	return false
}

// Parsed is one turn's records and what its stream said.
type Parsed struct {
	Session Session
	Records []probe.Record
}

// Parse builds one turn's records from its stream and the lines the turn
// added to the session file. base supplies the run, task, tier, turn, the
// model and the CLI version; Parse fills Kind, Command, Dir, Step, Exit,
// DurationMS and NoReplay.
//
// Every call in the session file becomes a record, in the order the calls
// were made, with what the CLI says it ran for it; a command or patch run by
// a code-mode script, which has no call of its own, follows in the order it
// ended. A command or patch that only the stream shows is added at the end,
// without a directory or a diff, so replay stops there. The CLI's model id is
// left empty: neither output says which model answered.
//
// On a bad line the records built from what came before it are returned with
// the error.
func Parse(stream, session io.Reader, base probe.Record) (Parsed, error) {
	s, serr := ParseStream(stream)
	r, rerr := parseRollout(session)
	t := Parsed{Session: s}
	t.Records = build(s, r, base)
	return t, errors.Join(serr, rerr)
}

func build(s Session, r rollout, base probe.Record) []probe.Record {
	// Give each output and each item to the oldest call of its id that has
	// none, so a repeated id cannot move a result onto a later call.
	calls := map[string][]*call{}
	var all []*call
	for _, e := range r.order {
		if c, ok := e.(*call); ok {
			all = append(all, c)
			if c.id != "" {
				calls[c.id] = append(calls[c.id], c)
			}
		}
	}
	for _, o := range r.outputs {
		for _, c := range calls[o.id] {
			if c.done == 0 && o.at > c.at {
				c.output, c.done = o.text, o.at
				break
			}
		}
	}
	for _, e := range r.order {
		if it, ok := e.(*item); ok {
			for _, c := range calls[it.ID] {
				if c.item == nil {
					c.item, it.used = it, true
					break
				}
			}
		}
	}

	// Calls that could change files and were in progress together.
	overlapped := map[*call]bool{}
	var open []*call
	for _, c := range all {
		if !effectful(c) {
			continue
		}
		open = slices.DeleteFunc(open, func(o *call) bool { return o.done != 0 && o.done < c.at })
		if len(open) > 0 {
			overlapped[c] = true
			for _, o := range open {
				overlapped[o] = true
			}
		}
		open = append(open, c)
	}

	var out []built
	code := false
	for _, e := range r.order {
		switch v := e.(type) {
		case *call:
			b := built{rec: fromCall(base, v), ran: v.item}
			if overlapped[v] {
				b.rec.NoReplay = noReplayOverlap
			}
			code = code || b.rec.Kind == ToolCode
			out = append(out, b)
		case *item:
			if !v.used {
				out = append(out, built{rec: fromItem(base, v, ""), ran: v})
			}
		}
	}

	out, missing := reconcile(out, s.Items, base)

	// The stream shows commands in progress together that the calls do not
	// explain (a code-mode script's, or a call that outlived its output), so
	// no step of the turn that changes files can be placed. The same holds
	// when the session file left one out: the steps before it would be
	// replayed as if it had not run.
	why := ""
	switch {
	case missing:
		why = noReplayMissing
	case s.Concurrent && (code || !slices.ContainsFunc(out, func(b built) bool {
		return b.rec.NoReplay == noReplayOverlap || b.rec.NoReplay == noReplayOutlived
	})):
		why = noReplayOverlap
	}
	recs := make([]probe.Record, len(out))
	for i, b := range out {
		recs[i] = b.rec
		recs[i].Step = i
		switch b.rec.Kind {
		case probe.KindBash, ToolPatch, ToolCode, ToolShell:
			if why != "" {
				recs[i].NoReplay = why
			}
		}
	}
	return recs
}

// built is a record with what the CLI says it ran for it, if anything.
type built struct {
	rec probe.Record
	ran *item
}

func fromCall(base probe.Record, c *call) probe.Record {
	a := args(c)
	var rec probe.Record
	switch {
	case c.item != nil:
		rec = fromItem(base, c.item, c.args)
	case strings.HasPrefix(c.output, "unsupported call: ") || strings.HasPrefix(c.output, "failed to parse function arguments: "):
		rec = base
		rec.Kind, rec.Command = NotRun+c.name, c.args
		return rec
	case c.name == ToolShell && !c.custom && a.present && a.Cmd != nil:
		rec = base
		rec.Kind, rec.Command = probe.KindBash, *a.Cmd
		// A patch the CLI intercepts is answered without a process: an output
		// with neither line, and no item, is one it refused.
		if strings.Contains(*a.Cmd, ToolPatch) && strings.Contains(c.output, "apply_patch verification failed") &&
			!strings.Contains(c.output, "Process running with session ID") && !strings.Contains(c.output, "Process exited with code") {
			rec.Kind, rec.Command = ToolPatch, encode(PatchCall{Patch: *a.Cmd, Status: PatchRejected})
		}
	case c.name == ToolPatch:
		status := PatchUnknown
		if strings.HasPrefix(c.output, "apply_patch verification failed") {
			status = PatchRejected
		}
		rec = base
		rec.Kind, rec.Command = ToolPatch, encode(PatchCall{Patch: c.args, Status: status})
	case c.name == ToolCode && c.custom:
		rec = base
		rec.Kind, rec.Command = ToolCode, encode(map[string]string{"input": c.args})
	default:
		rec = base
		rec.Kind, rec.Command = c.name, c.args
		if c.custom {
			rec.Command = encode(map[string]string{"input": c.args})
		}
		// A name this driver gives a meaning to, on a call it did not match
		// above, must not be read as that.
		if c.name == probe.KindBash || c.name == ToolCode {
			rec.Kind = "call:" + c.name
		}
	}
	if c.name == ToolShell {
		switch {
		case strings.Contains(c.output, "Process running with session ID"):
			rec.NoReplay = noReplayOutlived
		case a.TTY:
			rec.NoReplay = noReplayTerminal
		}
	}
	return rec
}

// fromItem is the record of what the CLI says it ran. request is the call's
// arguments, "" for an item with no call.
func fromItem(base probe.Record, it *item, request string) probe.Record {
	rec := base
	if it.Type == "FileChange" {
		p := PatchCall{Status: it.Status, Changes: it.Changes}
		var a execArgs
		switch {
		case json.Unmarshal([]byte(request), &a) == nil && a.Cmd != nil:
			p.Patch = *a.Cmd // intercepted from a shell call
		default:
			p.Patch = request
		}
		rec.Kind, rec.Command = ToolPatch, encode(p)
		return rec
	}
	rec.Exit, rec.DurationMS = it.Exit, it.Millis
	if len(it.Command) != 3 || !bash(it.Command[0], it.Command[1]) {
		rec.Kind, rec.Command = ToolShell, encode(map[string][]string{"argv": it.Command})
		return rec
	}
	rec.Kind, rec.Command = probe.KindBash, it.Command[2]
	if u, err := url.Parse(it.Cwd); err == nil && u.Scheme == "file" && u.Host == "" && filepath.IsAbs(u.Path) {
		dir := filepath.Clean(u.Path)
		rec.Dir = &dir
	}
	return rec
}

// bash reports whether shell and flag are the system bash running one string.
// A shell of the same name elsewhere is a file the agent could have written.
func bash(shell, flag string) bool {
	return (shell == "/bin/bash" || shell == "/usr/bin/bash") && (flag == "-c" || flag == "-lc")
}

// reconcile checks the records against the stream. The session file is a
// file in a folder the agent's commands can write; the stream is the CLI's
// standard output, which they can add to (through /proc) but not take back.
// A record of something the CLI says it ran must be in the stream too, a
// record of a call with no report takes the stream's exit status, and a
// command or patch no record accounts for is appended, with missing true.
func reconcile(recs []built, items []StreamItem, base probe.Record) (out []built, missing bool) {
	taken := make([]bool, len(recs))
	match := func(it StreamItem) bool {
		words, ok := shellWords(it.Command)
		if !it.IsPatch && (!ok || len(words) != 3) {
			return false
		}
		// First a record with the same status, so that two runs of one
		// command keep their own.
		for _, same := range []bool{true, false} {
			for i := range recs {
				r := &recs[i]
				switch {
				case taken[i]:
					continue
				case it.IsPatch:
					if r.ran == nil || r.ran.Type != "FileChange" || !slices.Equal(paths(r.ran.Changes), it.Paths) {
						continue
					}
				case r.ran != nil:
					if r.ran.Type != "CommandExecution" || !slices.Equal(r.ran.Command, words) || same && !sameExit(r.rec.Exit, exit(it.Exit)) {
						continue
					}
				default:
					if r.rec.Kind != probe.KindBash || r.rec.Command != words[2] {
						continue
					}
					r.rec.Exit = exit(it.Exit)
				}
				taken[i] = true
				return true
			}
		}
		return false
	}
	var extra []built
	for _, it := range items {
		if match(it) {
			continue
		}
		rec := base
		words, ok := shellWords(it.Command)
		switch {
		case it.IsPatch:
			p := PatchCall{Status: PatchUnknown, Changes: map[string]PatchChange{}}
			for _, path := range it.Paths {
				p.Changes[path] = PatchChange{}
			}
			rec.Kind, rec.Command = ToolPatch, encode(p)
		case ok && len(words) == 3 && bash(words[0], words[1]):
			rec.Kind, rec.Command, rec.Exit = probe.KindBash, words[2], exit(it.Exit)
		default:
			rec.Kind, rec.Command = ToolShell, encode(map[string]string{"line": it.Command})
		}
		extra = append(extra, built{rec: rec})
	}
	for i := range recs {
		if recs[i].ran != nil && !taken[i] {
			recs[i].rec.NoReplay = noReplayUnseen
		}
	}
	return append(recs, extra...), len(extra) > 0
}

func paths(changes map[string]PatchChange) []string {
	out := make([]string, 0, len(changes))
	for p := range changes {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// exit is a status as a record holds it: nil for none, and for -1, the CLI's
// status for a command it did not see exit.
func exit(e *int) *int {
	if e == nil || *e < 0 {
		return nil
	}
	v := *e
	return &v
}

func sameExit(a, b *int) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// shellWords undoes the POSIX quoting the stream joins an argument list with.
// It reports false for anything it cannot have produced: an unfinished quote
// or escape.
func shellWords(s string) ([]string, bool) {
	var words []string
	var w strings.Builder
	in := false // inside a word
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case ' ', '\t', '\n':
			if in {
				words = append(words, w.String())
				w.Reset()
				in = false
			}
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return nil, false
			}
			w.WriteString(s[i+1 : i+1+j])
			i += j + 1
			in = true
		case '"':
			in = true
			for i++; ; i++ {
				if i >= len(s) {
					return nil, false
				}
				if s[i] == '"' {
					break
				}
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("$`\"\\\n", s[i+1]) >= 0 {
					i++
					if s[i] == '\n' {
						continue
					}
				}
				w.WriteByte(s[i])
			}
		case '\\':
			if i+1 >= len(s) {
				return nil, false
			}
			i++
			if s[i] != '\n' {
				w.WriteByte(s[i])
				in = true
			}
		default:
			w.WriteByte(c)
			in = true
		}
	}
	if in {
		words = append(words, w.String())
	}
	return words, true
}
