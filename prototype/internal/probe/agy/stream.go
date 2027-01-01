package agy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

// ShellTool is the CLI's shell tool. Its calls are recorded as Kind "bash".
const ShellTool = "run_command"

// Step is one tool call as the stream shows it. The stream cuts long values
// and leaves out most arguments, so records are built from the transcript and
// this is what they are checked against (buildRecords).
type Step struct {
	Conversation string
	Index        int
	Name         string
	Params       json.RawMessage
	DurationMS   int64
}

// Session is everything ParseStream reads from one turn's stream.
type Session struct {
	ConversationID string // from the init event, which every turn has
	Started        bool   // an init event was seen
	Answered       bool   // the model replied: a reply or a tool call
	Errored        bool   // the CLI showed a failed model request (an error_message step)
	Finished       bool   // a result event was seen
	Status         string // the result's status, "SUCCESS" or "ERROR"
	Error          string // the result's error text
	Denied         int    // actions the CLI refused (result.denied_actions)
	Steps          []Step
	Subagents      []string // conversation ids of the subagents announced, in order
	// Dirs holds, for the conversations the stream names it for, the folder
	// their shell commands start in: the init event's cwd, and a subagent's
	// one workspace (NOTES.md, "What replay relies on").
	Dirs map[string]string
}

// event is the subset of a stream line this package reads. Unknown fields and
// unknown events are ignored.
type event struct {
	Event          string `json:"event"`
	ConversationID string `json:"conversation_id"`
	Init           *struct {
		Cwd string `json:"cwd"`
	} `json:"init"`
	StepUpdate *struct {
		ConversationID  string  `json:"conversation_id"`
		StepIndex       *int    `json:"step_index"`
		StepType        string  `json:"step_type"`
		ToolName        string  `json:"tool_name"`
		DurationSeconds float64 `json:"duration_seconds"`
		ToolInfo        *struct {
			Parameters json.RawMessage `json:"parameters"`
		} `json:"tool_info"`
		SubagentInfo *struct {
			Subagents []struct {
				ConversationID string   `json:"conversation_id"`
				WorkspaceURIs  []string `json:"workspace_uris"`
			} `json:"subagents"`
		} `json:"subagent_info"`
	} `json:"step_update"`
	Result *struct {
		ConversationID string            `json:"conversation_id"`
		Status         string            `json:"status"`
		Error          string            `json:"error"`
		DeniedActions  []json.RawMessage `json:"denied_actions"`
	} `json:"result"`
}

// ParseStream reads one turn's stream-json. A line that is not a JSON object
// in valid UTF-8 is an error, as is a tool step without a name or an index
// and a second result event: a truncated or corrupted stream must be noticed,
// not silently shortened. What was read before the bad line is returned with
// the error.
func ParseStream(stream io.Reader) (Session, error) {
	var s Session
	at := map[stepKey]int{} // index into s.Steps
	r := bufio.NewReader(stream)
	for line := 1; ; line++ {
		raw, rerr := r.ReadBytes('\n')
		if t := bytes.TrimSpace(raw); len(t) > 0 {
			if perr := s.consume(t, at); perr != nil {
				return s, fmt.Errorf("stream line %d: %w", line, perr)
			}
		}
		if errors.Is(rerr, io.EOF) {
			return s, nil
		}
		if rerr != nil {
			return s, rerr
		}
	}
}

type stepKey struct {
	conversation string
	index        int
}

func (s *Session) consume(raw []byte, at map[stepKey]int) error {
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
	switch ev.Event {
	case "init":
		s.Started, s.ConversationID = true, ev.ConversationID
		if ev.Init != nil {
			s.startsIn(ev.ConversationID, ev.Init.Cwd)
		}
	case "step_update":
		u := ev.StepUpdate
		if u == nil {
			return errors.New("step_update without its body")
		}
		tool := u.StepType == "tool" || u.StepType == "subagent" || u.ToolName != ""
		switch {
		case u.StepType == "error_message":
			s.Errored = true
		case tool || u.StepType == "agent_response":
			s.Answered = true
		}
		if u.SubagentInfo != nil {
			for _, a := range u.SubagentInfo.Subagents {
				if a.ConversationID != "" && !slices.Contains(s.Subagents, a.ConversationID) {
					s.Subagents = append(s.Subagents, a.ConversationID)
				}
				if len(a.WorkspaceURIs) == 1 {
					u, err := url.Parse(a.WorkspaceURIs[0])
					if err == nil && u.Scheme == "file" && u.Host == "" {
						s.startsIn(a.ConversationID, u.Path)
					}
				}
			}
		}
		if !tool {
			return nil
		}
		if u.ToolName == "" || u.StepIndex == nil {
			return errors.New("a tool step without its tool_name or step_index")
		}
		k := stepKey{u.ConversationID, *u.StepIndex}
		i, seen := at[k]
		if !seen {
			i = len(s.Steps)
			at[k] = i
			s.Steps = append(s.Steps, Step{Conversation: k.conversation, Index: k.index, Name: u.ToolName})
		}
		st := &s.Steps[i]
		if u.ToolInfo != nil && len(u.ToolInfo.Parameters) > 0 {
			st.Params = u.ToolInfo.Parameters
		}
		if d := u.DurationSeconds * 1000; d > 0 && d < 1e12 {
			st.DurationMS = int64(d)
		}
	case "result":
		if s.Finished {
			return errors.New("a second result event")
		}
		if ev.Result == nil {
			return errors.New("result without its body")
		}
		s.Finished = true
		s.Status, s.Error, s.Denied = ev.Result.Status, ev.Result.Error, len(ev.Result.DeniedActions)
	}
	return nil
}

// startsIn records the folder a conversation's commands start in, when both
// are named and the folder is a full path.
func (s *Session) startsIn(conversation, dir string) {
	if conversation == "" || !path.IsAbs(dir) {
		return
	}
	if s.Dirs == nil {
		s.Dirs = map[string]string{}
	}
	s.Dirs[conversation] = dir
}

// Sanitize is stream without what a reply sends in pieces. Redaction replaces
// the credential's exact value, and a model that writes the value into its
// reply sends it in chunks, one text_delta each, which would reach disk
// unredacted. So every *_delta field of a step is removed; the whole reply is
// in the result event and in the transcript. Lines without one are kept byte
// for byte, and a line that cannot be read but holds one is dropped.
func Sanitize(stream []byte) []byte {
	out := make([]byte, 0, len(stream))
	for len(stream) > 0 {
		n := bytes.IndexByte(stream, '\n') + 1
		if n == 0 {
			n = len(stream)
		}
		out = append(out, sanitizeLine(stream[:n])...)
		stream = stream[n:]
	}
	return out
}

func sanitizeLine(line []byte) []byte {
	if !bytes.Contains(line, []byte(`_delta`)) {
		return line
	}
	var ev, step map[string]json.RawMessage
	if json.Unmarshal(bytes.TrimSpace(line), &ev) != nil {
		return nil
	}
	if ev["step_update"] == nil {
		return line // the words are inside a value, such as a tool's output
	}
	if json.Unmarshal(ev["step_update"], &step) != nil {
		return nil
	}
	n := len(step)
	for k := range step {
		if strings.HasSuffix(k, "_delta") {
			delete(step, k)
		}
	}
	if len(step) == n {
		return line
	}
	b, err := json.Marshal(step)
	if err != nil {
		return nil
	}
	ev["step_update"] = b
	if b, err = json.Marshal(ev); err != nil {
		return nil
	}
	return append(b, '\n')
}
