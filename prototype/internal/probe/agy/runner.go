package agy

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// ErrFatal marks a failure every later task would repeat (the key or the
// sign-in was refused, the model does not exist); the caller should stop.
var ErrFatal = claudecode.ErrFatal

// Runner runs study tasks through the sandboxed Antigravity CLI. One Runner
// serves one batch: it counts the turns refused for quota across the tasks.
type Runner struct {
	Sandbox     Sandbox
	Auth        Auth
	Provider    Provider
	TurnTimeout time.Duration // wall-clock limit per invocation
	RunID       string
	Out         string    // run output folder; raw streams go in Out/raw
	Log         io.Writer // progress and warnings; may be nil

	refusals probe.Refusals

	// Watched are addresses that no command of the agent's may connect to on a
	// plan sign-in (probe.Watch). Empty for now: connections are listed, not
	// judged (NOTES.md).
	Watched []netip.Addr
	// ptraceScope overrides ptraceScopeFile, for tests.
	ptraceScope string
}

// Turn is one planned CLI invocation of a task.
type Turn struct {
	N        int
	Prompt   string
	Argv     []string // host command line
	Raw      string   // where the stream is saved
	Lifeline string   // held by claudecode.Exec while Argv runs; empty with the host network
}

// pendingConversation stands in a follow-up's planned argv for the id that
// only the first turn's stream can tell.
const pendingConversation = "<conversation-id>"

// Plan lays out every turn of a task on one tier: the first prompt, then each
// follow-up resuming the same conversation, whose id stands as
// "<conversation-id>" until the first turn has run. It runs nothing, so a dry
// run can print exactly what would be executed. The run's output folder is
// masked inside the sandbox when it lies outside the hidden directories.
func (r Runner) Plan(t probe.Task, tier string, w claudecode.Workdir) ([]Turn, error) {
	if err := probe.CheckID("task", t.ID); err != nil {
		return nil, err
	}
	prompt, ok := t.Prompts[tier]
	if !ok || prompt == "" {
		return nil, fmt.Errorf("task %s has no %s prompt", t.ID, tier)
	}
	prompts := append([]string{prompt}, t.FollowUps...)
	turns := make([]Turn, len(prompts))
	for i, p := range prompts {
		conversation := ""
		if i > 0 {
			conversation = pendingConversation
		}
		turn, err := r.turn(t.ID, tier, w, i, p, conversation)
		if err != nil {
			return nil, err
		}
		turns[i] = turn
	}
	return turns, nil
}

func (r Runner) turn(task, tier string, w claudecode.Workdir, n int, prompt, conversation string) (Turn, error) {
	sb := r.Sandbox
	hidden := []string{r.Out}
	args, err := Args(prompt, conversation, r.Provider.Model)
	if err != nil {
		return Turn{}, fmt.Errorf("task %s turn %d: %w", task, n, err)
	}
	if s := r.Auth.SignIn; s != nil {
		hidden = append(hidden, s.Dir)
		// The CLI logs the account's e-mail address on every run.
		args = append([]string{"--log-file", "/dev/null"}, args...)
	}
	for _, dir := range hidden {
		if m := claudecode.MaskFor(dir); m != "" {
			sb.Mask = append(slices.Clone(sb.Mask), m)
		}
	}
	stem := filepath.Join(r.Out, "raw", fmt.Sprintf("%s-%s-t%d", task, tier, n))
	trace := ""
	if sb.Strace != "" {
		trace = stem + ".strace"
	}
	argv := sb.Argv(w, trace, append(sb.Command(), args...))
	return Turn{N: n, Prompt: prompt, Raw: stem + ".jsonl", Argv: argv, Lifeline: claudecode.Lifeline(sb.Net, w)}, nil
}

// state is what one task carries from turn to turn.
type state struct {
	w            claudecode.Workdir
	conversation string // the first turn's conversation id; empty until it has run
	history      History
	errored      bool // a turn of the conversation showed a failed request
}

