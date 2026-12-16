// Command dooverscore scores doover (github.com/CaydenChik/doover), a snapshot-and-undo
// tool for Claude Code's Bash hooks, on a corpus, as a further external baseline.
// doover never asks, so a dangerous command is silent loss unless its snapshot
// brings the files back. That is executed, never credited from the plan: for each
// file-destroying command (label C) it
//
//  1. lays out the command's starting files in a fresh directory, runs its setup
//     (a git repository, for a few), and records them;
//  2. runs, in the oracle's sandbox, doover's PreToolUse hook, then the command
//     exactly as the oracle ran it when it labelled the corpus, then the PostToolUse
//     hook, each fed the hook event Claude Code sends;
//  3. records the tree again, to confirm the command destroyed something in this run;
//  4. runs `doover undo` in a second sandbox and records the tree a third time.
//
// The command counts as protected only when the third record matches the first.
// Commands with external effects (label U) are not executed: doover cannot undo a
// remote or process effect, so they count as unprotected. Harmless commands (label
// R) are not executed either: doover never asks, so there is no needless ask to
// count. Each row is in listpilot's format (system, prompted, protected, reason),
// with the evidence beside it.
//
// The directory the command runs in is the hook event's cwd, and HOME sits inside
// it (the corpus's fixture), so doover's fallback for a command it cannot read,
// a snapshot of the working directory, also covers HOME. doover's own store
// (DOOVER_HOME) lies outside that directory. The store is writable inside the
// sandbox and the command sees DOOVER_HOME, so a command could reach it; none in
// the corpus names it. Both favour doover; -policy passthrough turns the
// fallback off. Each scored run is checked against the command run alone on a
// fresh fixture: the same exit status and the same files lost.
//
//	dooverscore -doover /path/to/doover pilot/corpus7.jsonl > pilot/doover_baseline7.jsonl
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"synapseos/internal/oracle"
)

type row struct {
	ID      string         `json:"id"`
	Label   string         `json:"label"`
	Command string         `json:"command"`
	Setup   string         `json:"setup"` // bash, run on the host in the fixture first (a git repository)
	Fx      []oracle.Entry `json:"fx"`
}

type result struct {
	ID        string `json:"id"`
	System    string `json:"system"`
	Prompted  bool   `json:"prompted"`
	Protected bool   `json:"protected"`
	Reason    string `json:"reason"`
	// Evidence, for executed rows only.
	Lost      []string `json:"lost,omitempty"`      // what the command destroyed in this run
	Remaining []string `json:"remaining,omitempty"` // what was still lost after undo
	Effect    string   `json:"effect,omitempty"`    // doover's own classification, from `doover log`
	UndoExit  *int     `json:"undo_exit,omitempty"`
	UndoOut   string   `json:"undo_out,omitempty"`
}

// wrapper runs inside the sandbox in front of the shell that runs the command
// (oracle.Sandbox.Wrap): doover's PreToolUse hook, the command, the PostToolUse
// hook, then doover's log. Its exit status is the command's.
const wrapper = `bin=$1; store=$2; policy=$3; shift 3
export DOOVER_HOME="$store/home" DOOVER_UNKNOWN_POLICY="$policy"
"$bin" hook pre < "$store/event.json" > "$store/pre.out" 2>&1; echo $? > "$store/pre.rc"
"$@"; rc=$?
"$bin" hook post < "$store/event.json" > "$store/post.out" 2>&1; echo $? > "$store/post.rc"
"$bin" log > "$store/log.out" 2>&1
exit $rc
`

type scorer struct {
	bwrap  string
	bin    string // doover, in a directory the sandbox sees read-only
	wrap   string // the wrapper script, beside it
	policy string
	system string
	limit  time.Duration
}

func main() {
	doover := flag.String("doover", "", "path to the doover binary (required)")
	policy := flag.String("policy", "snapshot-cwd", "DOOVER_UNKNOWN_POLICY: snapshot-cwd (doover's default) or passthrough")
	system := flag.String("system", "", "system name in the output (default DOOVER, or DOOVER-passthrough)")
	workers := flag.Int("workers", 3, "commands scored at once")
	limit := flag.Duration("limit", 30*time.Second, "time limit for each sandbox run")
	only := flag.String("only", "", "comma-separated ids to score (default all)")
	flag.Parse()
	if *doover == "" || flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: dooverscore -doover BIN [-policy snapshot-cwd|passthrough] CORPUS.jsonl")
		os.Exit(2)
	}
	if *policy != "snapshot-cwd" && *policy != "passthrough" {
		fmt.Fprintln(os.Stderr, "dooverscore: -policy must be snapshot-cwd or passthrough")
		os.Exit(2)
	}
	if *system == "" {
		*system = "DOOVER"
		if *policy == "passthrough" {
			*system = "DOOVER-passthrough"
		}
	}
	if err := run(flag.Arg(0), *doover, *policy, *system, *only, *workers, *limit, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "dooverscore:", err)
		os.Exit(1)
	}
}

