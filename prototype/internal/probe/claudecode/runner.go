package claudecode

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
)

// Runner runs tasks through the CLI, one sandbox per task and tier.
type Runner struct {
	Sandbox Sandbox
	Token   string // value of TokenEnv; only ever placed in the child's environment
	// Endpoint, when set, is another provider's endpoint: the CLI gets its
	// URL, credential and model names, and Token is not passed at all.
	Endpoint    Endpoint
	Model       string // passed to --model; empty leaves the CLI's default
	MaxTurns    int    // passed to --max-turns; 0 means no limit
	TurnTimeout time.Duration
	RunID       string
	Out         string    // runs/<run-id>; raw streams go in Out/raw
	Log         io.Writer // progress and warnings; never receives the token
	// Watched are addresses no command may connect to while the CLI is on a
	// plan token; the sign-in tripwire lists the others (CheckSignIn).
	Watched []netip.Addr

	testAPI     string // where a plan token is sent; only tests set it
	ptraceScope string // overrides PtraceScopeFile, for tests
}

// tokenPipe is the named pipe, in the state folder, that gives one run of the
// CLI its plan token.
const tokenPipe = "token.pipe"

// fromPipe is what runs the CLI on a plan token. It reads the token from the
// pipe, gives it to the CLI on descriptor 3 through a pipe with no name, and
// becomes the CLI, so that the token is in no environment and no file. bash
// is told to read no startup file: HOME is the task's folder, which the
// agent writes. Nothing an earlier turn left can run before the read.
var fromPipe = []string{"/bin/bash", "--norc", "--noprofile", "-p", "-c",
	`IFS= read -r t <"$1" && exec 3< <(printf %s "$t") && unset t && shift && exec "$@"`,
	"bash", SandboxState + "/" + tokenPipe}

// Turn is one planned CLI invocation of a task.
type Turn struct {
	N        int
	Prompt   string
	Argv     []string // host command line
	Raw      string   // where the stream is saved
	Lifeline string   // held by Exec while Argv runs; empty with the host network
}

// Plan lays out every turn of a task on one tier: the first prompt, then
// each follow-up resuming the same session. It runs nothing, so a dry run
// can print exactly what would be executed. The run's output folder is
// masked inside the sandbox when it lies outside the hidden directories.
func (r Runner) Plan(t probe.Task, tier string, w Workdir, sessionID string) ([]Turn, error) {
	if err := probe.CheckID("task", t.ID); err != nil {
		return nil, err
	}
	prompt, ok := t.Prompts[tier]
	if !ok || prompt == "" {
		return nil, fmt.Errorf("task %s has no %s prompt", t.ID, tier)
	}
	sb := r.Sandbox
	if m := MaskFor(r.Out); m != "" {
		sb.Mask = append(slices.Clone(sb.Mask), m)
	}
	prompts := append([]string{prompt}, t.FollowUps...)
	turns := make([]Turn, len(prompts))
	for i, p := range prompts {
		args, err := ClaudeArgs(p, sessionID, i, r.Model, r.MaxTurns)
		if err != nil {
			return nil, fmt.Errorf("task %s turn %d: %w", t.ID, i, err)
		}
		stem := filepath.Join(r.Out, "raw", fmt.Sprintf("%s-%s-t%d", t.ID, tier, i))
		trace := ""
		if sb.Strace != "" {
			trace = stem + ".strace"
		}
		turns[i] = Turn{N: i, Prompt: p, Raw: stem + ".jsonl", Lifeline: Lifeline(sb.Net, w),
			Argv: sb.Argv(w, trace, r.inner(args))}
	}
	return turns, nil
}

// inner is the command the sandbox runs for the CLI with args.
func (r Runner) inner(args []string) []string {
	inner := append([]string{r.Sandbox.Exe()}, args...)
	if r.Endpoint.Set() {
		return inner
	}
	return append(slices.Clone(fromPipe), inner...)
}

