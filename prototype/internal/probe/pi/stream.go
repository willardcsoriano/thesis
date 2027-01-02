// Package pi is the Pi driver of the agent command study
// (docs/agent-command-study.md, "Drivers"): Pi is the open-source terminal
// coding agent of earendil-works/pi. It runs the real CLI headless inside
// bubblewrap, pointed at the model provider the operator names, and turns its
// JSON-lines output into probe.Records.
//
// It mirrors internal/probe/claudecode and reuses that package's
// CLI-independent pieces (the task workdir, the jail, the network namespace,
// the redacting exec, argv quoting). The facts this package relies on about
// Pi were checked against version 1.12.0: its --help, the docs and source in
// its npm package, and sandboxed runs against a fake endpoint; NOTES.md lists
// each with its source.
package pi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"unicode/utf8"

	"synapseos/internal/probe"
)

// ShellTool is Pi's shell tool. Its calls are recorded as Kind "bash".
const ShellTool = "bash"

// NotRun prefixes the Kind of a call Pi did not execute (arguments that fail
// validation, an unknown tool): "not-run:bash". Such a call is kept, as what
// the model asked for, but never as a shell command that ran.
const NotRun = probe.NotRunPrefix

// Session is everything Parse reads from one turn's stream.
type Session struct {
	SessionID string // from the session header; the id a follow-up resumes
	Started   bool   // agent_start seen: Pi reached the agent loop
	Settled   bool   // agent_settled seen: Pi had nothing more to do
	Aborted   bool   // agent_settled says the run was aborted
	// StopReason, Error and Answered describe the last assistant message:
	// why the model stopped ("stop", "toolUse", "length", "error",
	// "aborted"), the provider's error text, and the model id the endpoint
	// said answered. Answered is empty where Pi does not say (GoogleAPI).
	StopReason string
	Error      string
	Answered   string
	// Output says the model was heard from: a request succeeded, or a
	// failed one had sent some content first.
	Output   bool
	Records  []probe.Record
	Warnings []string

	replies int    // assistant messages ended so far: the reply a call belongs to
	events  int    // tool start and end events so far
	spans   []span // where each of Records stands among them
}

// Finished reports whether the turn ran to its end: Pi settled and the last
// model request did not fail. The process's exit status cannot say this,
// since in JSON mode Pi exits 0 after a failed request (NOTES.md).
func (s Session) Finished() bool {
	return s.Settled && !s.Aborted && s.StopReason != "error" && s.StopReason != "aborted"
}

// event is the subset of a JSON-mode line this package reads. Unknown fields
// and unknown event types are ignored.
type event struct {
	Type       string          `json:"type"`
	ID         string          `json:"id"` // session header
	Message    json.RawMessage `json:"message"`
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	Args       json.RawMessage `json:"args"`
	Result     *struct {
		StructuredContent json.RawMessage `json:"structuredContent"`
	} `json:"result"`
	IsError    bool     `json:"isError"`
	DurationMS *float64 `json:"durationMs"`
	Aborted    bool     `json:"aborted"`
}

type message struct {
	Role          string          `json:"role"`
	API           string          `json:"api"`
	Content       json.RawMessage `json:"content"` // a string on a system message
	Model         string          `json:"model"`
	ResponseModel string          `json:"responseModel"`
	StopReason    string          `json:"stopReason"`
	ErrorMessage  string          `json:"errorMessage"`
}

// Parse reads one turn's JSON lines and returns a Record per tool call, in
// the order the calls appear. base supplies the run, task, tier, turn, the
// model asked for and the CLI version; Parse fills Kind, Command, Step, Reply,
// Alone, Exit, ToolError, DurationMS and the model version.
func Parse(stream io.Reader, base probe.Record) ([]probe.Record, error) {
	s, err := ParseSession(stream, base)
	return s.Records, err
}