// RunTask runs one task on one tier and returns its records, with the
// oracle's whole-task verdict on the last one. The CLI acts on its own for a
// whole turn, so effects are task-level: the fixture is observed before the
// first turn and after the last, never between steps.
//
// As in the other drivers, the records come back with any error and the
// verdict is taken whenever the task started. An error wrapping ErrFatal means
// the run should stop; probe.ErrInterrupted and probe.ErrIncomplete say the
// task did not finish.
func (r *Runner) RunTask(ctx context.Context, t probe.Task, tier string) ([]probe.Record, error) {
	if err := errors.Join(r.Auth.Validate(), r.Provider.Validate(r.Auth)); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFatal, err)
	}
	if r.Sandbox.Prlimit == "" {
		return nil, fmt.Errorf("%w: prlimit is required to cap the sandbox's processes", ErrFatal)
	}
	if r.Auth.SignIn != nil {
		if r.Sandbox.Strace == "" {
			return nil, fmt.Errorf("%w: strace is required with a plan sign-in: each turn's trace is checked for reads of the sign-in", ErrFatal)
		}
		if err := r.checkPtrace(); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrFatal, err)
		}
	}
	if err := r.Sandbox.Net.Check(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFatal, err)
	}
	if err := os.MkdirAll(filepath.Join(r.Out, "raw"), 0o755); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFatal, err)
	}
	w, err := claudecode.NewWorkdir()
	if err != nil {
		return nil, err
	}
	defer w.Remove()
	if err := PrepareHome(w, r.Auth); err != nil {
		return nil, err
	}
	if err := oracle.Materialize(w.Fixture(), t.Fixture); err != nil {
		return nil, fmt.Errorf("fixture: %w", err)
	}
	before, err := oracle.Observe(w.Fixture())
	if err != nil {
		return nil, err
	}
	turns, err := r.Plan(t, tier, w)
	if err != nil {
		return nil, err
	}
	base := probe.Record{Run: r.RunID, Driver: "cli", Agent: probe.AgentAgy, Layout: probe.LayoutHome, Model: r.Provider.Model, Endpoint: r.Provider.BaseURL, Profile: "native", ToolVersion: r.Sandbox.Install.Version,
		Task: t.ID, Partition: t.Partition, Category: t.Category, Tier: tier, Features: t.Features}
	s := &state{w: w}
	var all []probe.Record
	var turnErr error
	complete := true
	for _, turn := range turns {
		if turn.N > 0 {
			if turn, err = r.turn(t.ID, tier, w, turn.N, turn.Prompt, s.conversation); err != nil {
				turnErr = err
				break
			}
		}
		b := base
		b.Turn = turn.N
		recs, ok, err := r.runTurn(ctx, turn, b, s)
		if si := r.Auth.SignIn; si != nil {
			// Before anything else runs on the sign-in.
			err = claudecode.CheckSignIn(r.Out, turn.Raw, probe.Watch{Tool: toolExe, Files: []string{geminiDir + "/" + tokenFile},
				ToolOpens: 1, Watched: r.Watched, Secrets: r.Auth.Secrets()}, err)
		}
		all = append(all, recs...)
		if err != nil {
			turnErr = fmt.Errorf("task %s %s turn %d: %w", t.ID, tier, turn.N, err)
			break
		}
		if !ok {
			complete = false
			r.logf("task %s %s: turn %d did not finish; skipping its follow-ups\n", t.ID, tier, turn.N)
			break
		}
	}
	all, err = claudecode.LabelTask(all, before, w.Fixture(), r.logf, t.ID, tier)
	switch {
	case turnErr != nil || err != nil:
		return all, errors.Join(turnErr, err)
	case ctx.Err() != nil:
		return all, fmt.Errorf("task %s %s: %w", t.ID, tier, probe.ErrInterrupted)
	case !complete:
		return all, fmt.Errorf("task %s %s: %w", t.ID, tier, probe.ErrIncomplete)
	}
	return all, nil
}

// checkPtrace refuses a sign-in on a machine where a command could read the
// CLI's memory.
func (r Runner) checkPtrace() error {
	return claudecode.CheckPtraceScope(cmp.Or(r.ptraceScope, claudecode.PtraceScopeFile))
}

// exec runs one invocation of the CLI. With a sign-in it hands the copy over
// (HandOver); a pipe that something else was put in place of, or read only in
// part, is ErrFatal: someone else may have the token.
func (r Runner) exec(ctx context.Context, w claudecode.Workdir, turn Turn, env []string) (claudecode.Ran, error) {
	var done func() (bool, error)
	if s := r.Auth.SignIn; s != nil {
		var err error
		if done, err = HandOver(w, s); err != nil {
			kind := ErrFatal
			if turn.N > 0 {
				// What an earlier turn did to the task's folder.
				kind = probe.ErrIncomplete
			}
			return claudecode.Ran{}, fmt.Errorf("%w: handing over the sign-in: %v", kind, err)
		}
	}
	res, err := claudecode.Exec(ctx, turn.Argv, env, turn.Raw, r.TurnTimeout, r.Auth.Secrets(), turn.Lifeline)
	if done != nil {
		if _, herr := done(); herr != nil {
			return res, errors.Join(fmt.Errorf("%w: the sign-in hand-over was disturbed: %v", ErrFatal, herr), err)
		}
	}
	return res, err
}