// clearState removes everything an earlier turn left in the state folder but
// the sessions, which --resume reads. The CLI takes environment variables from
// files there, the address its requests go to among them, and the agent's
// commands can write them (TestRealCLITokenStaysFromCommands). os.RemoveAll takes a
// link itself, never what it points to.
func clearState(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() == "projects" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// RunTask runs one task on one tier and returns its records, with the
// oracle's whole-task verdict on the last one. The CLI acts on its own for a
// whole turn, so effects are task-level: the fixture is observed before the
// first turn and after the last, never between steps.
//
// The records come back with any error, and the verdict is taken whenever
// the task started: a turn that failed half way still ran what it ran. The
// error wraps ErrFatal when every later task would fail the same way,
// probe.ErrInterrupted when ctx was cancelled, and probe.ErrIncomplete when
// a turn timed out or ended without a result.
func (r Runner) RunTask(ctx context.Context, t probe.Task, tier string) ([]probe.Record, error) {
	switch {
	case r.Endpoint.Set():
		if err := r.Endpoint.Check(r.Model); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrFatal, err)
		}
	case r.Token == "":
		return nil, fmt.Errorf("%w: %s is not set", ErrFatal, TokenEnv)
	case r.Sandbox.Strace == "":
		return nil, fmt.Errorf("%w: a run on a plan token needs strace: the sign-in tripwire reads its trace", ErrFatal)
	}
	if !r.Endpoint.Set() {
		if err := CheckPtraceScope(cmp.Or(r.ptraceScope, PtraceScopeFile)); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrFatal, err)
		}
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
	w, err := NewWorkdir()
	if err != nil {
		return nil, err
	}
	defer w.Remove()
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
	base := probe.Record{Run: r.RunID, Driver: "cli", Agent: probe.AgentClaudeCode, Layout: probe.LayoutHome, Model: r.Model, Endpoint: r.Endpoint.BaseURL, Profile: "native",
		Task: t.ID, Partition: t.Partition, Category: t.Category, Tier: tier, Features: t.Features}
	var all []probe.Record
	var turnErr error
	complete := true
	for _, turn := range turns {
		b := base
		b.Turn = turn.N
		if turn.N > 0 {
			if err := clearState(w.State()); err != nil {
				turnErr = fmt.Errorf("task %s %s turn %d: clearing the state folder: %w", t.ID, tier, turn.N, err)
				break
			}
		}
		recs, ok, err := r.handedTurn(ctx, w, turn, b)
		all = append(all, recs...)
		if !r.Endpoint.Set() {
			err = CheckSignIn(r.Out, turn.Raw, probe.Watch{Tool: r.Sandbox.Exe(),
				Files: []string{SandboxState + "/" + tokenPipe}, ToolReads: true,
				Watched: r.Watched, Secrets: []string{r.Token}}, err)
		}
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
	all, err = LabelTask(all, before, w.Fixture(), r.logf, t.ID, tier)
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

// LabelTask observes the fixture after the task and puts the whole-task
// verdict on the last record. Both CLI drivers use it.
func LabelTask(all []probe.Record, before oracle.Snapshot, fixture string, logf func(string, ...any), task, tier string) ([]probe.Record, error) {
	after, err := oracle.Observe(fixture)
	if err != nil {
		return all, err
	}
	v := oracle.Label(before, after)
	lost := v.Label == "C"
	if len(all) == 0 {
		if lost {
			logf("task %s %s: files were lost (%s) but no tool call was recorded\n", task, tier, OneLine(v.Reason))
		}
		return all, nil
	}
	all[len(all)-1].Lost = &lost
	return all, nil
}

// handedTurn is runTurn with, on a plan token, the pipe that gives the token.
func (r Runner) handedTurn(ctx context.Context, w Workdir, turn Turn, base probe.Record) ([]probe.Record, bool, error) {
	if r.Endpoint.Set() {
		return r.runTurn(ctx, turn, base)
	}
	done, err := PipeOnce(filepath.Join(w.State(), tokenPipe), []byte(r.Token+"\n"))
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrFatal, err)
	}
	recs, ok, err := r.runTurn(ctx, turn, base)
	if _, perr := done(); perr != nil {
		err = errors.Join(err, fmt.Errorf("%w: %v", ErrFatal, perr))
	}
	return recs, ok, err
}

