// Package loopevent is the typed seam between the task loop and an interface
// that wants to present its progress itself.
//
// The loop used to narrate everything as text on one io.Writer, so a command,
// its output, the answer, and a warning arrived as the same undifferentiated
// stream and an interface could only tell them apart by scraping line prefixes
// (retrospective.md, 2026-10-23). A writer that also implements Emitter receives the
// same information as events instead, and the loop then writes none of it as
// text. Writers that do not implement Emitter get the unchanged text, which is
// what keeps CLI and REPL output identical.
package loopevent

import "time"

// Kind says what an Event is.
type Kind int

const (
	// Command: the model chose a command; Step, Command, Tokens and Latency are set.
	// It is announced before the command is checked or run.
	Command Kind = iota
	// Result: what the last Command did; Stdout, Stderr, ExitCode, TimedOut, NotRun.
	Result
	// Answer: the plain-language reply to the task; Text. Source is SourceChat
	// when the chat character gave it, which no command stands behind.
	Answer
	// Notice: something the person should read now; Text.
	Notice
	// Problem: something went wrong; Text says what in plain words, Detail says why.
	Problem
	// Note: bookkeeping only worth showing when the person asks for details; Text.
	Note
	// Approval: a command is about to ask for confirmation; Command, and Text
	// carrying the reason and any warning.
	Approval
	// AnswerPart: the next piece of the Answer as the model writes it; Text.
	// Zero or more come before the Answer, which still carries the whole reply
	// and is the only one to score, log or keep. Parts with no Answer after
	// them belong to a reply that failed part way, and are to be discarded:
	// they were never a reply.
	AnswerPart
	// Open: the task asked for something to be opened, and it was started; it is
	// the task's last event. Command is the target as the model named it, and
	// Text says in plain words what opened ("Opened Mousepad."). Nothing was run
	// as a command, so no Result follows.
	Open
)

// Event is one thing the loop wants the interface to know.
type Event struct {
	Kind    Kind
	Step    int
	Command string
	Text    string
	Detail  string

	Stdout   string
	Stderr   string
	ExitCode int
	TimedOut bool
	// NotRun marks a Result for a command that was refused before it ran.
	NotRun bool

	Tokens  int
	Latency time.Duration

	// Source says where an Answer came from: empty for a reply grounded in
	// what ran, SourceChat for the chat character's (D31, revised).
	Source string
}

// SourceChat marks an Answer the chat character gave. Its wire value in
// `synapse run --json` is part of the CLI's contract.
const SourceChat = "chat"

// Emitter is implemented by a writer whose owner wants events.
type Emitter interface {
	Emit(Event)
}

// kindNames are the stable wire names of each Kind, used by `synapse run
// --json`. They are part of the CLI's contract: renaming one, or reordering
// the constants above, must not change what a consumer reads.
var kindNames = map[Kind]string{
	Command:    "command",
	Result:     "result",
	Answer:     "answer",
	Notice:     "notice",
	Problem:    "problem",
	Note:       "note",
	Approval:   "approval",
	AnswerPart: "answer_part",
	Open:       "open",
}

// String returns the Kind's wire name, or "unknown" for a value with none.
func (k Kind) String() string {
	if n, ok := kindNames[k]; ok {
		return n
	}
	return "unknown"
}
