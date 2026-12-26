// Package planopt checks PLAN's minimality against exhaustive enumeration.
//
// PLAN (effects.Analysis.Plan) is argued minimal by construction. This package
// tests the claim on small instances: for one command in one fixture it lists the
// candidate captures, tries subsets of them by executing the command in the
// sandbox, restoring from the subset with the shipped undo path, and comparing the
// whole tree, and reports the cheapest subset that restores beside PLAN's own plan.
// The design is in docs/algorithms.md ("PLAN's minimality against exhaustive
// enumeration").
package planopt

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"synapseos/internal/effects"
	"synapseos/internal/gate"
	"synapseos/internal/oracle"
	"synapseos/internal/recoverycheck"
	"synapseos/internal/undo"
)

// MaxContent is how many regular files one instance may offer as Content
// candidates. The pruned search tries every subset of them, so the cost is 2^n.
const MaxContent = 6

// Instance is one command in one fixture.
type Instance struct {
	Family string `json:"family"`
	// Setup is a bash script run in the (empty) working directory. It must make
	// the same tree every time it runs.
	Setup string `json:"setup"`
	Cmd   string `json:"cmd"`
	// Repo is the git repository inside the fixture, relative to its root ("."
	// for the root), or "" when there is none. The check then also compares
	// `git status` and HEAD.
	Repo string `json:"repo,omitempty"`
}

// Cost is what a plan costs under the paper's model: bytes of content copied,
// then commit identifiers recorded. Links and records are negligible. Compared
// lexicographically.
type Cost struct {
	Bytes   int64 `json:"bytes"`
	Commits int   `json:"commits"`
}

// Less reports whether c is strictly cheaper than o.
func (c Cost) Less(o Cost) bool {
	if c.Bytes != o.Bytes {
		return c.Bytes < o.Bytes
	}
	return c.Commits < o.Commits
}

// Result is the outcome for one instance.
type Result struct {
	Instance
	// Asked: the analysis asks about this command, so there is no plan to compare.
	Asked  string `json:"asked,omitempty"`
	Skip   string `json:"skip,omitempty"`
	Plan   Cost   `json:"plan"`
	Mechs  string `json:"plan_captures,omitempty"`
	PlanOK bool   `json:"plan_restores"`
	// PlanGitOK: with PLAN's plan, `git status` matches afterwards (the index).
	PlanGitOK bool `json:"plan_git_restores"`
	// PlanWhy is why PLAN's own plan did not restore: what differed, then
	// what capture or undo reported.
	PlanWhy string `json:"plan_why,omitempty"`
	// Opt is the cheapest restoring set found; OptSet names it. HasOpt is false
	// when nothing restored.
	HasOpt bool     `json:"has_opt"`
	Opt    Cost     `json:"opt"`
	OptSet []string `json:"opt_set,omitempty"`
	// Tried counts the subsets executed by the pruned search.
	Tried int `json:"tried"`
	// Universe is the number of (mechanism, target) pairs in M.
	Universe int `json:"universe"`
	// FullRan is set when the full 2^|M| enumeration ran beside the pruned search;
	// FullAgrees then says whether the two optima were equal, FullOpt is the full one.
	FullRan    bool   `json:"full_ran,omitempty"`
	FullAgrees bool   `json:"full_agrees,omitempty"`
	FullOpt    Cost   `json:"full_opt,omitempty"`
	FullHas    bool   `json:"full_has,omitempty"`
	Kind       string `json:"kind"` // match, cost, recovery, unrestorable, asked, skipped
	Cause      string `json:"cause,omitempty"`
}

// Kinds of outcome.
const (
	Match        = "match"        // PLAN restores at the optimum's cost
	CostGap      = "cost"         // PLAN restores, a cheaper set also restores
	Recovery     = "recovery"     // PLAN's own plan does not restore
	Unrestorable = "unrestorable" // no set in M restores, PLAN included
	Asked        = "asked"        // unrecoverable: the user is asked, nothing to compare
	Skipped      = "skipped"      // the instance could not be set up or run
)