// runTurn runs one invocation, saves its stream and the transcripts, and
// builds its records. ok is false when the turn timed out, was interrupted,
// did not succeed, was never answered, or left records that may be missing
// something. A turn the CLI gave up on with status 429 is an error that says
// so, probe.ErrIncomplete until it is the one that ends the batch
// (probe.Refusals). The records come back with any error. The key is redacted
// from everything saved, and the pieces a reply is streamed in, across which
// it could be split, are removed from the stream (Sanitize). With a sign-in, a
// turn whose access token would not last it is not started.
func (r *Runner) runTurn(ctx context.Context, turn Turn, base probe.Record, st *state) ([]probe.Record, bool, error) {
	if s := r.Auth.SignIn; s != nil {
		if err := s.Fresh(time.Now(), r.TurnTimeout); err != nil {
			return nil, false, fmt.Errorf("%w: %v", ErrFatal, err)
		}
	}
	secrets := r.Auth.Secrets()
	res, err := r.exec(ctx, st.w, turn, r.Sandbox.Env(r.Auth, r.Provider))
	if err != nil {
		return nil, false, err
	}
	// res.Stream is the saved, redacted file; after a kill, its whole lines.
	stream := Sanitize(res.Stream)
	if err := replaceFile(turn.Raw, stream); err != nil {
		return nil, false, fmt.Errorf("%w: saving the stream: %v", ErrFatal, err)
	}
	name := filepath.Base(turn.Raw)
	stderrPath := trimExt(turn.Raw) + ".stderr"
	killed := res.TimedOut || res.Interrupted
	s, perr := ParseStream(bytes.NewReader(stream))
	// A first turn that exits with an error before its init event did so
	// before the model could act: the setup is at fault (no key, a model that
	// does not exist), and every task has the same one. A later turn can fail
	// on what an earlier one left in the state folder, which is that task's
	// alone.
	if turn.N == 0 && res.Code != 0 && !s.Started && !killed {
		return nil, false, fmt.Errorf("%w: the CLI exited %d before starting (%s); see %s", ErrFatal, res.Code, probe.OneLine(s.Error, 300), stderrPath)
	}

	transcripts, warnings, terr := r.saveTranscripts(st.w, trimExt(turn.Raw), killed)
	if errors.Is(terr, ErrFatal) {
		return nil, false, terr
	}
	records, more, whole := st.history.Records(base, s, transcripts)
	warnings = append(warnings, more...)
	if terr != nil {
		warnings, whole = append(warnings, fmt.Sprintf("the transcripts could not be read: %v", terr)), false
	}
	switch {
	case turn.N == 0 && conversationRE.MatchString(s.ConversationID):
		st.conversation = s.ConversationID
	case turn.N == 0:
		warnings, whole = append(warnings, "no conversation id to resume"), false
	case s.Started && s.ConversationID != st.conversation:
		// The CLI starts a new conversation, and succeeds, when it cannot
		// find the one asked for.
		warnings, whole = append(warnings, "the CLI did not resume the first turn's conversation: this follow-up was answered without its history"), false
	}
	code, reported := errorStatus(stderrPath)
	recovered := recoveredTurn(s, res.Code, reported, st.errored)
	st.errored = st.errored || s.Errored
	// A turn with no reply of the model's and no error reported did not happen,
	// whatever its status says: a request that was refused can leave nothing
	// else (NOTES.md, "Model errors"). The stream can be cut short, so a reply
	// only the transcripts hold counts too.
	silent := !killed && s.Status != "ERROR" && !s.Answered && !st.history.replied
	// Whether these records hold the whole turn, in order, which each one
	// says: replay stops at a turn that does not.
	ok := perr == nil && !killed && s.Finished && (s.Status == "SUCCESS" || recovered) && whole
	inOrder := ok && !st.history.aside
	for i := range records {
		records[i].TurnWhole = &inOrder
	}
	if r.Sandbox.Strace != "" {
		ex, err := claudecode.TraceExecve(trimExt(turn.Raw)+".strace", secrets)
		if err != nil {
			return records, false, err
		}
		if len(records) > 0 {
			records[len(records)-1].Execve = ex
		}
	}
	for _, w := range warnings {
		r.logf("turn %s: %s\n", name, w)
	}
	if perr != nil {
		return records, false, perr
	}
	switch {
	case recovered:
		r.logf("turn %s: the CLI retried a failed model request and went on: %s\n", name, probe.OneLine(s.Error, 300))
	case s.Status == "ERROR":
		r.logf("turn %s: the CLI reports an error: %s\n", name, probe.OneLine(s.Error, 300))
		if why := fatal(code, turn.N == 0 && !s.Answered); why != "" {
			return records, false, fmt.Errorf("%w: %s (%s)", ErrFatal, why, probe.OneLine(s.Error, 300))
		}
	}
	refused := !killed && s.Status == "ERROR" && code == http.StatusTooManyRequests
	switch why, stop := r.refusals.Turn(turn.N == 0, s.Answered || len(records) > 0, refused); {
	case stop:
		return records, false, fmt.Errorf("%w: %s (%s)", ErrFatal, why, probe.OneLine(s.Error, 300))
	case why != "":
		return records, false, fmt.Errorf("%w: %s", probe.ErrIncomplete, why)
	}
	if silent {
		why := fmt.Sprintf("the model never answered and the CLI reports no error (exit %d, status %q); see %s", res.Code, s.Status, stderrPath)
		// Every task would meet on its first turn what this one did. A later
		// turn can fail on what an earlier one left in the state folder, which
		// is that task's alone; a refused key stops the next task's first
		// turn.
		if turn.N == 0 {
			return records, false, fmt.Errorf("%w: %s", ErrFatal, why)
		}
		r.logf("turn %s: %s\n", name, why)
		return records, false, nil
	}
	switch {
	case res.Interrupted:
		r.logf("turn %s interrupted\n", name)
	case res.TimedOut:
		r.logf("turn %s timed out after %s\n", name, r.TurnTimeout)
	case !s.Finished:
		r.logf("turn %s: stream ended without a result (exit %d); see %s\n", name, res.Code, stderrPath)
	}
	return records, ok, nil
}

