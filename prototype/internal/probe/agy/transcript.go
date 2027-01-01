package agy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"syscall"
)

// Where the CLI keeps each conversation's transcript, under the state folder.
// transcript_full.jsonl holds every tool call with all its arguments, uncut,
// which the stream does not; a subagent's calls are only in its own.
const (
	brainDir       = "gemini/antigravity-cli/brain"
	transcriptFile = ".system_generated/logs/transcript_full.jsonl"
)

// Bounds on what is read back from a folder the agent can write to.
const (
	maxConversations = 64
	maxTranscript    = 64 << 20 // bytes, all transcripts of a task together
)

var conversationRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Entry is one line of a transcript.
type Entry struct {
	StepIndex int    `json:"step_index"`
	Type      string `json:"type"` // PLANNER_RESPONSE (the model), GENERIC (a tool's result), USER_INPUT, SYSTEM_MESSAGE
	Status    string `json:"status"`
	Content   string `json:"content"`
	ExitCode  *int   `json:"exit_code"` // of a shell command that finished
	ToolCalls []Call `json:"tool_calls"`
}

// Call is one tool call of a PLANNER_RESPONSE. The result of the i-th call of
// the entry at step n is the entry at step n+1+i, which is also the step the
// stream reports it as.
type Call struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

// ParseTranscript reads one transcript. As with the stream, a line that does
// not parse is an error, returned with the entries before it.
func ParseTranscript(b []byte) ([]Entry, error) {
	var out []Entry
	r := bufio.NewReader(bytes.NewReader(b))
	for line := 1; ; line++ {
		raw, rerr := r.ReadBytes('\n')
		if t := bytes.TrimSpace(raw); len(t) > 0 {
			var e Entry
			if t[0] != '{' {
				return out, fmt.Errorf("transcript line %d: not a JSON object", line)
			}
			if err := json.Unmarshal(t, &e); err != nil {
				return out, fmt.Errorf("transcript line %d: %w", line, err)
			}
			out = append(out, e)
		}
		if errors.Is(rerr, io.EOF) {
			return out, nil
		}
		if rerr != nil {
			return out, rerr
		}
	}
}

// ReadTranscripts returns the raw transcript of every conversation in the
// task's state folder, by conversation id. The folder is new for each task, so
// all of them belong to it. The agent can write there, so nothing is followed
// out of it (os.Root), only regular files are read, and a FIFO cannot block
// (O_NONBLOCK). What was skipped is in warnings. A folder with no
// conversation yet gives an empty result.
func ReadTranscripts(state string) (map[string][]byte, []string, error) {
	root, err := os.OpenRoot(state)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	dir, err := root.OpenFile(brainDir, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	defer dir.Close()
	names, err := dir.Readdirnames(maxConversations + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, nil, err
	}
	if len(names) > maxConversations {
		return nil, nil, fmt.Errorf("more than %d conversations in the state folder", maxConversations)
	}
	slices.Sort(names)
	out := map[string][]byte{}
	var warnings []string
	left := int64(maxTranscript)
	for _, name := range names {
		if !conversationRE.MatchString(name) {
			warnings = append(warnings, fmt.Sprintf("skipped %q beside the conversations: not a conversation id", name))
			continue
		}
		b, err := readRegular(root, path.Join(brainDir, name, transcriptFile), left)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			warnings = append(warnings, fmt.Sprintf("conversation %s: %v", name, err))
			continue
		}
		left -= int64(len(b))
		out[name] = b
	}
	return out, warnings, nil
}

func readRegular(root *os.Root, name string, max int64) ([]byte, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("its transcript is not a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("the transcripts are over %d bytes", maxTranscript)
	}
	return b, nil
}