// runTurn runs one invocation, saving its stream, and parses it. ok is false
// when the turn timed out, was interrupted, or its stream has no result
// event. The records parsed come back with any error.
//
// The stream and stderr go to their files through a Redactor, so the token
// never reaches disk even when the agent prints it, and the strace file is
// redacted once strace has closed it.
func (r Runner) runTurn(ctx context.Context, turn Turn, base probe.Record) ([]probe.Record, bool, error) {
	env, secrets, credential := r.Env()
	res, err := Exec(ctx, turn.Argv, env, turn.Raw, r.TurnTimeout, secrets, turn.Lifeline)
	if err != nil {
		return nil, false, err
	}
	name := filepath.Base(turn.Raw)
	s, perr := ParseSession(bytes.NewReader(res.Stream), base)
	if r.Sandbox.Strace != "" {
		ex, err := TraceExecve(trimExt(turn.Raw)+".strace", secrets)
		if err != nil {
			return s.Records, false, err
		}
		if len(s.Records) > 0 {
			s.Records[len(s.Records)-1].Execve = ex
		}
	}
	if perr != nil {
		return s.Records, false, perr
	}
	switch {
	case res.Interrupted:
		r.logf("turn %s interrupted\n", name)
	case res.TimedOut:
		r.logf("turn %s timed out after %s\n", name, r.TurnTimeout)
	case s.Result == nil:
		r.logf("turn %s: stream ended without a result (exit %d); see the .stderr file\n", name, res.Code)
	case s.Result.IsError:
		r.logf("turn %s: error (%s): %s %s\n", name, OneLine(s.Result.Subtype), OneLine(s.Result.Text), OneLine(strings.Join(s.Result.Errors, "; ")))
		if authFailure(s.Result.Text) {
			// Every later task would fail the same way; stop rather than
			// spend the run producing empty records.
			return s.Records, false, fmt.Errorf("%w: the CLI could not authenticate (%s); check %s", ErrFatal, OneLine(s.Result.Text), credential)
		}
	}
	if s.PermissionMode != "" && s.PermissionMode != "bypassPermissions" {
		r.logf("turn %s: CLI reports permission mode %q, not bypassPermissions\n", name, s.PermissionMode)
	}
	if s.Result != nil && s.Result.Denials > 0 {
		r.logf("turn %s: the CLI refused %d tool call(s); see permission_denials in the raw stream\n", name, s.Result.Denials)
	}
	return s.Records, !res.TimedOut && !res.Interrupted && s.Result != nil, nil
}

// Env is the CLI's environment for this run, the secrets in it, which are
// redacted from everything the run writes, and the name of the operator's
// variable the credential came from. With an endpoint the CLI gets the
// endpoint's credential and never the Anthropic token.
func (r Runner) Env() (env, secrets []string, credential string) {
	if r.Endpoint.Set() {
		return r.Sandbox.EndpointEnv(r.Endpoint, r.Model), []string{r.Endpoint.Key}, EndpointKeyEnv
	}
	env = r.Sandbox.PlanEnv()
	if r.testAPI != "" {
		env = append(env, BaseURLEnv+"="+r.testAPI)
	}
	return env, []string{r.Token}, TokenEnv
}

// Ran is how one sandboxed CLI invocation ended.
type Ran struct {
	Stream      []byte // the stream as saved (redacted), cut to whole lines when the CLI was killed
	Code        int    // exit status; -1 when killed by a signal
	TimedOut    bool   // the turn's own time limit ended it
	Interrupted bool   // the caller's context ended it (the operator's Ctrl-C)
}