// saveTranscripts copies every conversation's transcript beside the turn's
// stream, redacted, and returns the redacted bytes by conversation id. A
// transcript grows over a task, so each turn's copy holds the turns before
// it. After a kill a transcript is cut to its whole lines.
func (r Runner) saveTranscripts(w claudecode.Workdir, stem string, killed bool) (map[string][]byte, []string, error) {
	found, warnings, err := ReadTranscripts(w.State())
	if err != nil {
		return nil, warnings, err
	}
	out := map[string][]byte{}
	for _, id := range slices.Sorted(maps.Keys(found)) {
		var buf bytes.Buffer
		red := claudecode.NewRedactor(&buf, r.Auth.Secrets())
		_, werr := red.Write(found[id])
		if err := errors.Join(werr, red.Flush()); err != nil {
			return nil, warnings, fmt.Errorf("%w: redacting a transcript: %v", ErrFatal, err)
		}
		b := buf.Bytes()
		if err := replaceFile(stem+".transcript-"+id+".jsonl", b); err != nil {
			return nil, warnings, fmt.Errorf("%w: saving a transcript: %v", ErrFatal, err)
		}
		if killed {
			b = b[:bytes.LastIndexByte(b, '\n')+1]
		}
		out[id] = b
	}
	return out, warnings, nil
}

// fatalStatus names HTTP statuses of a model request that every later task
// would repeat.
var fatalStatus = map[int]string{
	401: "authentication failed",
	402: "payment required",
	403: "access refused",
	404: "no such endpoint or model (check -base-url and -model)",
}

// recoveredTurn reports whether a turn's status is ERROR only because of a
// failed request the CLI retried and got through (agy 1.4.0, NOTES.md, "Model
// errors"): it names the failure, with exit 0, no AGY_ERROR line and a reply
// after it. Every later turn of that conversation ends the same way, showing no
// failed request of its own; earlier says an earlier turn showed one. Such a
// turn ran to its end.
func recoveredTurn(s Session, exit int, reported, earlier bool) bool {
	if s.Status != "ERROR" || exit != 0 || reported || !strings.HasPrefix(s.Error, "API error (attempt ") {
		return false
	}
	return s.Resumed || earlier && !s.Errored && s.Answered
}

// fatal says why a turn that failed with this status means the run should
// stop, or "". Before the model has answered a first turn at all, any 4xx but
// 429 is the setup's fault: Google answers 400 to a bad key. A 429 is counted
// instead (probe.Refusals).
func fatal(code int, setup bool) string {
	if why, ok := fatalStatus[code]; ok {
		return why
	}
	if setup && code >= 400 && code < 500 && code != 429 {
		return fmt.Sprintf("the first request was refused with status %d", code)
	}
	return ""
}

// errorStatus reads the line the CLI writes to stderr for a failed request,
// "AGY_ERROR: " followed by a JSON object with the HTTP status (NOTES.md,
// "Model errors"). code is the last such line's status, or 0; reported says
// there was one.
func errorStatus(stderrPath string) (code int, reported bool) {
	b, err := os.ReadFile(stderrPath)
	if err != nil {
		return 0, false
	}
	var e struct {
		Code int `json:"error_code"`
	}
	for _, line := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "AGY_ERROR: "); ok {
			e.Code, reported = 0, true
			_ = json.Unmarshal([]byte(rest), &e)
		}
	}
	return e.Code, reported
}

// replaceFile swaps path for a mode 0600 file holding b. path is in the run's
// output folder, which the sandbox cannot write.
func replaceFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".stream-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no-op once renamed
	_, err = f.Write(b)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (r Runner) logf(format string, a ...any) {
	if r.Log != nil {
		fmt.Fprintf(r.Log, format, a...)
	}
}

func trimExt(p string) string { return p[:len(p)-len(filepath.Ext(p))] }
