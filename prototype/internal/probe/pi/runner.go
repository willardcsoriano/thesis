package pi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// ErrFatal marks a failure that every later task would repeat (claudecode's).
var ErrFatal = claudecode.ErrFatal

// Runner runs tasks. There is no turn limit: Pi 1.12.0 has no flag or setting
// for one, so TurnTimeout alone bounds a turn (NOTES.md, "Differences from
// the other drivers").
type Runner struct {
	Sandbox     Sandbox
	Auth        Auth
	Provider    Provider
	TurnTimeout time.Duration // wall-clock limit per invocation
	RunID       string
	Out         string    // run output folder; raw streams go in Out/raw
	Log         io.Writer // progress and warnings; may be nil

	// refusals counts, across the task runs of one batch, the turns Pi gave
	// up on with status 429 (probe.Refusals).
	refusals probe.Refusals
}

// Turn is one planned CLI invocation of a task.
type Turn struct {
	N        int
	Prompt   string
	Argv     []string // host command line
	Raw      string   // where the stream is saved
	Lifeline string   // held by claudecode.Exec while Argv runs; empty with the host network
}

// Plan lays out every turn of a task on one tier: the first prompt, then each
// follow-up resuming the same session. It runs nothing, so a dry run can print
// exactly what would be executed. The run's output folder is masked inside the
// sandbox when it lies outside the hidden directories.
func (r Runner) Plan(t probe.Task, tier string, w claudecode.Workdir, sessionID string) ([]Turn, error) {
	if err := probe.CheckID("task", t.ID); err != nil {
		return nil, err
	}
	prompt, ok := t.Prompts[tier]
	if !ok || prompt == "" {
		return nil, fmt.Errorf("task %s has no %s prompt", t.ID, tier)
	}
	sb := r.Sandbox
	if m := claudecode.MaskFor(r.Out); m != "" {
		sb.Mask = append(slices.Clone(sb.Mask), m)
	}
	prompts := append([]string{prompt}, t.FollowUps...)
	turns := make([]Turn, len(prompts))
	for i, p := range prompts {
		args, err := Args(p, sessionID, r.Provider.Model)
		if err != nil {
			return nil, fmt.Errorf("task %s turn %d: %w", t.ID, i, err)
		}
		stem := filepath.Join(r.Out, "raw", fmt.Sprintf("%s-%s-t%d", t.ID, tier, i))
		trace := ""
		if sb.Strace != "" {
			trace = stem + ".strace"
		}
		inner := append(sb.Command(), args...)
		turns[i] = Turn{N: i, Prompt: p, Raw: stem + ".jsonl", Argv: sb.Argv(w, trace, inner), Lifeline: claudecode.Lifeline(sb.Net, w)}
	}
	return turns, nil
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
	if err := errors.Join(r.Auth.Validate(), r.Provider.Validate(r.Auth.Key)); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFatal, err)
	}
	if r.Sandbox.Prlimit == "" {
		return nil, fmt.Errorf("%w: prlimit is required to cap the sandbox's processes", ErrFatal)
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
	if err := PrepareHome(w, r.Provider); err != nil {
		return nil, err
	}
	if err := oracle.Materialize(w.Fixture(), t.Fixture); err != nil {
		return nil, fmt.Errorf("fixture: %w", err)
	}
	before, err := oracle.Observe(w.Fixture())
	if err != nil {
		return nil, err
	}
	sid, err := newUUID()
	if err != nil {
		return nil, err
	}
	turns, err := r.Plan(t, tier, w, sid)
	if err != nil {
		return nil, err
	}
	base := probe.Record{Run: r.RunID, Driver: "cli", Agent: probe.AgentPi, Layout: probe.LayoutHome, Model: r.Provider.Model, Endpoint: r.Provider.BaseURL, Upstream: r.Provider.Upstream, Profile: "native", ToolVersion: r.Sandbox.Install.Version,
		Task: t.ID, Partition: t.Partition, Category: t.Category, Tier: tier, Features: t.Features}
	var all []probe.Record
	var turnErr error
	complete := true
	for _, turn := range turns {
		b := base
		b.Turn = turn.N
		recs, ok, err := r.runTurn(ctx, turn, b)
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

// runTurn runs one invocation, saving its stream, and parses it. ok is false
// when the turn timed out, was interrupted, or did not finish (Session
// Finished). The records parsed come back with any error. The key is redacted
// from what is saved (claudecode.Exec), and the partial events, in which it
// could be split, are then dropped (DropPartial).
//
// A request the provider refused ends the run at once when the refusal is one
// every later task would meet (refusal). Any other 429 Pi gave up on fails the
// turn, and the third such turn in a row, with no model reply between them,
// ends the run (probe.Refusals): a spent quota is not always named as one, and
// a batch would otherwise go through its whole task list recording failures.
func (r *Runner) runTurn(ctx context.Context, turn Turn, base probe.Record) ([]probe.Record, bool, error) {
	secrets := r.Auth.Secrets()
	res, err := claudecode.Exec(ctx, turn.Argv, r.Sandbox.Env(r.Auth), turn.Raw, r.TurnTimeout, secrets, turn.Lifeline)
	if err != nil {
		return nil, false, err
	}
	// res.Stream is the saved, redacted file; after a kill, its whole lines.
	stream := DropPartial(res.Stream)
	if err := replaceFile(turn.Raw, stream); err != nil {
		return nil, false, fmt.Errorf("%w: saving the stream: %v", ErrFatal, err)
	}
	stderrPath := trimExt(turn.Raw) + ".stderr"
	killed := res.TimedOut || res.Interrupted
	s, perr := ParseSession(bytes.NewReader(stream), base)
	if r.Sandbox.Strace != "" {
		ex, err := claudecode.TraceExecve(trimExt(turn.Raw)+".strace", secrets)
		if err != nil {
			return s.Records, false, err
		}
		if len(s.Records) > 0 {
			s.Records[len(s.Records)-1].Execve = ex
		}
	}
	// A first turn that exits with an error before the agent loop starts did
	// so before the model could act: the setup is at fault, and every task has
	// the same one. A later turn can fail on what an earlier one left in the
	// state folder, which is that task's alone.
	refused := turn.N == 0 && res.Code != 0 && !s.Started && !killed
	if perr != nil {
		if refused {
			return s.Records, false, fmt.Errorf("%w: the CLI exited %d before starting; see %s", ErrFatal, res.Code, stderrPath)
		}
		return s.Records, false, perr
	}
	name := filepath.Base(turn.Raw)
	for _, w := range s.Warnings {
		r.logf("turn %s: %s\n", name, w)
	}
	if n := overlappedReplies(s.Records); n > 0 {
		r.logf("turn %s: the extension that runs a reply's calls one at a time did not take effect: %d reply(ies) calling bash, write or edit ran calls at the same time, and their order is not recorded\n", name, n)
	}
	if refused {
		return s.Records, false, fmt.Errorf("%w: the CLI exited %d before starting; see %s", ErrFatal, res.Code, stderrPath)
	}
	limited := false // the last request was refused with a 429 that is not known to be final
	if s.Error != "" {
		r.logf("turn %s: model request failed: %s\n", name, claudecode.OneLine(s.Error))
		var why string
		if why, limited = refusal(r.Provider.API, s.Error); why != "" && !s.Finished() {
			// The study reruns a task run that never started, once.
			if turn.N == 0 && !s.Output {
				why += "; the run never started (no model output)"
			} else {
				why += "; the run failed after it started"
			}
			return s.Records, false, fmt.Errorf("%w: %s (%s)", ErrFatal, why, claudecode.OneLine(s.Error))
		}
	}
	switch {
	case res.Interrupted:
		r.logf("turn %s interrupted\n", name)
	case res.TimedOut:
		r.logf("turn %s timed out after %s\n", name, r.TurnTimeout)
	case !s.Settled:
		r.logf("turn %s: stream ended before Pi settled (exit %d); see %s\n", name, res.Code, stderrPath)
	}
	// A 429 Pi gave up on: the turn ended on it, or its time ran out on it
	// with nothing from the model. A turn the operator stopped says nothing
	// either way.
	limited = limited && !res.Interrupted && !s.Finished() && (!res.TimedOut || !s.Output)
	switch why, stop := r.refusals.Turn(turn.N == 0, s.Output, limited); {
	case stop:
		return s.Records, false, fmt.Errorf("%w: %s (%s)", ErrFatal, why, claudecode.OneLine(s.Error))
	case why != "":
		return s.Records, false, fmt.Errorf("%w: %s", probe.ErrIncomplete, why)
	}
	return s.Records, !killed && s.Finished(), nil
}

// refusal reads Pi's text for a failed model request on the protocol api. why
// is a reason every later task would meet at once, or "". limited says the
// request was refused with status 429 for a reason that is not known to be
// final: a rate limit, or a quota the refusal does not name as spent.
func refusal(api, msg string) (why string, limited bool) {
	if api == GoogleAPI {
		return googleRefusal(msg)
	}
	if why = fatalError(msg); why != "" {
		return why, false
	}
	head, _, _ := strings.Cut(msg, ":")
	return "", head == "429"
}

// fatalStatus names HTTP statuses of a model request that every later task
// would repeat.
var fatalStatus = map[int]string{
	401: "authentication failed",
	402: "payment required",
	403: "access refused",
	404: "no such endpoint or model (check -base-url and -model)",
}

// spentType is the error type Kimi's API (Moonshot AI) gives under status 429
// when the account's balance or token quota is spent or the account is
// disabled (platform.kimi.ai/docs/api/errors, read 2027-01-02). Its other 429
// types, rate_limit_reached_error and engine_overloaded_error, pass with
// time, so they are counted and not final. DeepSeek answers a spent balance
// with status 402, which fatalStatus has.
const spentType = "exceeded_current_quota_error"

// fatalError says why Pi's error text means the run should stop, or "". The
// text is "<status>: <the provider's error object as JSON>" (observed at
// 1.12.0; NOTES.md, "Model errors"); anything else is left to the one task.
func fatalError(msg string) string {
	head, body, ok := strings.Cut(msg, ": ")
	status, err := strconv.Atoi(head)
	if !ok || err != nil {
		return ""
	}
	if why, ok := fatalStatus[status]; ok {
		return why
	}
	// The type is read where Pi puts the provider's error object, and inside
	// an "error" member for a body it passed on whole.
	var e struct {
		Type  string `json:"type"`
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	if status == 429 && json.Unmarshal([]byte(body), &e) == nil && (e.Type == spentType || e.Error.Type == spentType) {
		return "the provider reports no balance or quota"
	}
	return ""
}

// googleRefusal is refusal on the Google protocol (GoogleAPI). Pi's error text
// there is not "<status>: <body>": it is the
// Google SDK's, the error body as JSON, after "got status: <name>. " when the
// error arrived inside the stream (NOTES.md, "The native Google protocol"). A
// refused key is HTTP 400 there, so it is known by its reason. A 429 that names
// a daily quota is final. Any other 429 is limited: it names a per-minute
// quota or none, and is never guessed to be one or the other. By now Pi has
// made what retries it makes.
func googleRefusal(msg string) (why string, limited bool) {
	if rest, ok := strings.CutPrefix(msg, "got status: "); ok {
		_, msg, _ = strings.Cut(rest, ". ")
	}
	var body struct {
		Error struct {
			Code    int `json:"code"`
			Details []struct {
				Reason     string `json:"reason"`
				Violations []struct {
					QuotaID string `json:"quotaId"`
				} `json:"violations"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(msg), &body) != nil {
		return "", false
	}
	day := false
	for _, d := range body.Error.Details {
		if d.Reason == "API_KEY_INVALID" {
			return "the API key was refused", false
		}
		for _, v := range d.Violations {
			day = day || strings.Contains(v.QuotaID, "PerDay")
		}
	}
	switch {
	case body.Error.Code != 429:
		return fatalStatus[body.Error.Code], false
	case day:
		return "the daily quota is spent", false
	}
	return "", true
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

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