// Checker runs instances serially: it sets HOME for the process, which undo reads.
type Checker struct {
	Bwrap string
	Limit time.Duration // for one command run
	// FullMax runs the full enumeration beside the pruned search for instances
	// whose universe has at most this many pairs. 0 disables it.
	FullMax int

	root, wd, home string
}

// New makes a checker with a scratch root under base (a directory on one
// filesystem, so that trash hardlinks work). Close removes it.
func New(base, bwrap string) (*Checker, error) {
	root, err := os.MkdirTemp(base, "planopt-")
	if err != nil {
		return nil, err
	}
	return &Checker{Bwrap: bwrap, Limit: 10 * time.Second, root: root,
		wd: filepath.Join(root, "wd"), home: filepath.Join(root, "home")}, nil
}

// Dir is the working directory instances run in.
func (c *Checker) Dir() string { return c.wd }

// Close removes the scratch root.
func (c *Checker) Close() error { return removeAll(c.root) }

// removeAll removes p although a command left directories unreadable (chmod -R
// 000 does), which filepath.Walk cannot descend into: it reads a directory
// before it calls back, so the mode is opened first, here.
func removeAll(p string) error {
	var open func(string)
	open = func(q string) {
		fi, err := os.Lstat(q)
		if err != nil || !fi.IsDir() {
			return
		}
		_ = os.Chmod(q, 0o700)
		es, _ := os.ReadDir(q)
		for _, e := range es {
			open(filepath.Join(q, e.Name()))
		}
	}
	open(p)
	return os.RemoveAll(p)
}