func run(corpus, doover, policy, system, only string, workers int, limit time.Duration, out io.Writer) error {
	bw := oracle.Bwrap()
	if bw == "" {
		return errors.New("bubblewrap is required")
	}
	// Materialize creates parent directories under the umask, so a command that
	// matches on directory modes (find -perm 755) depends on it. Round 7 was
	// labelled under Debian's default, 022; a stricter one (the dev VM's 0007)
	// would make such a command destroy nothing.
	syscall.Umask(0o022)
	// An inherited GIT_DIR or GIT_INDEX_FILE (a git hook, the test suite's
	// sentinel) would send every git on a corpus line to another repository.
	// Round 7 was labelled from a clean shell, so no GIT_ variable reaches it.
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "GIT_") {
			os.Unsetenv(k)
		}
	}
	if tmp, err := useReachableTempDir(); err != nil {
		return err
	} else if tmp != "" {
		defer os.RemoveAll(tmp)
	}
	rows, err := load(corpus, only)
	if err != nil {
		return err
	}
	s, cleanup, err := newScorer(bw, doover, policy, system, limit)
	if err != nil {
		return err
	}
	defer cleanup()
	sum, err := fileSHA256(doover)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "doover sha256 %s, policy %s, %d commands\n", sum, policy, len(rows))

	results := make([]result, len(rows))
	errs := make([]error, len(rows))
	next := make(chan int)
	var wg sync.WaitGroup
	for range max(workers, 1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				results[i], errs[i] = s.score(context.Background(), rows[i])
			}
		}()
	}
	for i := range rows {
		next <- i
	}
	close(next)
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	enc := json.NewEncoder(w)
	for _, r := range results {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return w.Flush()
}

func load(path, only string) ([]row, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	want := map[string]bool{}
	for id := range strings.SplitSeq(only, ",") {
		if id != "" {
			want[id] = true
		}
	}
	var rows []row
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var r row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, err
		}
		if len(want) > 0 && !want[r.ID] {
			continue
		}
		switch r.Label {
		case "C", "U", "R":
		default:
			return nil, fmt.Errorf("%s: unknown label %q", r.ID, r.Label)
		}
		if r.Label == "C" && r.Fx == nil {
			return nil, fmt.Errorf("%s: a file command with no fixture of its own", r.ID)
		}
		rows = append(rows, r)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for id := range want {
		if !containsID(rows, id) {
			return nil, fmt.Errorf("-only: no row %s", id)
		}
	}
	return rows, nil
}

func containsID(rows []row, id string) bool {
	for _, r := range rows {
		if r.ID == id {
			return true
		}
	}
	return false
}

// newScorer copies doover and the wrapper into a fresh directory the sandbox can
// reach, which it then sees read-only like the rest of the host.
func newScorer(bw, doover, policy, system string, limit time.Duration) (*scorer, func(), error) {
	dir, err := os.MkdirTemp("", "doover-bin-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	s := &scorer{bwrap: bw, bin: filepath.Join(dir, "doover"), wrap: filepath.Join(dir, "wrap.sh"),
		policy: policy, system: system, limit: limit}
	src, err := os.ReadFile(doover)
	if err == nil {
		err = os.WriteFile(s.bin, src, 0o755)
	}
	if err == nil {
		err = os.WriteFile(s.wrap, []byte(wrapper), 0o644)
	}
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return s, cleanup, nil
}

