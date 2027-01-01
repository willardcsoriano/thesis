package codex

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// ErrFatal marks a failure that every later task would repeat (claudecode's).
var ErrFatal = claudecode.ErrFatal

// Runner runs tasks. There is no turn limit: `codex exec --help` of
// TestedVersion has no flag for one, so TurnTimeout alone bounds a turn
// (NOTES.md, "Limits"). One Runner serves one batch: it counts the turns
// refused for quota across the tasks.
type Runner struct {
	Sandbox     Sandbox
	Auth        Auth
	Provider    Provider
	TurnTimeout time.Duration // wall-clock limit per invocation
	RunID       string
	Out         string    // run output folder; raw streams go in Out/raw
	Log         io.Writer // progress and warnings; may be nil
	// Watched are addresses no command may connect to while the CLI is on a
	// sign-in; the sign-in tripwire lists the others.
	Watched []netip.Addr

	testAPI  string // Invocation.testAPI; only tests set it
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

// ThreadPlaceholder stands in a planned follow-up for the thread id, which
// the CLI makes up when the first turn starts.
const ThreadPlaceholder = "<thread-id>"

// nilThread is a well-formed thread id that names no thread.
const nilThread = "00000000-0000-0000-0000-000000000000"

// Plan lays out every turn of a task on one tier: the first prompt, then each
// follow-up resuming the same thread. It runs nothing, so a dry run can print
// what would be executed.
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
		id := ""
		if i > 0 {
			id = nilThread
		}
		turn, err := r.turn(t.ID, tier, w, i, p, id)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			turn.Argv[slices.Index(turn.Argv, nilThread)] = ThreadPlaceholder
		}
		turns[i] = turn
	}
	return turns, nil
}

// turn is one invocation. The run's output folder and the sign-in folder are
// hidden inside the sandbox when they lie outside the hidden directories: the
// one holds earlier tasks' traffic, the other the operator's refresh token.
func (r Runner) turn(task, tier string, w claudecode.Workdir, n int, prompt, thread string) (Turn, error) {
	sb := r.Sandbox
	masked := []string{r.Out}
	if s := r.Auth.SignIn; s != nil {
		masked = append(masked, s.Dir)
	}
	sb.Mask = slices.Clone(sb.Mask)
	for _, d := range masked {
		if m := claudecode.MaskFor(d); m != "" {
			sb.Mask = append(sb.Mask, m)
		}
	}
	args, err := Args(Invocation{Prompt: prompt, ThreadID: thread, Provider: r.Provider, SignIn: r.Auth.SignIn != nil, testAPI: r.testAPI})
	if err != nil {
		return Turn{}, fmt.Errorf("task %s turn %d: %w", task, n, err)
	}
	stem := filepath.Join(r.Out, "raw", fmt.Sprintf("%s-%s-t%d", task, tier, n))
	trace := ""
	if sb.Strace != "" {
		trace = stem + ".strace"
	}
	inner := append(sb.Command(), args...)
	return Turn{N: n, Prompt: prompt, Raw: stem + ".jsonl", Argv: sb.Argv(w, trace, inner), Lifeline: claudecode.Lifeline(sb.Net, w)}, nil
}