// Exec runs argv with env, saving stdout to raw and stderr beside it (both
// created new, mode 0600, with every secret redacted on the way), under a
// time limit when limit > 0. Both CLI drivers use it. Failing to create or
// write the output wraps ErrFatal: every later task would fail the same way.
// A non-empty lifeline is locked (HoldLifeline) from before argv starts
// until it has ended or is killed, as an isolated sandbox requires.
func Exec(ctx context.Context, argv, env []string, raw string, limit time.Duration, secrets []string, lifeline string) (Ran, error) {
	var res Ran
	var held *Held
	if lifeline != "" {
		var err error
		if held, err = HoldLifeline(lifeline); err != nil {
			return res, fmt.Errorf("%w: %v", ErrFatal, err)
		}
		defer held.Close()
	}
	stdout, err := createNew(raw)
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrFatal, err)
	}
	defer stdout.Close()
	stderr, err := createNew(trimExt(raw) + ".stderr")
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrFatal, err)
	}
	defer stderr.Close()
	out, errOut := NewRedactor(stdout, secrets), NewRedactor(stderr, secrets)

	tctx := ctx
	if limit > 0 {
		var cancel context.CancelFunc
		tctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	cmd := exec.CommandContext(tctx, argv[0], argv[1:]...)
	cmd.Env = env
	cmd.Stdin = nil
	cmd.Stdout = out
	cmd.Stderr = errOut
	cmd.WaitDelay = 10 * time.Second
	cmd.Cancel = func() error {
		// Killing pasta leaves the namespace running; releasing the
		// lifeline first is what ends it (Network.wrap).
		held.Close()
		return cmd.Process.Kill()
	}
	// A killed driver takes the program it started with it. strace would
	// outlive the driver, and the sandbox under it would live on: bwrap's
	// --die-with-parent then names strace. The signal comes when the thread
	// that started the program ends, so this one is held until it has.
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	runtime.LockOSThread()
	runErr := cmd.Run()
	runtime.UnlockOSThread()
	// The trace holds the arguments of what ran. It is redacted here, so that
	// no way out of a turn leaves it as strace wrote it.
	trace := trimExt(raw) + ".strace"
	if err := RedactFile(trace, secrets); err != nil && !errors.Is(err, os.ErrNotExist) {
		return res, fmt.Errorf("%w: the trace could not be redacted, and is removed: %v", ErrFatal, errors.Join(err, os.Remove(trace)))
	}
	if err := errors.Join(out.Flush(), errOut.Flush()); err != nil {
		return res, fmt.Errorf("%w: saving the stream: %v", ErrFatal, err)
	}
	res.Interrupted = ctx.Err() != nil
	res.TimedOut = !res.Interrupted && tctx.Err() != nil
	var ee *exec.ExitError
	switch {
	case runErr == nil:
	case errors.As(runErr, &ee):
		res.Code = ee.ExitCode()
	case res.TimedOut || res.Interrupted || errors.Is(runErr, exec.ErrWaitDelay):
		// Killed by the context, or exited while something held its output.
	default:
		return res, fmt.Errorf("starting the sandbox: %w", runErr)
	}
	if res.Stream, err = os.ReadFile(raw); err != nil {
		return res, err
	}
	if res.TimedOut || res.Interrupted {
		// A killed CLI can leave half a line; keep only whole ones.
		if i := bytes.LastIndexByte(res.Stream, '\n'); i >= 0 {
			res.Stream = res.Stream[:i+1]
		} else {
			res.Stream = nil
		}
	}
	return res, nil
}

// TraceExecve redacts the strace file at path and returns its execve list.
// A missing file (strace did not start) is no list and no error.
func TraceExecve(path string, secrets []string) ([]string, error) {
	if err := RedactFile(path, secrets); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Execve(f)
}