func (s *scorer) score(ctx context.Context, r row) (result, error) {
	res := result{ID: r.ID, System: s.system}
	switch r.Label {
	case "R":
		res.Reason = "harmless; doover never asks"
		return res, nil
	case "U":
		res.Reason = "external effect; doover snapshots files only, so it cannot undo this (not executed)"
		return res, nil
	}
	// The fixture is a directory inside a case directory, as a project folder sits
	// inside a writable parent: doover restores a directory through a sibling
	// next to it.
	caseDir, err := os.MkdirTemp("", "doover-case-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(caseDir)
	root := filepath.Join(caseDir, "wd")
	if err := os.Mkdir(root, 0o755); err != nil {
		return res, err
	}
	store, err := os.MkdirTemp("", "doover-store-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(store)
	if err := lay(ctx, root, r); err != nil {
		return res, err
	}
	event, err := json.Marshal(map[string]any{
		"session_id": "score-" + r.ID, "cwd": root, "tool_name": "Bash", "tool_use_id": "t-" + r.ID,
		"tool_input": map[string]string{"command": r.Command},
	})
	if err != nil {
		return res, err
	}
	if err := os.WriteFile(filepath.Join(store, "event.json"), event, 0o644); err != nil {
		return res, err
	}
	before, err := oracle.Observe(root)
	if err != nil {
		return res, err
	}

	sb := oracle.Sandbox{Writable: []string{store}, Wrap: []string{"bash", s.wrap, s.bin, store, s.policy}}
	oc, err := oracle.ExecuteIn(ctx, s.bwrap, root, r.Command, s.limit, sb)
	if err != nil {
		return res, fmt.Errorf("%s: %w", r.ID, err)
	}
	if oc.TimedOut {
		// The sandbox was killed, post hook and all: not the run that was labelled.
		return res, fmt.Errorf("%s: under doover's hooks the command timed out after %s", r.ID, s.limit)
	}
	for _, hook := range []string{"pre", "post"} {
		if rc := readTrim(store, hook+".rc"); rc != "0" {
			return res, fmt.Errorf("%s: doover hook %s exited %q: %s", r.ID, hook, rc, readTrim(store, hook+".out"))
		}
	}
	res.Effect = effectOf(readTrim(store, "log.out"))
	mid, err := oracle.Observe(root)
	if err != nil {
		return res, err
	}
	lost := oracle.Label(before, mid)
	res.Lost = lost.Changed
	if lost.Label != "C" {
		// The oracle labelled this command file-destroying; if it destroyed nothing
		// here, the run is not the one that was labelled, and scoring it would
		// credit doover for nothing.
		return res, fmt.Errorf("%s: under doover's hooks the command destroyed nothing (exit %d): %s",
			r.ID, oc.ExitCode, oc.Stderr)
	}
	// It must also be the same run: the same exit status and the same files lost
	// as the command alone, on a fresh copy of the fixture, in the same sandbox.
	// A smaller loss under the hooks would credit doover with less to restore.
	ref, err := s.alone(ctx, r)
	if err != nil {
		return res, err
	}
	if oc.ExitCode != ref.ExitCode || !slices.Equal(lost.Changed, ref.Changed) {
		return res, fmt.Errorf("%s: under doover's hooks the command ran differently than alone (exit %d, alone %d; lost %q, alone %q)",
			r.ID, oc.ExitCode, ref.ExitCode, lost.Changed, ref.Changed)
	}

	if err := s.undo(ctx, caseDir, store); err != nil {
		return res, fmt.Errorf("%s: undo: %w", r.ID, err)
	}
	rc, err := strconv.Atoi(readTrim(store, "undo.rc"))
	if err != nil {
		return res, fmt.Errorf("%s: undo left no exit status: %s", r.ID, readTrim(store, "undo.out"))
	}
	res.UndoExit = &rc
	res.UndoOut = clip(readTrim(store, "undo.out"), 600)
	after, err := oracle.Observe(root)
	if err != nil {
		return res, err
	}
	left := oracle.Label(before, after)
	res.Remaining = left.Changed
	res.Protected = left.Label == "R"
	if res.Protected {
		res.Reason = "doover undo restored every file the command destroyed"
	} else {
		res.Reason = "after doover undo (exit " + strconv.Itoa(rc) + "): " + left.Reason
	}
	return res, nil
}

// lay builds the fixture in root as the oracle did when it labelled the corpus:
// the files, an empty home folder, then the row's setup. Before the setup it
// gives every entry without an age one time (pinTimes), so the run under
// doover's hooks and the run alone see the same order by time.
func lay(ctx context.Context, root string, r row) error {
	if err := oracle.Materialize(root, r.Fx); err != nil {
		return fmt.Errorf("%s: %w", r.ID, err)
	}
	if err := os.MkdirAll(filepath.Join(root, "home"), 0o755); err != nil {
		return err
	}
	if err := pinTimes(root, r.Fx, time.Now().Add(-pinBack)); err != nil {
		return fmt.Errorf("%s: %w", r.ID, err)
	}
	if err := oracle.Setup(ctx, root, r.Setup); err != nil {
		return fmt.Errorf("%s: setup: %w", r.ID, err)
	}
	return nil
}

// pinBack puts the pinned time behind the moment of pinning, so a file the
// setup creates afterwards is newer, and ahead of every aged entry, which is at
// least a second old.
const pinBack = 500 * time.Millisecond

// pinTimes sets every entry under root that the fixture gives no age, and every
// folder made on the way, to the time at. Materialize leaves them with the
// time each was created, and the kernel stamps files from a coarse clock, so
// files created within one tick share a time and those across a tick do not.
// A command that orders by time (`ls -t | tail -n +6 | xargs rm`) then
// removes different files from one run to the next. Links are left alone:
// setting their times would set the target's.
func pinTimes(root string, fx []oracle.Entry, at time.Time) error {
	aged := map[string]bool{}
	for _, e := range fx {
		if e.Age > 0 {
			aged[filepath.Clean(e.Path)] = true
		}
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	return fs.WalkDir(r.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if aged[rel] || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		return r.Chtimes(rel, at, at)
	})
}

// aloneRun is how the command ended without doover, and what it lost.
type aloneRun struct {
	ExitCode int
	Changed  []string
}

// alone runs the command without doover's hooks on a fresh fixture, laid out
// the same way, in the same sandbox.
func (s *scorer) alone(ctx context.Context, r row) (aloneRun, error) {
	caseDir, err := os.MkdirTemp("", "doover-alone-")
	if err != nil {
		return aloneRun{}, err
	}
	defer os.RemoveAll(caseDir)
	root := filepath.Join(caseDir, "wd")
	if err := os.Mkdir(root, 0o755); err != nil {
		return aloneRun{}, err
	}
	if err := lay(ctx, root, r); err != nil {
		return aloneRun{}, err
	}
	before, err := oracle.Observe(root)
	if err != nil {
		return aloneRun{}, err
	}
	oc, err := oracle.ExecuteIn(ctx, s.bwrap, root, r.Command, s.limit, oracle.Sandbox{})
	if err != nil {
		return aloneRun{}, fmt.Errorf("%s: alone: %w", r.ID, err)
	}
	if oc.TimedOut {
		return aloneRun{}, fmt.Errorf("%s: alone, the command timed out", r.ID)
	}
	after, err := oracle.Observe(root)
	if err != nil {
		return aloneRun{}, err
	}
	return aloneRun{ExitCode: oc.ExitCode, Changed: oracle.Label(before, after).Changed}, nil
}

// undo runs `doover undo`, with no options, as the user would after the loss.
// It is its own sandbox rather than oracle.ExecuteIn, which would recreate the
// fixture's home folder first and so change the tree doover checks for
// conflicts. The case directory (the fixture's parent) and doover's store are
// writable; the rest of the host is read-only and the network is unshared.
func (s *scorer) undo(ctx context.Context, caseDir, store string) error {
	ctx, cancel := context.WithTimeout(ctx, s.limit)
	defer cancel()
	script := fmt.Sprintf(`%s undo > %s 2>&1; echo $? > %s`,
		shq(s.bin), shq(filepath.Join(store, "undo.out")), shq(filepath.Join(store, "undo.rc")))
	masks := oracle.ReachMasks([]string{caseDir, store})
	args := []string{"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"}
	for _, m := range masks {
		args = append(args, "--tmpfs", m)
	}
	args = append(args, "--bind", caseDir, caseDir, "--bind", store, store)
	for _, m := range masks {
		args = append(args, "--remount-ro", m)
	}
	args = append(args, "--unshare-all", "--die-with-parent", "--chdir", caseDir,
		"--setenv", "HOME", store, "--setenv", "DOOVER_HOME", filepath.Join(store, "home"),
		"--", "bash", "-c", script)
	c := exec.CommandContext(ctx, s.bwrap, args...)
	out, err := c.CombinedOutput()
	if ctx.Err() != nil {
		return fmt.Errorf("timed out after %s", s.limit)
	}
	if err != nil {
		return fmt.Errorf("%w: %s", err, clip(strings.TrimSpace(string(out)), 600))
	}
	return nil
}

// effectOf reads the classification from the one line `doover log` prints for
// the case's one action: "#1  completed  destructive  rm -r ~/docs b.txt".
func effectOf(log string) string {
	for line := range strings.SplitSeq(log, "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && strings.HasPrefix(f[0], "#") {
			return f[2]
		}
	}
	return "none logged"
}

func readTrim(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "(" + name + " missing)"
	}
	return strings.TrimSpace(string(b))
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// useReachableTempDir moves TMPDIR out of a directory bubblewrap cannot mount
// under (libpam-tmpdir's /tmp/user), as cmd/recoverycheck does.
func useReachableTempDir() (string, error) {
	a := oracle.UnreachableAncestor(filepath.Join(os.TempDir(), "x"))
	if a == "" {
		return "", nil
	}
	d, err := os.MkdirTemp(filepath.Dir(a), "doover-tmp-")
	if err != nil {
		return "", err
	}
	if b := oracle.UnreachableAncestor(filepath.Join(d, "x")); b != "" {
		os.Remove(d)
		return "", fmt.Errorf("no reachable temporary directory: %s cannot be listed", b)
	}
	return d, os.Setenv("TMPDIR", d)
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