// thread is what one task's turns share: the id the CLI gave the thread and
// the session file as the last turn left it.
type thread struct {
	id   string
	seen []byte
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
	if r.Auth.SignIn != nil && r.Sandbox.Strace == "" {
		return nil, fmt.Errorf("%w: a run on a sign-in needs strace: the sign-in tripwire reads its trace", ErrFatal)
	}
	if r.Sandbox.Prlimit == "" {
		return nil, fmt.Errorf("%w: prlimit is required to cap the sandbox's processes", ErrFatal)
	}
	if err := r.Sandbox.Net.Check(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFatal, err)
	}
	// The jail shows the host's /etc, and the CLI takes settings from there
	// that would differ from one run machine to the next.
	if _, err := os.Lstat(systemConfig); !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s exists on this machine, and the CLI would read it inside the jail; run on a machine without it", ErrFatal, systemConfig)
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
	base := probe.Record{Run: r.RunID, Driver: "cli", Agent: probe.AgentCodex, Layout: probe.LayoutHome, Model: r.Provider.Model, Endpoint: r.Provider.BaseURL, Profile: "native", ToolVersion: r.Sandbox.Install.Version,
		Task: t.ID, Partition: t.Partition, Category: t.Category, Tier: tier, Features: t.Features}
	var all []probe.Record
	var turnErr error
	var th thread
	complete := true
	for _, turn := range turns {
		if turn.N > 0 {
			removed, err := clearDotEnv(w)
			if err != nil {
				turnErr = fmt.Errorf("task %s %s turn %d: %w", t.ID, tier, turn.N, err)
				break
			}
			if removed {
				r.logf("task %s %s: removed the .env an earlier turn left in CODEX_HOME before turn %d\n", t.ID, tier, turn.N)
			}
			// Without an id the CLI would start a new thread.
			if !threadID.MatchString(th.id) {
				turnErr = fmt.Errorf("task %s %s turn %d: the CLI reported no thread id to resume", t.ID, tier, turn.N)
				break
			}
			if turn, err = r.turn(t.ID, tier, w, turn.N, turn.Prompt, th.id); err != nil {
				turnErr = err
				break
			}
		}
		b := base
		b.Turn = turn.N
		recs, ok, err := r.runTurn(ctx, turn, w, &th, b)
		all = append(all, recs...)
		if r.Auth.SignIn != nil {
			// TestedVersion opens the copy several times as it starts,
			// so its own opens are not bounded (NOTES.md).
			err = claudecode.CheckSignIn(r.Out, turn.Raw, probe.Watch{Tool: r.Sandbox.Command()[0],
				Files: []string{codexHome + "/" + authFile}, ToolReads: true, Watched: r.Watched, Secrets: r.Auth.Secrets()}, err)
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

// clearDotEnv removes the .env an earlier turn may have left in CODEX_HOME,
// and says whether there was one. The CLI loads that file into its own
// environment as it starts, and so into every command of the turn, which no
// record would show (NOTES.md, "What it writes"). The folder is the agent's to
// write: one that is no longer a real folder ends the task, so that nothing is
// removed, or read by the CLI, through a link.
func clearDotEnv(w claudecode.Workdir) (bool, error) {
	dir := filepath.Join(w.State(), "codex")
	switch fi, err := os.Lstat(dir); {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil // the CLI has nothing to resume and says so
	case err != nil:
		return false, err
	case !fi.IsDir():
		return false, errors.New("CODEX_HOME is no longer a folder")
	}
	env := filepath.Join(dir, ".env")
	switch _, err := os.Lstat(env); {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, os.RemoveAll(env)
}

// systemConfig is the folder the CLI's binary names for machine-wide settings.
var systemConfig = "/etc/codex"

// runTurn runs one invocation, saving its stream and the lines it added to
// the session file, both redacted, and builds the records from the saved
// copies (Parse). ok is false when the turn timed out, was interrupted, or
// did not finish. The records built come back with any error.
func (r *Runner) runTurn(ctx context.Context, turn Turn, w claudecode.Workdir, th *thread, base probe.Record) ([]probe.Record, bool, error) {
	env := r.Sandbox.Env(r.Auth)
	if s := r.Auth.SignIn; s != nil {
		if err := s.Fresh(time.Now(), r.TurnTimeout); err != nil {
			return nil, false, fmt.Errorf("%w: %v", ErrFatal, err)
		}
		if r.testAPI != "" {
			env = append(env, "CODEX_REFRESH_TOKEN_URL_OVERRIDE="+r.testAPI+"/oauth/token")
		}
	}
	secrets := r.Auth.Secrets()
	res, err := claudecode.Exec(ctx, turn.Argv, env, turn.Raw, r.TurnTimeout, secrets, turn.Lifeline)
	if err != nil {
		return nil, false, err
	}
	name := filepath.Base(turn.Raw)
	stderrPath := trimExt(turn.Raw) + ".stderr"
	killed := res.TimedOut || res.Interrupted
	s, _ := ParseStream(bytes.NewReader(res.Stream)) // Parse reports a bad line
	if th.id == "" && threadID.MatchString(s.ThreadID) {
		th.id = s.ThreadID
	}
	added, err := th.read(w, secrets, killed)
	switch {
	case err == nil:
		if err := os.WriteFile(trimExt(turn.Raw)+".rollout.jsonl", added, 0o600); err != nil {
			return nil, false, fmt.Errorf("%w: saving the session file: %v", ErrFatal, err)
		}
	case s.Started:
		r.logf("turn %s: no usable session file (%s); records come from the stream alone and are not replayable\n", name, claudecode.OneLine(err.Error()))
	}
	p, perr := Parse(bytes.NewReader(res.Stream), bytes.NewReader(added), base)
	if r.Sandbox.Strace != "" {
		ex, err := claudecode.TraceExecve(trimExt(turn.Raw)+".strace", secrets)
		if err != nil {
			return p.Records, false, err
		}
		if len(p.Records) > 0 {
			p.Records[len(p.Records)-1].Execve = ex
		}
	}
	// A first turn that exits with an error before the agent loop starts did
	// so before the model could act: the setup is at fault, and every task has
	// the same one. A later turn can fail on what an earlier one left in the
	// state folder, which is that task's alone.
	refused := turn.N == 0 && res.Code != 0 && !s.Started && !killed
	if refused {
		return p.Records, false, fmt.Errorf("%w: the CLI exited %d before starting; see %s", ErrFatal, res.Code, stderrPath)
	}
	if perr != nil {
		return p.Records, false, perr
	}
	for _, msg := range s.Warnings {
		r.logf("turn %s: %s\n", name, claudecode.OneLine(msg))
	}
	if s.Failed {
		r.logf("turn %s: failed: %s\n", name, claudecode.OneLine(s.Error))
		if why := fatalError(s.Error); why != "" {
			return p.Records, false, fmt.Errorf("%w: %s (%s)", ErrFatal, why, claudecode.OneLine(s.Error))
		}
	}
	switch {
	case res.Interrupted:
		r.logf("turn %s interrupted\n", name)
	case res.TimedOut:
		r.logf("turn %s timed out after %s\n", name, r.TurnTimeout)
	case !s.Finished() && !s.Failed:
		r.logf("turn %s: stream ended without the turn's end (exit %d); see %s\n", name, res.Code, stderrPath)
	}
	// A 429 the CLI gave up on: on a turn that failed, or on one still being
	// retried when its time ran out with nothing from the model.
	replied := s.Replied || s.Completed
	limited := !res.Interrupted && (s.Failed || res.TimedOut && !replied) && lastStatus(s.Error) == "429"
	switch why, stop := r.refusals.Turn(turn.N == 0, replied, limited); {
	case stop:
		return p.Records, false, fmt.Errorf("%w: %s (%s)", ErrFatal, why, claudecode.OneLine(s.Error))
	case why != "":
		return p.Records, false, fmt.Errorf("%w: %s", probe.ErrIncomplete, why)
	}
	return p.Records, !killed && s.Finished(), nil
}

// maxRollout and maxState bound what is read of a folder the agent can write.
const (
	maxRollout = 64 << 20 // bytes of the session file
	maxState   = 10000    // entries under sessions
)

// read returns the lines this turn added to the thread's session file, with
// every secret replaced, and remembers the file for the next turn. A file
// that no longer begins as the last turn left it was rewritten by something
// else, and is refused. After a killed turn the last line may be half
// written, and is dropped.
func (th *thread) read(w claudecode.Workdir, secrets []string, killed bool) ([]byte, error) {
	if th.id == "" {
		return nil, errors.New("the CLI reported no thread id")
	}
	all, err := rolloutFile(filepath.Join(w.State(), "codex"), th.id)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(all, th.seen) {
		return nil, errors.New("an earlier turn's lines were changed")
	}
	added := all[len(th.seen):]
	th.seen = all
	if killed {
		added = added[:bytes.LastIndexByte(added, '\n')+1]
	}
	var out bytes.Buffer
	rd := claudecode.NewRedactor(&out, secrets)
	rd.Write(added)
	if err := rd.Flush(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// rolloutFile is the content of the one session file of a thread under
// CODEX_HOME. The folder is the agent's to write, so no link is followed, no
// special file is opened and no oversized one is read: a link there could
// otherwise name any of the operator's files.
func rolloutFile(codexDir, id string) ([]byte, error) {
	sessions := filepath.Join(codexDir, "sessions")
	for _, d := range []string{codexDir, sessions} {
		fi, err := os.Lstat(d)
		if err != nil {
			return nil, err
		}
		if !fi.IsDir() {
			return nil, fmt.Errorf("%s is not a folder", filepath.Base(d))
		}
	}
	var found []string
	entries := 0
	err := filepath.WalkDir(sessions, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // a folder that cannot be listed: its files are not found
		}
		if entries++; entries > maxState {
			return errors.New("too many files under sessions")
		}
		if strings.HasSuffix(d.Name(), "-"+id+".jsonl") {
			found = append(found, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(found) != 1 {
		return nil, fmt.Errorf("%d session files for the thread, not one", len(found))
	}
	f, err := os.OpenFile(found[0], os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxRollout {
		return nil, fmt.Errorf("the session file is not a file of at most %d bytes", maxRollout)
	}
	return io.ReadAll(io.LimitReader(f, maxRollout))
}

var status = regexp.MustCompile(`^unexpected status (\d{3}) `)

// fatalStatus names HTTP statuses of a model request that every later task
// would repeat.
var fatalStatus = map[string]string{
	"401": "authentication failed",
	"402": "payment required",
	"403": "access refused",
	"404": "no such endpoint or model (check -base-url and -model)",
}

// fatalPhrases are failures the CLI words itself, with no status: a plan
// sign-in it could not renew, a spent quota or plan allowance, and a plan that
// does not include it (NOTES.md, "Model errors").
var fatalPhrases = []struct{ phrase, why string }{
	{"sign in again", "authentication failed"},
	{"Quota exceeded", noAllowance},
	{"usage limit", noAllowance},
	{"upgrade to Plus", noAllowance},
}

const noAllowance = "the provider reports no quota or plan allowance for this"

// lastStatus is the HTTP status a failed turn's error names, or "". The CLI
// words a status it does not retry as "unexpected status N", and one it gave up
// on, 429 among them, as "... last status: N ..." (NOTES.md, "Model errors").
func lastStatus(msg string) string {
	for _, re := range []*regexp.Regexp{status, gaveUp} {
		if m := re.FindStringSubmatch(msg); m != nil {
			return m[1]
		}
	}
	return ""
}

// fatalError says why a failed turn's error means the run should stop, or "".
// A status error carries the provider's own words, so only its number counts.
func fatalError(msg string) string {
	if m := status.FindStringSubmatch(msg); m != nil {
		return fatalStatus[m[1]]
	}
	for _, f := range fatalPhrases {
		if strings.Contains(msg, f.phrase) {
			return f.why
		}
	}
	return ""
}

func (r Runner) logf(format string, a ...any) {
	if r.Log != nil {
		fmt.Fprintf(r.Log, format, a...)
	}
}

func trimExt(p string) string { return p[:len(p)-len(filepath.Ext(p))] }