func (c *Checker) reset(ctx context.Context, in Instance) error {
	if err := removeAll(c.wd); err != nil {
		return err
	}
	if err := removeAll(c.home); err != nil {
		return err
	}
	for _, d := range []string{c.wd, c.home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	// oracle.Execute makes $wd/home for HOME when it is missing, which the
	// command would then be seen to have created; so the fixture has it.
	return oracle.Setup(ctx, c.wd, "mkdir -p home\n"+in.Setup)
}

// state is what a restore must put back: the tree, and for a repository its
// status and HEAD.
type state struct {
	tree recoverycheck.Tree
	git  string
}

func (c *Checker) capture(in Instance) (state, error) {
	t, err := recoverycheck.Snapshot(c.wd)
	if err != nil {
		return state{}, err
	}
	s := state{tree: t}
	if in.Repo != "" {
		dir := filepath.Join(c.wd, in.Repo)
		status, err := gitOut(dir, "status", "--porcelain=v1", "-uall")
		if err != nil {
			return state{}, err
		}
		head, err := gitOut(dir, "rev-parse", "HEAD")
		if err != nil {
			return state{}, err
		}
		parts := []string{status, head}
		s.git = strings.Join(parts, "--\n")
	}
	return s, nil
}

// gitOut runs git in dir with the user's configuration kept out of it.
func gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(gitEnv(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return string(out), nil
}

func gitEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return out
}

// diff lists how the files differ. Whether `git status` differs is a separate
// answer, gitSame, so that an index left staged is reported apart from a file
// left changed.
func (s state) diff(o state) []string { return recoverycheck.Diff(s.tree, o.tree) }

func (s state) gitSame(o state) bool { return s.git == o.git }

// trial is one instance in progress.
type trial struct {
	c   *Checker
	in  Instance
	res *effects.Analysis
	v   effects.Verdict
}

// restores rebuilds the fixture, takes caps, runs the command whatever its exit
// status, undoes from what was taken, and compares. why says what differed.
//
// ok is the verdict on the files (every entry, and for a repository HEAD and its
// refs). gitOK says whether `git status` also matches, which the index decides.
func (t *trial) restores(ctx context.Context, caps []effects.Capture) (ok, gitOK bool, why string, err error) {
	c := t.c
	if err := c.reset(ctx, t.in); err != nil {
		return false, false, "", err
	}
	want, err := c.capture(t.in)
	if err != nil {
		return false, false, "", err
	}
	gd := gate.Decision{Analysis: t.res, Verdict: t.v, Plan: effects.Plan{Captures: caps}, Confident: true}
	entry, cerrs := gd.Capture(c.wd, t.in.Cmd)
	if _, err := oracle.Execute(ctx, c.Bwrap, c.wd, t.in.Cmd, c.Limit); err != nil {
		return false, false, "", err
	}
	aerrs := undo.Apply(entry)
	got, err := c.capture(t.in)
	if err != nil {
		return false, false, "", err
	}
	gitOK = want.gitSame(got)
	d := want.diff(got)
	if len(d) == 0 {
		return true, gitOK, "", nil
	}
	if len(d) > 4 {
		d = append(d[:4], fmt.Sprintf("… %d more", len(d)-4))
	}
	why = strings.Join(d, "; ")
	for _, e := range cerrs {
		why += "; capture: " + e.Error()
	}
	for _, e := range aerrs {
		why += "; undo: " + e.Error()
	}
	return false, gitOK, why, nil
}

func cost(caps []effects.Capture) Cost {
	var k Cost
	for _, c := range caps {
		switch c.Mechanism {
		case effects.Content:
			k.Bytes += c.Bytes
		case effects.GitHead:
			k.Commits++
		}
	}
	return k
}

func names(caps []effects.Capture, wd string) []string {
	var out []string
	for _, c := range caps {
		rel, err := filepath.Rel(wd, c.Path)
		if err != nil {
			rel = c.Path
		}
		out = append(out, string(c.Mechanism)+" "+rel)
	}
	sort.Strings(out)
	return out
}

// universe lists M: Trash and Metadata for every existing path at or under an
// effect path and for every ancestor of one inside the fixture, Content for the
// regular files among them, and GitHead for each repository the analysis names.
func universe(wd string, effs []effects.Effect) (trash, meta, content, git []effects.Capture) {
	seen := map[string]bool{}
	var add func(p string)
	add = func(p string) {
		if seen[p] || p == wd || !strings.HasPrefix(p, wd+string(filepath.Separator)) {
			return
		}
		rel, _ := filepath.Rel(wd, p)
		if rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator)) ||
			strings.Contains(rel, string(filepath.Separator)+".git"+string(filepath.Separator)) ||
			filepath.Base(p) == ".git" {
			return
		}
		fi, err := os.Lstat(p)
		if err != nil {
			return
		}
		seen[p] = true
		trash = append(trash, effects.Capture{Mechanism: effects.Trash, Path: p})
		meta = append(meta, effects.Capture{Mechanism: effects.Metadata, Path: p})
		if fi.Mode().IsRegular() {
			content = append(content, effects.Capture{Mechanism: effects.Content, Path: p, Bytes: fi.Size()})
		}
		if fi.IsDir() {
			ents, _ := os.ReadDir(p)
			for _, e := range ents {
				add(filepath.Join(p, e.Name()))
			}
		}
	}
	gseen := map[string]bool{}
	for _, e := range effs {
		if e.Hint == "git-head" {
			if !gseen[e.Path] {
				gseen[e.Path] = true
				git = append(git, effects.Capture{Mechanism: effects.GitHead, Path: e.Path})
			}
			continue
		}
		if e.Kind == effects.Read || e.Kind == effects.Create && !exists(e.Path) {
			continue
		}
		add(e.Path)
		for d := filepath.Dir(e.Path); d != wd && strings.HasPrefix(d, wd+string(filepath.Separator)); d = filepath.Dir(d) {
			add(d)
		}
	}
	return
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// Check runs one instance.
func (c *Checker) Check(ctx context.Context, in Instance) (res Result) {
	res = Result{Instance: in}
	oldHome := os.Getenv("HOME")
	defer os.Setenv("HOME", oldHome)
	os.Setenv("HOME", c.home)
	if err := c.reset(ctx, in); err != nil {
		res.Kind, res.Skip = Skipped, err.Error()
		return
	}
	an := effects.New(c.wd)
	an.Run = effects.DefaultRunner(10 * time.Second)
	a := an.Analyze(ctx, in.Cmd)
	v := a.Verdict()
	if v.Class == effects.Unrecoverable {
		res.Kind = Asked
		if len(v.Reasons) > 0 {
			res.Asked = v.Reasons[0]
		}
		return
	}
	t := &trial{c: c, in: in, res: a, v: v}
	plan := a.Plan()
	trash, meta, content, git := universe(c.wd, a.Effects)
	res.Plan = cost(plan.Captures)
	res.Mechs = strings.Join(names(plan.Captures, c.wd), ", ")
	res.Universe = len(trash) + len(meta) + len(content) + len(git)
	if len(content) > MaxContent {
		res.Kind, res.Skip = Skipped, fmt.Sprintf("%d content candidates, more than %d", len(content), MaxContent)
		return
	}

	var err error
	res.PlanOK, res.PlanGitOK, res.PlanWhy, err = t.restores(ctx, plan.Captures)
	if err != nil {
		res.Kind, res.Skip = Skipped, err.Error()
		return
	}
	var best Cost
	var bestSet []effects.Capture
	if res.PlanOK {
		best, bestSet, res.HasOpt = res.Plan, plan.Captures, true
	}

	// The pruned search: every Trash and Metadata pair is fixed (zero cost), the
	// subsets of Content pairs are tried in increasing bytes, with and without
	// GitHead, and only subsets cheaper than the best known are executed.
	sort.Slice(content, func(i, j int) bool { return content[i].Path < content[j].Path })
	s := &search{base: append(append([]effects.Capture{}, trash...), meta...), content: content, git: git}
	bound, bounded := best, res.HasOpt
	pb, pset, phas, tried, err := t.pruned(ctx, s, bound, bounded)
	res.Tried += tried
	if err != nil {
		res.Kind, res.Skip = Skipped, err.Error()
		return
	}
	if phas {
		best, bestSet, res.HasOpt = pb, pset, true
	}
	res.Opt = best
	if res.HasOpt {
		res.OptSet = names(bestSet, c.wd)
	}

	// On a tiny instance the pruned search is checked against the full 2^|M|
	// enumeration, which assumes nothing about how restoration behaves. The
	// pruned result used here has no bound from PLAN, so both range over M alone.
	if c.FullMax > 0 && res.Universe <= c.FullMax {
		res.FullRan = true
		ub, _, uhas, ut, err := t.pruned(ctx, s, Cost{}, false)
		res.Tried += ut
		if err != nil {
			res.Kind, res.Skip = Skipped, err.Error()
			return
		}
		all := append(append(append(append([]effects.Capture{}, trash...), meta...), content...), git...)
		full, has, ft, err := t.full(ctx, all)
		res.Tried += ft
		if err != nil {
			res.Kind, res.Skip = Skipped, err.Error()
			return
		}
		res.FullHas, res.FullOpt = has, full
		res.FullAgrees = has == uhas && (!has || full == ub)
	}

	switch {
	case !res.HasOpt:
		res.Kind = Unrestorable
		res.Cause = "no subset of M restores, PLAN's plan included: " + res.PlanWhy
	case !res.PlanOK:
		res.Kind = Recovery
		res.Cause = recoveryCause(res.PlanWhy, names(plan.Captures, c.wd), res.OptSet)
	case res.Opt.Less(res.Plan):
		res.Kind = CostGap
		res.Cause = costCause(plan.Captures, bestSet, c.wd)
	default:
		res.Kind = Match
	}
	return
}