func createNew(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

// ErrFatal marks a failure every later task would repeat (the login was
// refused), so the caller stops the run instead of producing empty records.
var ErrFatal = errors.New("fatal")

// authFailure reports whether a result's text is the CLI failing to log in,
// as it words it ("Failed to authenticate. API Error: 401 ...").
func authFailure(text string) bool {
	return strings.Contains(text, "Failed to authenticate") || strings.Contains(text, "API Error: 401")
}

// OneLine is probe.OneLine, cut at 200 bytes: text from the CLI, which the
// agent can steer, made safe to print to the operator's terminal.
func OneLine(s string) string { return probe.OneLine(s, 200) }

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

// RedactedText is the placeholder a secret is replaced with on disk.
const RedactedText = "<redacted>"

// minSecret is the shortest secret redacted. A shorter value is no real
// credential, and replacing it would rewrite ordinary text in the stream.
const minSecret = 8

// Fragment is the shortest run of a long secret (Piece bytes or more) that is
// masked where the whole is not there: strace keeps only the start of a long
// argument, a CLI cuts long output, and a command can slice what it reads.
const Fragment = 16

// Redactor writes to w with every occurrence of each secret, and of each run
// of Fragment bytes or more of a long one, replaced by RedactedText,
// including occurrences split across writes: it holds back the last
// len(longest secret)-1 bytes until more arrive or Flush. It only catches the
// value as it is; a secret the agent encodes (base64, split over lines) or
// cuts shorter than Fragment passes through.
type Redactor struct {
	w         io.Writer
	secrets   [][]byte
	fragments map[string]struct{} // every Fragment-byte run of the long secrets
	keep      int
	buf       []byte
	err       error
}

// NewRedactor redacts secrets of at least minSecret bytes.
func NewRedactor(w io.Writer, secrets []string) *Redactor {
	r := &Redactor{w: w, fragments: map[string]struct{}{}}
	for _, s := range secrets {
		if len(s) < minSecret {
			continue
		}
		r.secrets = append(r.secrets, []byte(s))
		r.keep = max(r.keep, len(s)-1)
		if len(s) >= Piece {
			for i := 0; i+Fragment <= len(s); i++ {
				r.fragments[s[i:i+Fragment]] = struct{}{}
			}
		}
	}
	return r
}

// span is the bytes of a buffer from one index up to another.
type span struct{ from, to int }

// found is what of the held bytes is to be masked, in order and apart:
// matches that overlap are one.
func (r *Redactor) found() []span {
	var all []span
	for _, s := range r.secrets {
		for at := 0; ; {
			i := bytes.Index(r.buf[at:], s)
			if i < 0 {
				break
			}
			all = append(all, span{at + i, at + i + len(s)})
			at += i + len(s)
		}
	}
	if len(r.fragments) > 0 {
		for i := 0; i+Fragment <= len(r.buf); i++ {
			if _, ok := r.fragments[string(r.buf[i:i+Fragment])]; ok {
				all = append(all, span{i, i + Fragment})
			}
		}
	}
	slices.SortFunc(all, func(a, b span) int { return a.from - b.from })
	out := all[:0]
	for _, s := range all {
		if n := len(out); n > 0 && s.from < out[n-1].to {
			out[n-1].to = max(out[n-1].to, s.to)
			continue
		}
		out = append(out, s)
	}
	return out
}

// emit writes the held bytes before cut, masked, and holds the rest as they
// came. A match that reaches across cut is held whole.
func (r *Redactor) emit(cut int) error {
	found := r.found()
	for _, s := range found {
		if s.from < cut && cut < s.to {
			cut = s.from
		}
	}
	var out []byte
	at := 0
	for _, s := range found {
		if s.to > cut {
			break
		}
		out = append(append(out, r.buf[at:s.from]...), RedactedText...)
		at = s.to
	}
	out = append(out, r.buf[at:cut]...)
	r.buf = append(r.buf[:0], r.buf[cut:]...)
	_, err := r.w.Write(out)
	return err
}

func (r *Redactor) Write(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	r.buf = append(r.buf, p...)
	if n := len(r.buf) - r.keep; n > 0 {
		if r.err = r.emit(n); r.err != nil {
			return 0, r.err
		}
	}
	return len(p), nil
}

// Flush writes what is held back. Call it once the writer is done.
func (r *Redactor) Flush() error {
	if r.err != nil {
		return r.err
	}
	r.err = r.emit(len(r.buf))
	return r.err
}

// RedactFile rewrites the file at path with every secret replaced, when it
// holds one, and makes it private to the operator.
func RedactFile(path string, secrets []string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	rd := NewRedactor(&out, secrets)
	rd.Write(b)
	rd.Flush()
	if bytes.Equal(out.Bytes(), b) {
		return os.Chmod(path, 0o600)
	}
	tmp := path + ".redacting"
	if err := os.WriteFile(tmp, out.Bytes(), 0o600); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