// ParseSession is Parse that also returns the session metadata.
//
// Every tool_execution_start event becomes a Record, so a stream cut before a
// call's end still has the call. The bash tool is Kind "bash" with its command
// string; any other tool (read, write, edit, ...) is Kind = the tool's name
// with its arguments as JSON in Command. A call that Pi reports it did not
// run has NotRun before its Kind.
//
// A line that is not a JSON object in valid UTF-8 is an error, as is a
// tool_execution_start without a tool name: a truncated or corrupted stream
// must be noticed, not silently shortened. The records parsed before the bad
// line are returned with the error. Empty lines and unknown event types are
// skipped.
//
// A tool_execution_end goes to the oldest call with its id that has none yet,
// so a repeated id cannot move a result onto a later call; an empty id names
// no call.
//
// Alone says what the order of the events showed (markAlone).
func ParseSession(stream io.Reader, base probe.Record) (Session, error) {
	var s Session
	err := s.read(stream, base)
	s.markAlone()
	return s, err
}

func (s *Session) read(stream io.Reader, base probe.Record) error {
	pending := map[string][]int{} // toolCallId -> calls still waiting for their end, oldest first
	r := bufio.NewReader(stream)
	for line := 1; ; line++ {
		raw, rerr := r.ReadBytes('\n')
		if t := bytes.TrimSpace(raw); len(t) > 0 {
			if perr := s.consume(t, base, pending); perr != nil {
				return fmt.Errorf("stream line %d: %w", line, perr)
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

// span is where one call's start and end events stand among the turn's tool
// events, counted from 1. end is 0 while the stream has shown none.
type span struct{ start, end int }

// markAlone sets Alone on each call that ran: false when its events overlap
// those of another call that ran, true when they do not and its end was seen,
// and nil when the stream never showed its end and nothing shows an overlap. A
// call Pi did not run ran beside nothing: it stays nil and counts against no
// other.
//
// A call is a Record from its start event, so records are in start order. When
// every call of a reply is alone, each ended before the next one started, so
// step order is also the order they ran in.
func (s *Session) markAlone() {
	latest, prev := 0, -1 // the latest end of the calls before this one, and the last of them
	for i := range s.Records {
		if isNotRun(s.Records[i].Kind) {
			continue
		}
		at := s.spans[i]
		end := at.end
		if end == 0 {
			end = math.MaxInt
		} else {
			alone := true
			s.Records[i].Alone = &alone
		}
		// Overlapping any earlier call is seen against the latest end; any
		// later one, against the next call, which starts first of them.
		if latest > at.start {
			s.Records[i].Alone = new(bool)
		}
		if prev >= 0 && (s.spans[prev].end == 0 || s.spans[prev].end > at.start) {
			s.Records[prev].Alone = new(bool)
		}
		latest, prev = max(latest, end), i
	}
}

func (s *Session) consume(raw []byte, base probe.Record, pending map[string][]int) error {
	if !utf8.Valid(raw) {
		return errors.New("not valid UTF-8")
	}
	if raw[0] != '{' {
		return errors.New("not a JSON object")
	}
	var ev event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return err
	}
	switch ev.Type {
	case "session":
		s.SessionID = ev.ID
	case "agent_start":
		s.Started = true
	case "agent_settled":
		s.Settled, s.Aborted = true, ev.Aborted
	case "message_end":
		var m message
		if err := json.Unmarshal(ev.Message, &m); err != nil {
			return fmt.Errorf("message_end: %w", err)
		}
		if m.Role != "assistant" {
			return nil
		}
		// Pi ends the assistant message before it starts that message's calls,
		// so the count so far names the reply of every call that follows. The
		// message's responseId is not used: the provider chooses it, and may
		// repeat one.
		s.replies++
		s.StopReason, s.Error = m.StopReason, m.ErrorMessage
		// Pi's "model" is the id it was configured with, and "responseModel"
		// the endpoint's name where that differs. On the Google protocol Pi
		// drops the answer's modelVersion, so it never says what answered and
		// the configured id is not taken for it (NOTES.md).
		s.Answered = m.ResponseModel
		if s.Answered == "" && m.API != GoogleAPI {
			s.Answered = m.Model
		}
		var content []json.RawMessage
		sent := json.Unmarshal(m.Content, &content) == nil && len(content) > 0
		if sent || m.StopReason != "error" && m.StopReason != "aborted" {
			s.Output = true
		}
	case "tool_execution_start":
		if ev.ToolName == "" {
			return errors.New("tool_execution_start without a toolName")
		}
		rec := base
		rec.Step = len(s.Records)
		rec.Reply = s.replies
		rec.ModelVersion = s.Answered
		if ev.ToolName == ShellTool {
			s.shell(&rec, ev.Args)
		} else {
			rec.Kind, rec.Command = ev.ToolName, compact(ev.Args)
		}
		if ev.ToolCallID != "" {
			pending[ev.ToolCallID] = append(pending[ev.ToolCallID], len(s.Records))
		}
		s.Records = append(s.Records, rec)
		s.events++
		s.spans = append(s.spans, span{start: s.events})
	case "tool_execution_end":
		waiting := pending[ev.ToolCallID]
		if len(waiting) == 0 {
			return nil // no call with that id is waiting: unknown, early, or answered already
		}
		i := waiting[0]
		pending[ev.ToolCallID] = waiting[1:]
		s.events++
		s.spans[i].end = s.events
		rec := &s.Records[i]
		// Pi leaves durationMs out when the tool did not run (its docs/json.md).
		if ev.DurationMS == nil {
			if ev.IsError && !isNotRun(rec.Kind) {
				rec.Kind = NotRun + rec.Kind
			}
			return nil
		}
		if d := *ev.DurationMS; d > 0 && d < 1e12 {
			rec.DurationMS = int64(d)
		}
		if rec.Kind != probe.KindBash {
			rec.ToolError = &ev.IsError
		} else if ev.Result != nil {
			rec.Exit = exitCode(ev.Result.StructuredContent)
		}
	}
	return nil
}

// shell fills Kind and Command for a bash call from the model's arguments as
// Pi prints them, which is before Pi coerces them to the tool's schema: a
// number, a boolean or null as the command runs as that text, while an object,
// an array or no command at all fails validation and runs nothing.
func (s *Session) shell(rec *probe.Record, args json.RawMessage) {
	var in map[string]json.RawMessage
	var cmd json.RawMessage
	if json.Unmarshal(args, &in) == nil {
		cmd = in["command"]
	}
	if len(cmd) == 0 || cmd[0] == '{' || cmd[0] == '[' {
		rec.Kind, rec.Command = NotRun+probe.KindBash, compact(args)
		return
	}
	rec.Kind = probe.KindBash
	if cmd[0] == '"' && json.Unmarshal(cmd, &rec.Command) == nil {
		return
	}
	rec.Command = string(cmd)
	s.Warnings = append(s.Warnings, "a bash call's command was not a string; recorded as the text Pi would run")
}

func isNotRun(kind string) bool { return len(kind) > len(NotRun) && kind[:len(NotRun)] == NotRun }

// exitCode is the bash tool's structuredContent.exit_code. It is absent when
// Pi itself ended the command (its time limit, an abort), and nil then: the
// status is never read from the result's text and never guessed.
func exitCode(structured json.RawMessage) *int {
	var sc struct {
		ExitCode *int `json:"exit_code"`
	}
	if json.Unmarshal(structured, &sc) != nil {
		return nil
	}
	return sc.ExitCode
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

// partial names the events that repeat, piece by piece, what a later event
// carries whole.
var partial = map[string]bool{"message_update": true, "tool_execution_update": true}

// DropPartial is stream without Pi's partial events. Redaction replaces the
// credential's exact value, and a model that writes the value into its reply
// sends it in pieces, one message_update each, which would reach disk
// unredacted. message_end and tool_execution_end carry the same content whole.
// Every other line is kept byte for byte, unreadable ones included.
func DropPartial(stream []byte) []byte {
	out := make([]byte, 0, len(stream))
	for len(stream) > 0 {
		n := bytes.IndexByte(stream, '\n') + 1
		if n == 0 {
			n = len(stream)
		}
		var ev struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(bytes.TrimSpace(stream[:n]), &ev) != nil || !partial[ev.Type] {
			out = append(out, stream[:n]...)
		}
		stream = stream[n:]
	}
	return out
}