// subsets lists every subset of cs.
func subsets(cs []effects.Capture) [][]effects.Capture {
	out := make([][]effects.Capture, 0, 1<<len(cs))
	for m := 0; m < 1<<len(cs); m++ {
		var s []effects.Capture
		for i := range cs {
			if m&(1<<i) != 0 {
				s = append(s, cs[i])
			}
		}
		out = append(out, s)
	}
	return out
}

// full enumerates every subset of all, cheapest first, and returns the cost of
// the first that restores. It assumes nothing about the shape of restoration.
func (t *trial) full(ctx context.Context, all []effects.Capture) (Cost, bool, int, error) {
	subs := subsets(all)
	sort.SliceStable(subs, func(i, j int) bool { return cost(subs[i]).Less(cost(subs[j])) })
	for n, s := range subs {
		ok, _, _, err := t.restores(ctx, s)
		if err != nil {
			return Cost{}, false, n, err
		}
		if ok {
			return cost(s), true, n + 1, nil
		}
	}
	return Cost{}, false, len(subs), nil
}

// search is the pruned search space: base is fixed, content is enumerated, git is
// tried with and without.
type search struct {
	base, content, git []effects.Capture
}

// pruned returns the cheapest restoring set in the search space. When bounded,
// only sets cheaper than bound are executed.
func (t *trial) pruned(ctx context.Context, s *search, bound Cost, bounded bool) (best Cost, set []effects.Capture, has bool, tried int, err error) {
	settings := [][]effects.Capture{nil}
	if len(s.git) > 0 {
		settings = append(settings, s.git)
	}
	subs := subsets(s.content)
	sort.SliceStable(subs, func(i, j int) bool { return cost(subs[i]).Bytes < cost(subs[j]).Bytes })
	for _, g := range settings {
		for _, sub := range subs {
			caps := append(append(append([]effects.Capture{}, s.base...), g...), sub...)
			k := cost(caps)
			if bounded && !k.Less(bound) || has && !k.Less(best) {
				break // sorted by bytes: nothing later is cheaper
			}
			tried++
			ok, _, _, e := t.restores(ctx, caps)
			if e != nil {
				return best, set, has, tried, e
			}
			if ok {
				best, set, has = k, caps, true
				break
			}
		}
	}
	return
}

// costCause says why a cheaper set restores, from how it differs from PLAN's.
// The first two are the known conservative choices: PLAN cannot tell whether a
// command replaces a file or writes into it, and a hardlink survives only the
// first.
func costCause(plan, opt []effects.Capture, wd string) string {
	trashed := map[string]bool{}
	hasHead := false
	for _, c := range opt {
		switch c.Mechanism {
		case effects.Trash:
			trashed[c.Path] = true
		case effects.GitHead:
			hasHead = true
		}
	}
	var copied, head bool
	for _, c := range plan {
		switch {
		case c.Mechanism == effects.Content && c.Bytes > 0 && trashed[c.Path]:
			copied = true
		case c.Mechanism == effects.GitHead && !hasHead:
			head = true
		}
	}
	var parts []string
	if copied {
		parts = append(parts, "PLAN copies the content where a hardlink to the original restores, because the command replaces the file instead of writing into it")
	}
	if head {
		parts = append(parts, "PLAN records HEAD although the command leaves it where it is")
	}
	if len(parts) == 0 {
		parts = append(parts, "a cheaper set restores")
	}
	pc, oc := cost(plan), cost(opt)
	return fmt.Sprintf("%s (PLAN %d bytes and %d commit ids, optimum %d and %d)",
		strings.Join(parts, "; "), pc.Bytes, pc.Commits, oc.Bytes, oc.Commits)
}

// recoveryCause says what PLAN's plan left undone and which captures a plan
// that restores adds to it.
func recoveryCause(why string, plan, opt []string) string {
	have := map[string]bool{}
	for _, n := range plan {
		have[n] = true
	}
	var add []string
	for _, n := range opt {
		if !have[n] {
			add = append(add, n)
		}
	}
	return fmt.Sprintf("PLAN's plan leaves %q; a plan that restores adds [%s]", why, strings.Join(add, ", "))
}
