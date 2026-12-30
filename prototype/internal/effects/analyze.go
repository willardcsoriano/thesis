package effects

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// Runner executes an argv in a directory and returns its standard output. The
// analyser only ever hands it commands it has proven read-only. A non-zero exit
// status is not an error (grep finding nothing, find hitting a denied directory);
// failing to run, or running out of time, is.
type Runner func(ctx context.Context, wd string, argv []string) ([]byte, error)

// Analyzer analyses command lines against a working directory.
type Analyzer struct {
	WD  string
	Env []string
	// Run resolves run-time targets by executing read-only commands. Nil disables
	// resolution: anything that needs it stays unresolved, and so unrecoverable.
	Run Runner
	// MaxItems caps how many resolved targets one command may expand to.
	MaxItems int
	// MaxLoop caps loop iterations analysed one by one.
	MaxLoop int
	// MaxDepth caps nesting of substitutions, sh -c strings, and wrappers.
	MaxDepth int
	// Compose controls whether transparent wrappers, find -exec/-execdir/-ok/-okdir,
	// xargs, eval, sh/bash/zsh/dash/ksh/ash -c strings, and for-loops are resolved
	// through. False routes each straight to opaque instead of analysing what they
	// run, with every other dispatch path (the per-command rule table, readOnlyForm,
	// &&/pipe/subshell/if/case traversal) left untouched. This isolates how much of
	// the analysis's result comes from composition versus the underlying per-command
	// rule table alone (the adviser's own question).
	Compose bool
}

func New(wd string) *Analyzer {
	return &Analyzer{WD: wd, Env: os.Environ(), MaxItems: 5000, MaxLoop: 300, MaxDepth: 8, Compose: true}
}

// unknownWD stands in for a working directory that cannot be determined (after a
// cd to a computed path). Any effect that depends on it becomes unresolved.
const unknownWD = "\x00unknown-wd"

var (
	errUnknownWD    = errors.New("working directory is unknown")
	errNotResolved  = errors.New("substitution is not provably read-only")
	errNoRunner     = errors.New("resolution is disabled")
	errTooManyItems = errors.New("too many targets")
	// A glob is matched against the disk as it is before the line, so in a directory
	// an earlier part added to or moved into place it would miss what the command
	// finds there.
	errGlobOverChange = errors.New("a glob reads a directory an earlier part of the line changes, so what it matches cannot be listed beforehand")
)

// Analyze parses cmd and derives its effects. It never runs a mutating command.
func (a *Analyzer) Analyze(ctx context.Context, cmd string) *Analysis {
	sc := newScope(a.WD)
	envHazards(a.Env, sc)
	return a.analyzeText(ctx, cmd, sc, 0, nil)
}

// overlay tracks what earlier parts of the same command line have created or
// removed, so later parts see the filesystem as it will be by then.
type pendingDemotion struct {
	root    string // where the moved data was before the line
	written bool
}

type overlay struct {
	// findNamed is set while a command find runs is read, and gathers the files
	// that are there which the command, or one it wraps or gives to a shell,
	// names (see findRun). It is kept here because a shell's text is read by a
	// state of its own, which shares the line's overlay.
	findNamed *[]string

	created map[string]bool // path -> is a directory
	// removed maps a path an earlier part of the line removes or moves away to whether
	// that removal is certain to have happened by now. It is certain only across &&;
	// after a part that may have failed (see mayHaveFailed) it is a possibility, and the
	// path is looked up on disk again, so a later write to it is captured. A creation
	// needs no such care: it is recorded only for a path that did not exist, so if it
	// did not happen the path is still absent and there is nothing there to lose.
	removed map[string]bool
	// recreated holds the creations over a path an earlier part of the line removed.
	// The path existed before the line, so such a creation is doubted like the
	// removal: if the removal failed, what a later part writes there is the original.
	recreated map[string]bool
	// movedFrom maps a path that a move created to the path the data came from. The
	// data exists nowhere else, so a later overwrite or removal of the destination
	// destroys it, and the move can no longer be undone by moving back.
	movedFrom map[string]string
	// origin maps the same paths to where that data was before the line's first move
	// of it. It is fixed when the move is recorded: walking movedFrom back instead
	// reads a name the line has since reused for another file as part of the chain,
	// and then the wrong file is the one captured (#507).
	origin map[string]string
	// shares maps a path that a demoted move left holding the inode of a file the line
	// removed to that file. The removal is captured by hardlink, so a write to the path
	// goes through the inode the capture holds and the file needs its bytes kept (#403).
	shares map[string]string
	// lost maps a path that a removal ended the move at, to the file the move came
	// from. If the removal may not have run (see doubt), the path still holds the
	// inode the source's capture holds, which becomes a share.
	lost map[string]string
	// pending holds demotions of moves that are not in this analysis's effect list: a
	// shell the line starts analyses its text on its own, so a write there cannot reach
	// the move before the lists are merged. settle applies them then.
	pending []pendingDemotion
	// touched holds existing paths whose times an earlier part of the line changed
	// and nothing else (touch, an rsync that transfers no content). Times are not captured or restored, so this changes
	// no plan; it tells a later tool that compares times (rsync -u, its quick check)
	// that it will not see the tree as it is now.
	touched map[string]bool
	// links holds the paths an earlier part of the line made into a symlink or a hard
	// link (ln, cp -s, a copy or move of a link, an rsync or an archive that may
	// extract one), keyed by linkKey. Such a link is not on disk when the line is
	// analysed, so nothing resolves it: a write through it is recorded at the path as
	// written, not at the file it reaches, and undo deletes or fails to restore that
	// file (#257). The analysis asks about anything that reads or changes a path
	// through one (see throughLink).
	links map[string]bool
	// madeEmpty holds the directories mkdir made and nothing since has replaced: empty
	// when made, so all that is in one is what the overlay says the line put there.
	// A directory made any other way (cp -r, mv, rsync, tar) has contents no listing
	// shows beforehand, so rmdir cannot decide whether it is empty (#258).
	madeEmpty map[string]bool
	// maybeMade holds the created paths whose creation may not have run, because a part
	// that may have failed came after it: a directory they sit in may still be empty.
	maybeMade map[string]bool
	// made lists the paths the line created, in order, so that the ones a part that
	// may not run created can be told afterwards (see onCondition).
	made []string
	// unrun holds the created paths whose creation may not have run: behind && or ||,
	// in a branch, in a loop body. Such a name may be a directory when a later command
	// reaches it, or nothing at all (#604).
	unrun map[string]bool
	// vacated holds the names a move put data at that the line has since moved
	// away or removed. movedFrom keeps them, for walking the chain and in case the
	// removal did not run, so what a later change under such a name reaches cannot
	// be told: it asks (#507).
	vacated map[string]bool
	// madeThenRemoved is set when rmdir removes a folder the line made, and
	// movedUnseen when a move takes a folder that is not on disk yet. A folder moved
	// twice shows nothing under its new name, so a later move out of it records no
	// effect; with a removal of a folder the line made in the same line, the loss
	// is not asked about, so the pair asks, whichever comes first (#258).
	madeThenRemoved bool
	movedUnseen     bool
	// through holds the symlinks an earlier part of the line wrote through (a copy or
	// an rsync into a link to a directory). Its effects are recorded under the
	// directory the link leads to, so a later part naming the same files by the link's
	// name would look for them where they are not.
	through map[string]bool
	// declinable holds the names an rm that asks first (-i, -I) removed. It exits 0
	// when the answer is no, so a later part may still find the file there (#560).
	declinable map[string]bool
}

func newOverlay() *overlay {
	return &overlay{created: map[string]bool{}, removed: map[string]bool{}, recreated: map[string]bool{}, movedFrom: map[string]string{}, origin: map[string]string{}, shares: map[string]string{}, lost: map[string]string{}, touched: map[string]bool{}, links: map[string]bool{}, vacated: map[string]bool{}, madeEmpty: map[string]bool{}, maybeMade: map[string]bool{}, unrun: map[string]bool{}, through: map[string]bool{}, declinable: map[string]bool{}}
}

// unmade reports whether a name o holds as made by the line is gone in n. A
// reading that removes one would otherwise be dropped with that removal, and what a
// later part moves or links to the name would read as written over the line's own
// file.
func (o *overlay) unmade(n *overlay) bool {
	for p := range o.created {
		if _, ok := n.created[p]; !ok {
			return true
		}
	}
	return false
}

// sameNames reports whether o and n agree on what each name stands for.
func (o *overlay) sameNames(n *overlay) bool {
	return maps.Equal(o.movedFrom, n.movedFrom) && maps.Equal(o.origin, n.origin) && maps.Equal(o.shares, n.shares) &&
		maps.Equal(o.links, n.links) && maps.Equal(o.madeEmpty, n.madeEmpty)
}

func (o *overlay) clone() *overlay {
	n := newOverlay()
	for k, v := range o.created {
		n.created[k] = v
	}
	for k, v := range o.removed {
		n.removed[k] = v
	}
	for k, v := range o.recreated {
		n.recreated[k] = v
	}
	for k, v := range o.links {
		n.links[k] = v
	}
	for k, v := range o.vacated {
		n.vacated[k] = v
	}
	for k, v := range o.madeEmpty {
		n.madeEmpty[k] = v
	}
	for k, v := range o.maybeMade {
		n.maybeMade[k] = v
	}
	n.made = slices.Clone(o.made)
	for k, v := range o.unrun {
		n.unrun[k] = v
	}
	for k, v := range o.movedFrom {
		n.movedFrom[k] = v
	}
	for k, v := range o.origin {
		n.origin[k] = v
	}
	for k, v := range o.shares {
		n.shares[k] = v
	}
	for k, v := range o.lost {
		n.lost[k] = v
	}
	n.pending = append(n.pending, o.pending...)
	for k, v := range o.touched {
		n.touched[k] = v
	}
	for k, v := range o.through {
		n.through[k] = v
	}
	for k, v := range o.declinable {
		n.declinable[k] = v
	}
	n.madeThenRemoved, n.movedUnseen = o.madeThenRemoved, o.movedUnseen
	return n
}

// doubt makes every removal so far, and every creation over a removed path, a
// possibility rather than a fact, and marks every other creation as one that may not
// have run.
func (o *overlay) doubt() {
	for dst, src := range o.lost {
		// The removal that ended the move may not have run: the new name may still
		// hold the inode the source's capture holds.
		o.shares[dst] = src
		delete(o.lost, dst)
	}
	for p := range o.created {
		o.maybeMade[p] = true
	}
	for p := range o.removed {
		o.removed[p] = false
	}
	for p := range o.recreated {
		delete(o.created, p)
		delete(o.madeEmpty, p)
		delete(o.maybeMade, p)
		delete(o.recreated, p)
	}
}

// madeAt reports whether an earlier part of the line created p, and whether as a
// directory. The overlay is keyed by canonSpelling, so a file made through one
// spelling is found through another (#474).
func (o *overlay) madeAt(p string) (dir, ok bool) {
	if len(o.created) == 0 {
		return false, false
	}
	dir, ok = o.created[canonSpelling(p)]
	return dir, ok
}

// wasRemoved reports whether an earlier part of the line removed p or a directory
// above it, certainly or possibly.
func (o *overlay) wasRemoved(p string) bool {
	if len(o.removed) == 0 {
		return false
	}
	for q := canonSpelling(p); ; q = filepath.Dir(q) {
		if _, ok := o.removed[q]; ok {
			return true
		}
		if q == "/" || q == "." {
			return false
		}
	}
}

// removedUnder reports whether p, or a directory above it, is certainly gone.
func (o *overlay) removedUnder(p string) bool {
	if len(o.removed) == 0 {
		return false
	}
	for q := canonSpelling(p); ; q = filepath.Dir(q) {
		if o.removed[q] {
			return true
		}
		if q == "/" || q == "." {
			return false
		}
	}
}

func (a *Analyzer) analyzeText(ctx context.Context, text string, sc *scope, depth int, virt *overlay) *Analysis {
	an := &Analysis{}
	if depth > a.MaxDepth {
		an.Issues = append(an.Issues, Issue{IssueOpaque, text, "nested too deeply to analyse"})
		return an
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(text), "")
	if err != nil {
		an.Issues = append(an.Issues, Issue{IssueOpaque, text, "does not parse as shell: " + err.Error()})
		return an
	}
	if virt == nil {
		virt = newOverlay()
	}
	st := &state{a: a, ctx: ctx, src: text, an: an, depth: depth, substs: map[*syntax.CmdSubst]*Analysis{}, virt: virt}
	// A script inside another is a child shell, or an eval taken for one: see
	// onCondition.
	n := len(virt.made)
	st.plain = depth == 0 && plainLine(f.Stmts, false)
	st.askPromptExpansions(f)
	st.askTracePrompts(f)
	st.stmts(f.Stmts, sc)
	if depth > 0 {
		st.unsureSince(n)
	}
	if depth == 0 && virt.madeThenRemoved && virt.movedUnseen {
		st.issue(IssueUnresolved, text, "removes a folder the line made and moves a folder that is not on disk yet; a folder moved twice shows nothing under its new name, so what a later move takes out of it is not recorded")
	}
	if depth == 0 {
		// A script inside another hands its jobs up (Analysis.merge); the enclosing
		// line decides what runs at the same time as them.
		st.racingJobs()
	}
	return an
}

// scope is the shell state the analysis follows: the working directory and the
// variables (assign.go has how each builtin changes them). A variable is in at most
// one of vars (known value), unset (known unset), and unknown; in none, it has the
// environment's value.
type scope struct {
	wd      string
	vars    map[string]string
	unset   map[string]bool
	unknown map[string]unknownKind
	// everything is set once any variable may have changed unseen (a nameref, an
	// arithmetic evaluation that may assign anything): no variable is known.
	everything bool
	// fixed holds names whose later assignments store something other than the value
	// assigned: 'i' for the integer attribute, 'c' for case conversion or readonly.
	fixed map[string]byte
	// funcs holds the names of functions the line (or the environment) defines.
	funcs map[string]bool
	// envUnknown is set for a command run with an environment cleared or reset (env
	// -i, sudo): a variable the line did not give it a value is not known.
	envUnknown bool
	// changed says why the shell no longer expands or finds commands as the analysis
	// models (shopt, set -f, PATH); every later command is unresolved.
	changed string
	// cded records a cd since the start of the construct being analysed. If what
	// follows may run after that cd failed, the directory is unknown (mayHaveFailed).
	cded bool
}

func newScope(wd string) *scope {
	return &scope{wd: wd, vars: map[string]string{}, unset: map[string]bool{},
		unknown: map[string]unknownKind{"OLDPWD": unknownAny}, fixed: map[string]byte{}, funcs: map[string]bool{}}
}

// join sets s to what is known after one of alts ran, without knowing which: a
// variable or working directory on which they disagree is unknown afterwards, so a
// command that uses it asks.
func (s *scope) join(alts ...*scope) {
	first := alts[0]
	wd, cded := first.wd, false
	names := map[string]bool{}
	n := &scope{vars: map[string]string{}, unset: map[string]bool{}, unknown: map[string]unknownKind{},
		fixed: map[string]byte{}, funcs: map[string]bool{}}
	for _, a := range alts {
		if a.wd != wd {
			wd = unknownWD
		}
		cded = cded || a.cded
		n.everything = n.everything || a.everything
		n.envUnknown = n.envUnknown || a.envUnknown
		if n.changed == "" {
			n.changed = a.changed
		}
		for k := range a.vars {
			names[k] = true
		}
		for k := range a.unset {
			names[k] = true
		}
		for k := range a.unknown {
			names[k] = true
		}
		for k, v := range a.fixed {
			if n.fixed[k] != 'i' {
				n.fixed[k] = v
			}
		}
		for k := range a.funcs {
			n.funcs[k] = true
		}
	}
	type state struct {
		v    string
		in   bool
		gone bool
		kind unknownKind
	}
	at := func(a *scope, k string) state {
		v, in := a.vars[k]
		return state{v, in, a.unset[k], a.unknown[k]}
	}
	for k := range names {
		s0 := at(first, k)
		same, ints := true, true
		for _, a := range alts {
			sa := at(a, k)
			same = same && sa == s0
			ints = ints && (sa.kind == unknownInt || sa.in && isInteger(sa.v))
		}
		switch {
		case !same && ints:
			n.unknown[k] = unknownInt
		case !same:
			n.unknown[k] = unknownAny
		case s0.in:
			n.vars[k] = s0.v
		case s0.gone:
			n.unset[k] = true
		case s0.kind != 0:
			n.unknown[k] = s0.kind
		}
	}
	s.wd, s.vars, s.unset, s.unknown, s.cded = wd, n.vars, n.unset, n.unknown, cded
	s.everything, s.fixed, s.funcs, s.changed = n.everything, n.fixed, n.funcs, n.changed
	s.envUnknown = n.envUnknown
}

// fresh runs f with the record of cd commands cleared and then restores it. A failure
// point inside f concerns only the cd commands in f: a cd before f either succeeded,
// since f runs only after it, or was already doubted at an earlier failure point.
func (s *scope) fresh(f func()) {
	before := s.cded
	s.cded = false
	f()
	s.cded = s.cded || before
}

func (s *scope) clone() *scope {
	n := &scope{wd: s.wd, cded: s.cded, everything: s.everything, changed: s.changed, envUnknown: s.envUnknown,
		vars: make(map[string]string, len(s.vars)), unset: make(map[string]bool, len(s.unset)),
		unknown: make(map[string]unknownKind, len(s.unknown)), fixed: make(map[string]byte, len(s.fixed)),
		funcs: make(map[string]bool, len(s.funcs))}
	for k, v := range s.vars {
		n.vars[k] = v
	}
	for k := range s.unset {
		n.unset[k] = true
	}
	for k, v := range s.unknown {
		n.unknown[k] = v
	}
	for k, v := range s.fixed {
		n.fixed[k] = v
	}
	for k := range s.funcs {
		n.funcs[k] = true
	}
	return n
}

// set gives k a known value. Callers that assign as the shell does go through
// state.assign, which also applies the attributes the line gave k.
func (s *scope) set(k, v string) { s.vars[k] = v; delete(s.unset, k); delete(s.unknown, k) }

// touchesVar reports whether the line has set, unset or made unknown variable k,
// so its value differs from the environment the analysis runs with.
func (s *scope) touchesVar(k string) bool {
	_, set := s.vars[k]
	_, unknown := s.unknown[k]
	return set || unknown || s.unset[k]
}

// envDiffers reports whether a command run in s may see an environment other than
// the analysis's own in any of names or any variable starting with one of prefixes:
// the line set, unset or lost track of one, cleared or reset the environment (env
// -i, sudo), or may have changed any variable unseen.
func (s *scope) envDiffers(names []string, prefixes ...string) bool {
	if s.envUnknown || s.everything {
		return true
	}
	for _, k := range names {
		if s.touchesVar(k) {
			return true
		}
	}
	has := func(k string) bool {
		for _, p := range prefixes {
			if strings.HasPrefix(k, p) {
				return true
			}
		}
		return false
	}
	for k := range s.vars {
		if has(k) {
			return true
		}
	}
	for k := range s.unknown {
		if has(k) {
			return true
		}
	}
	for k := range s.unset {
		if has(k) {
			return true
		}
	}
	return false
}

// drop makes k unset, as `unset k` does. A variable whose value is not known is
// forgotten instead (assign.go).
func (s *scope) drop(k string) { delete(s.vars, k); delete(s.unknown, k); s.unset[k] = true }

type pipeCtx struct {
	stages []*syntax.Stmt
	idx    int
}

type state struct {
	// plain is set when the whole line is plainLine, so its child shells run to their
	// ends (#620).
	plain bool

	// globOverChange is set while expanding words when a glob reads a directory
	// whose names an earlier part of the line changed (see expand).
	globOverChange bool
	// globBeforeLine turns that check off for an expansion that only classifies a
	// command whose words were already expanded at the right point.
	globBeforeLine bool
	// globDirs are the directories the last expansion listed to match a glob. A
	// command whose words came from them acts on names a part running at the same
	// time may add or take away (#481).
	globDirs []string
	a        *Analyzer
	ctx      context.Context
	src      string
	an       *Analysis
	depth    int
	substs   map[*syntax.CmdSubst]*Analysis
	virt     *overlay
	// fed is set while interpreting a command whose standard input the line supplies.
	fed bool
}

// copyRead is a copy that listed what it creates from the tree at root as the
// analysis knew it, and so cannot know what a part running at the same time adds.
type copyRead struct {
	c         *call
	roots     []string
	byContent bool
}

// mark is a position in the analysis: how many effects, copies and touches there
// were. Parts that run at the same time are the ranges between marks.
type mark struct{ effects, reads, touches int }

func (st *state) mark() mark {
	return mark{len(st.an.Effects), len(st.an.reads), len(st.an.touches)}
}

// bgJob is a command that continues while what follows runs (cmd &, coproc, a
// process substitution): the copies it made, and where what runs at the same time as
// it begins.
type bgJob struct {
	reads []copyRead
	end   mark
}

// job records the copies made since m as a command that keeps running.
func (st *state) job(m mark) {
	if reads := st.an.reads[m.reads:]; len(reads) > 0 {
		st.an.jobs = append(st.an.jobs, bgJob{reads: reads[:len(reads):len(reads)], end: st.mark()})
	}
}

// touch notes that an earlier part of the line changed the times of the existing
// path p and nothing else.
func (st *state) touch(p string) {
	st.virt.touched[p] = true
	st.an.touches = append(st.an.touches, p)
}

func (st *state) child(depth int) *state {
	return &state{a: st.a, ctx: st.ctx, src: st.src, an: &Analysis{}, depth: depth, substs: st.substs, virt: st.virt, fed: st.fed}
}

func (st *state) text(n syntax.Node) string {
	s, e := int(n.Pos().Offset()), int(n.End().Offset())
	if s < 0 || e > len(st.src) || s > e {
		return ""
	}
	return st.src[s:e]
}

func (st *state) issue(k IssueKind, src, why string) {
	st.an.Issues = append(st.an.Issues, Issue{Kind: k, Source: src, Reason: why})
}

// mayHaveFailed is applied where what follows can run although something before it
// failed: after ; or a newline, on the right of ||, after a negated command, between
// pipeline stages, in an else branch, between loop passes. The analysis otherwise
// reads the line as if every part succeeded. A removal before this point may not have
// happened, so it becomes a possibility (overlay.doubt), and a cd may have failed and
// left the shell where it was, so the working directory is unknown and later commands
// that depend on it ask.
func (st *state) mayHaveFailed(sc *scope) {
	st.virt.doubt()
	if sc.cded {
		sc.wd = unknownWD
		sc.forget("OLDPWD")
	}
}

func (st *state) stmts(list []*syntax.Stmt, sc *scope) {
	sc.fresh(func() {
		for i, s := range list {
			if i > 0 && !guarded(list[i-1]) {
				st.mayHaveFailed(sc)
			}
			st.stmt(s, sc, nil)
		}
	})
}

// onCondition runs f, which analyses a part of the line that may not run, and marks
// what that part created, so that a later command does not take it for certain
// (#604). Inside the part itself it is certain.
//
// A child shell is such a part as well, to what is outside it: an exit, or a failure
// under set -e, ends only the child, and the line carries on without what it did
// not get to make.
func (st *state) onCondition(f func()) {
	defer st.unsureSince(len(st.virt.made))
	f()
}

// plainCommands print nothing through the shell, and none of them can end it.
var plainCommands = strings.Fields(`cp ln mkdir mv rm rmdir touch true false`)

// plainLine reports whether list is only calls of plainCommands with words taken as
// written and no redirects, in child shells or not. Nothing on such a line can set an
// option, a limit or an output that would end a child shell before its last step.
//
// In a child shell (child) only the calls makesNoFolderUnseen takes count: any other
// can fail and leave a folder unmade that would be taken as made (#641, #642).
func plainLine(list []*syntax.Stmt, child bool) bool {
	for _, s := range list {
		if s.Negated || s.Background || s.Coprocess || len(s.Redirs) > 0 {
			return false
		}
		switch x := s.Cmd.(type) {
		case *syntax.Subshell:
			if !plainLine(x.Stmts, true) {
				return false
			}
		case *syntax.CallExpr:
			if len(x.Assigns) > 0 || len(x.Args) == 0 || !slices.Contains(plainCommands, x.Args[0].Lit()) ||
				slices.ContainsFunc(x.Args, func(w *syntax.Word) bool { return !asWritten(w.Parts) }) ||
				child && !makesNoFolderUnseen(x.Args) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// makesNoFolderUnseen reports whether the call args is a mkdir or a cp that cannot be
// refused as a whole, so what it leaves unmade is followed: no word is or can expand to
// an option, and every path is written in its clean form, since new/. or x/../new read
// as new where mkdir refuses them.
func makesNoFolderUnseen(args []*syntax.Word) bool {
	if name := args[0].Lit(); name != "mkdir" && name != "cp" {
		return false
	}
	return !slices.ContainsFunc(args[1:], func(w *syntax.Word) bool {
		s := staticWord(w)
		return strings.IndexAny(s, "-{*?[") == 0 || s != filepath.Clean(s)
	})
}

// asWritten reports whether a word's parts hold no expansion, one of which can end the
// shell, as ${x?} can. A glob cannot here: failglob is set only by shopt, which plainLine
// refuses, or by the environment, which already asks.
func asWritten(parts []syntax.WordPart) bool {
	for _, p := range parts {
		switch x := p.(type) {
		case *syntax.Lit, *syntax.SglQuoted:
		case *syntax.DblQuoted:
			if !asWritten(x.Parts) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// unsureSince marks what was created since virt.made had n entries as possibly never
// created.
func (st *state) unsureSince(n int) {
	for _, p := range st.virt.made[n:] {
		st.virt.unrun[p] = true
	}
}

// sure takes back the marks on dirs made since virt.made had n entries, also from any
// onCondition around this one.
func (st *state) sure(dirs []string, n int) {
	for _, d := range dirs {
		delete(st.virt.unrun, d)
		st.virt.made = append(st.virt.made[:n], slices.DeleteFunc(st.virt.made[n:], func(p string) bool { return p == d })...)
	}
}

// remadeFolder returns d when the two parts of an && chain are `rm d && mkdir d` and d
// is a folder before the line: however far the chain gets, a folder is at d, the old
// one or the new one.
func (st *state) remadeFolder(rm, mkdir *syntax.Stmt, sc *scope) string {
	name := soleOperand(rm, "rm", nil)
	plain := func(o string) bool {
		return o == "--parents" || o == "--verbose" || strings.Trim(o[1:], "pv") == ""
	}
	if name == "" || soleOperand(mkdir, "mkdir", plain) != name {
		return ""
	}
	d := canonSpelling(absIn(sc, name))
	if st.virt.wasRemoved(d) || st.virt.unrun[d] { // sure must clear no earlier mark
		return ""
	}
	if fi, err := os.Lstat(d); err != nil || !fi.IsDir() {
		return ""
	}
	return d
}

// soleOperand returns the one operand of the plain command s, run by the name cmd, or
// "" when s is anything more or an operand is not literal. With a nil plain any option
// and redirect is taken; otherwise each option must pass plain and s may redirect
// nothing.
func soleOperand(s *syntax.Stmt, cmd string, plain func(string) bool) string {
	x, ok := s.Cmd.(*syntax.CallExpr)
	if !ok || s.Negated || s.Background || len(x.Assigns) > 0 || len(x.Args) < 2 || x.Args[0].Lit() != cmd {
		return ""
	}
	if plain != nil && len(s.Redirs) > 0 {
		return ""
	}
	operand := ""
	for _, w := range x.Args[1:] {
		switch v := w.Lit(); {
		case v == "" || strings.ContainsAny(v, `*?[{~\`):
			return ""
		case strings.HasPrefix(v, "-"):
			if plain != nil && !plain(v) {
				return ""
			}
		case operand != "":
			return ""
		default:
			operand = v
		}
	}
	return operand
}

// guarded reports whether what follows s runs only if s succeeded, as after
// `cd dir || exit`.
func guarded(s *syntax.Stmt) bool {
	b, ok := s.Cmd.(*syntax.BinaryCmd)
	return ok && !s.Negated && !s.Background && b.Op == syntax.OrStmt && exits(b.Y)
}

// exits reports whether s ends the shell, as `exit` or a block ending in it does.
// `return` is not counted: outside a function it fails and the shell carries on.
func exits(s *syntax.Stmt) bool {
	if s.Negated || s.Background {
		return false
	}
	switch x := s.Cmd.(type) {
	case *syntax.CallExpr:
		return len(x.Args) > 0 && x.Args[0].Lit() == "exit"
	case *syntax.Block:
		return len(x.Stmts) > 0 && exits(x.Stmts[len(x.Stmts)-1])
	}
	return false
}

func (st *state) stmt(s *syntax.Stmt, sc *scope, pc *pipeCtx) {
	if sc.changed != "" {
		st.issue(IssueUnresolved, st.text(s), sc.changed)
		return
	}
	st.askTracePromptHeld(s, sc)
	fed := st.fed
	st.fed = fed || readsStdinElsewhere(s) || pc != nil && pc.idx > 0
	defer func() { st.fed = fed }()
	if s.Background {
		m := st.mark()
		defer st.job(m)
		defer st.unsureSince(len(st.virt.made))
	}
	st.preAssign(s, sc)
	for _, r := range s.Redirs {
		st.redirect(r, sc)
	}
	switch x := s.Cmd.(type) {
	case nil:
	case *syntax.CallExpr:
		st.call(x, sc, pc)
	case *syntax.BinaryCmd:
		switch x.Op {
		case syntax.Pipe, syntax.PipeAll:
			// Every stage runs in a subshell, at the same time as the others, and any
			// of them may fail.
			stages := flattenPipe(x)
			marks := make([]mark, len(stages)+1)
			starts := make([]int, len(stages)+1)
			for i, stage := range stages {
				if i > 0 {
					st.virt.doubt()
				}
				marks[i] = st.mark()
				starts[i] = marks[i].effects
				st.onCondition(func() { st.stmt(stage, sc.clone(), &pipeCtx{stages: stages, idx: i}) })
			}
			marks[len(stages)] = st.mark()
			starts[len(stages)] = marks[len(stages)].effects
			st.racingMoves(starts)
			st.racingCopies(marks)
			st.virt.doubt()
		case syntax.OrStmt:
			sc.fresh(func() {
				st.stmt(x.X, sc, nil)
				if exits(x.Y) {
					return // what follows runs only if X succeeded
				}
				y := sc.clone()
				st.mayHaveFailed(y) // Y runs only if X failed
				st.onCondition(func() { st.stmt(x.Y, y, nil) })
				sc.join(sc.clone(), y)
				st.virt.doubt() // Y's removals happened only if X failed
			})
		default: // &&
			// Each part runs only if every part before it succeeded, so it is analysed
			// from the state they leave; what follows the chain may come after any
			// of them stopped it, so it gets the join of the states after each part.
			parts := append(andChain(x.X), andChain(x.Y)...)
			run := sc.clone()
			var remade []string
			part := func(i int) {
				if !s.Background && i+1 < len(parts) {
					if d := st.remadeFolder(parts[i], parts[i+1], run); d != "" {
						remade = append(remade, d)
					}
				}
				st.stmt(parts[i], run, nil)
			}
			n := len(st.virt.made)
			part(0)
			alts := []*scope{run.clone()}
			st.onCondition(func() {
				for i := 1; i < len(parts); i++ {
					part(i)
					alts = append(alts, run.clone())
				}
			})
			st.sure(remade, n)
			sc.join(alts...)
		}
	case *syntax.Subshell:
		// What a child shell makes is as certain as the same steps in braces, unless
		// one of them can end the child early (#620).
		run := func() { st.stmts(x.Stmts, sc.clone()) }
		if st.plain {
			run()
		} else {
			st.onCondition(run)
		}
	case *syntax.Block:
		st.stmts(x.Stmts, sc)
	case *syntax.IfClause:
		st.ifClause(x, sc)
		st.virt.doubt()
	case *syntax.WhileClause:
		// `producer | while read v; do ...; done` binds v to each record the producer
		// gives, when the producer can be resolved (whileread.go).
		st.askLoopLeft(st.text(s), x.Cond, x.Do)
		if !x.Until && st.a.Compose && pc != nil && pc.idx > 0 && !readsStdinElsewhere(s) && st.whileRead(x, sc, pc, st.text(s)) {
			break
		}
		st.stmts(x.Cond, sc)
		// The condition runs again after every pass, in what the body left behind: a
		// link it made, a folder it moved, a variable it changed (#569).
		st.loopBody(x.Do, sc, nil)
		if holdsLoop(x.Cond) {
			// Reading it again would analyse it three times over at every depth.
			st.issue(IssueUnfollowed, st.text(s), whyLoopInCondition)
		} else {
			// The condition is read again however the body may leave: a continue comes back to
			// it with what the body changed (#576). Only what it would do is wanted. The
			// condition may be skipped or fail, so the names stay as the body left them:
			// taking a move in it for done would hide the loss of the file still under the old
			// name.
			kept, inner := st.virt.clone(), sc.clone()
			st.stmts(x.Cond, inner)
			// A variable or folder it would change may or may not have changed. What
			// a file name would then stand for cannot be carried either way, so ask.
			sc.join(sc.clone(), inner)
			if !kept.sameNames(st.virt) || kept.unmade(st.virt) {
				st.askOnce("reads a loop condition again that changes what a name stands for, so what it reaches is not known beforehand")
			}
			kept.pending, kept.madeThenRemoved, kept.movedUnseen = st.virt.pending, st.virt.madeThenRemoved, st.virt.movedUnseen
			*st.virt = *kept
		}
	case *syntax.ForClause:
		if !st.a.Compose {
			st.issue(IssueOpaque, st.text(s), "composition disabled (ablation): loop body not expanded")
			return
		}
		st.askLoopLeft(st.text(s), nil, x.Do)
		st.forLoop(x, sc)
	case *syntax.CaseClause:
		st.collectNode(x.Word, sc)
		alts := []*scope{sc.clone()} // no pattern matched
		// in is what an item may start from: the state before the case, joined with the
		// end of every earlier item that does not stop there (`;&` runs the next item,
		// `;;&` and `;|` go on testing patterns), so a cd in one reaches the other (#542).
		in := sc.clone()
		for _, it := range x.Items {
			for _, p := range it.Patterns {
				st.collectNode(p, in)
			}
			b := in.clone()
			st.onCondition(func() { st.stmts(it.Stmts, b) })
			alts = append(alts, b)
			if it.Op != syntax.Break {
				in.join(in.clone(), b)
			}
		}
		sc.join(alts...)
		st.virt.doubt()
	case *syntax.TimeClause:
		if x.Stmt != nil {
			st.stmt(x.Stmt, sc, pc)
		}
	case *syntax.CoprocClause:
		m := st.mark()
		st.onCondition(func() { st.stmt(x.Stmt, sc.clone(), nil) })
		st.job(m) // it runs on while what follows does
		name := "COPROC"
		if x.Name != nil {
			if n := x.Name.Lit(); n != "" {
				name = n
			} else {
				sc.everything = true
			}
		}
		sc.forget(name)
		sc.forgetInt(name + "_PID")
	case *syntax.DeclClause:
		st.declClause(x, sc)
	case *syntax.TestClause, *syntax.ArithmCmd, *syntax.LetClause:
		st.collectNode(x, sc)
	case *syntax.FuncDecl:
		// A definition runs nothing. A later call to it is opaque (dispatch).
		if b := x.Body; b != nil && (b.Negated || b.Background || isList(b.Cmd)) {
			// Bash takes only the compound command as the body. The parser takes a
			// list after it as part of the body, as in `f() { rm a; } && f`, so the
			// call that follows would never be seen.
			st.issue(IssueOpaque, st.text(s), "a function definition is followed by a list, which bash reads differently from the parser")
			return
		}
		if x.Name != nil {
			sc.funcs[x.Name.Value] = true
		}
	default:
		st.issue(IssueOpaque, st.text(s), fmt.Sprintf("unsupported construct %T", x))
	}
	if s.Negated {
		st.mayHaveFailed(sc) // `! A && B` runs B when A failed
	}
}

// racingMoves handles the stages of a pipeline running at the same time: an earlier
// stage may overwrite or remove the destination of a later stage's move after the move,
// destroying the moved data, which the stage-by-stage walk (where destroyMoved sees
// only what comes later) does not see. Such a move is demoted to a captured removal of
// its source, as destroyMoved does in the other order. starts[i] is the index of stage
// i's first effect, and starts[len] the end.
func (st *state) racingMoves(starts []int) {
	for j := 1; j+1 < len(starts); j++ {
		for _, mv := range st.an.Effects[starts[j]:starts[j+1]] {
			if mv.Kind != Remove || mv.MovedTo == "" {
				continue
			}
			hit, written := false, false
			dst := canonSpelling(mv.MovedTo)
			for _, e := range st.an.Effects[starts[0]:starts[j]] {
				if e.Kind != Write && e.Kind != Remove || e.Hint != "" {
					continue
				}
				if ep := canonSpelling(e.Path); ep == dst || strings.HasPrefix(dst, ep+"/") {
					hit = true
					written = written || e.Kind == Write && ep == dst
				}
			}
			if hit {
				st.demoteMove(mv.Path, mv.MovedTo, written)
			}
		}
	}
}

// racingCopies handles the stages of a pipeline running at the same time: a copy in
// one stage lists what it creates from the disk before the line, so a path another
// stage adds under its source, which may or may not be copied, is created unlisted
// and left behind by undo (#253). The walk in text order sees only what an earlier
// part changed, which copyReadsChangedTree already refuses. marks[i] is where stage i
// begins, with the end of the last at the last index.
func (st *state) racingCopies(marks []mark) {
	for j := 0; j+1 < len(marks); j++ {
		for _, r := range st.an.reads[marks[j].reads:marks[j+1].reads] {
			for k := 0; k+1 < len(marks); k++ {
				if k != j && st.racesWith(r, st.an.Effects[marks[k].effects:marks[k+1].effects], st.an.touches[marks[k].touches:marks[k+1].touches]) {
					st.unresolved(r.c, "a copy runs at the same time as another stage of the pipeline that changes the tree it copies, so what it copies cannot be listed beforehand")
					break
				}
			}
		}
	}
}

// racesWith reports whether any of effects, which run at the same time as the copy
// r, adds under the tree r copies, or for a copy that chooses by content (rsync)
// changes it in any way (see copyReadsChangedTree). touches are the existing paths
// whose times those parts change: no effect, but rsync's quick check compares times.
// Git's write of its index is left out, as in copyReadsChangedTree: every command
// that makes one asks on a line with another part, and keeping its copies from being
// listed would only leave more unrestored (#606).
func (st *state) racesWith(r copyRead, effects []Effect, touches []string) bool {
	under := underAny(r.roots)
	if r.byContent {
		for _, p := range touches {
			if under(p) {
				return true
			}
		}
	}
	for _, e := range effects {
		if e.GitIndex {
			continue
		}
		switch e.Kind {
		case Create:
			if under(e.Path) {
				return true
			}
		case Write, Remove, Meta:
			if r.byContent && under(e.Path) {
				return true
			}
		}
	}
	return false
}

// racingJobs does the same for each command sent to the background (cmd &): it runs
// while everything after it in the line does, so an effect after it races its copies.
func (st *state) racingJobs() {
	for _, j := range st.an.jobs {
		for _, r := range j.reads {
			if st.racesWith(r, st.an.Effects[j.end.effects:], st.an.touches[j.end.touches:]) {
				st.unresolved(r.c, "a copy in a job sent to the background runs at the same time as what follows, which changes the tree it copies, so what it copies cannot be listed beforehand")
			}
		}
	}
}

// readsStdinElsewhere reports whether s redirects its standard input, so that a loop
// in a pipeline does not read the pipe.
func readsStdinElsewhere(s *syntax.Stmt) bool {
	for _, r := range s.Redirs {
		switch r.Op {
		case syntax.RdrIn, syntax.RdrInOut, syntax.DplIn, syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
			return true
		}
	}
	return false
}

// isList reports whether a command joins others with &&, || or a pipe.
func isList(c syntax.Command) bool {
	_, ok := c.(*syntax.BinaryCmd)
	return ok
}

// andChain flattens a && b && c, which parses as (a && b) && c, into its parts.
func andChain(s *syntax.Stmt) []*syntax.Stmt {
	b, ok := s.Cmd.(*syntax.BinaryCmd)
	if !ok || b.Op != syntax.AndStmt || s.Negated || s.Background || len(s.Redirs) > 0 {
		return []*syntax.Stmt{s}
	}
	return append(andChain(b.X), andChain(b.Y)...)
}

func flattenPipe(b *syntax.BinaryCmd) []*syntax.Stmt {
	var out []*syntax.Stmt
	var walk func(s *syntax.Stmt)
	walk = func(s *syntax.Stmt) {
		if bc, ok := s.Cmd.(*syntax.BinaryCmd); ok && (bc.Op == syntax.Pipe || bc.Op == syntax.PipeAll) && len(s.Redirs) == 0 {
			walk(bc.X)
			walk(bc.Y)
			return
		}
		out = append(out, s)
	}
	walk(b.X)
	walk(b.Y)
	return out
}

// ifClause analyses each branch from the state its condition leaves, and joins the
// branches afterwards, since which one ran is not known. A branch's assignments and
// cd commands outlive it, as they do in the shell.
func (st *state) ifClause(x *syntax.IfClause, sc *scope) {
	if len(x.Cond) == 0 { // a plain else, which runs whenever it is reached
		st.stmts(x.Then, sc)
		return
	}
	sc.fresh(func() {
		st.stmts(x.Cond, sc)
		then := sc.clone()
		st.onCondition(func() { st.stmts(x.Then, then) })
		other := sc.clone()
		st.mayHaveFailed(other) // the condition failed
		if x.Else != nil {
			st.onCondition(func() { st.ifClause(x.Else, other) })
		}
		sc.join(then, other)
	})
}

// loopBody analyses a body that runs zero or more times, each pass starting from what
// the one before left. One pass is first analysed on a scratch copy to see what it
// changes; the body is then analysed from the join of that and the state before the
// loop, and the state after the loop is the join of the two. prep, if set, adjusts the
// state each pass starts from.
func (st *state) loopBody(body []*syntax.Stmt, sc *scope, prep func(*scope)) {
	if prep == nil {
		prep = func(*scope) {}
	}
	once := sc.clone()
	once.cded = false // only a cd inside the body can have failed in an earlier pass
	prep(once)
	scratch := st.child(st.depth)
	scratch.virt = st.virt.clone()
	scratch.stmts(body, once)
	if st.virt.renames(scratch.virt) && len(body) > 0 {
		st.issue(IssueUnfollowed, st.text(body[0]), whyLoopRenames)
	}
	pass := sc.clone()
	pass.join(sc, once)
	pass.cded = once.cded
	prep(pass)
	st.mayHaveFailed(pass) // an earlier pass may have failed part-way
	st.onCondition(func() { st.stmts(body, pass) })
	sc.join(sc.clone(), pass)
	st.virt.doubt()
}

// holdsLoop reports whether any of the statements has a loop in it.
func holdsLoop(stmts []*syntax.Stmt) bool {
	found := false
	for _, s := range stmts {
		syntax.Walk(s, func(n syntax.Node) bool {
			switch n.(type) {
			case *syntax.WhileClause, *syntax.ForClause:
				found = true
			}
			return !found
		})
	}
	return found
}

func (st *state) forLoop(x *syntax.ForClause, sc *scope) {
	wi, ok := x.Loop.(*syntax.WordIter)
	if !ok {
		st.collectNode(x.Loop, sc)
		st.loopBody(x.Do, sc, nil)
		return
	}
	for _, w := range wi.Items {
		st.collectNode(w, sc)
	}
	name := wi.Name.Value
	unbound := func() {
		st.loopBody(x.Do, sc, func(s *scope) { s.forget(name) })
	}
	if x.Select {
		// select reads the choice from standard input: the variable is one of the
		// items or empty, and REPLY is what was typed.
		st.loopBody(x.Do, sc, func(s *scope) { s.forget(name); s.forget("REPLY") })
		return
	}
	if !wi.InPos.IsValid() {
		unbound()
		return
	}
	items, err := st.expand(wi.Items, sc)
	if err != nil {
		unbound()
		return
	}
	defer st.listedByGlob(&call{src: st.text(x), sc: sc}, st.globDirs, len(st.an.Effects))
	if len(items) > st.a.MaxLoop {
		unbound()
		st.issue(IssueUnresolved, st.text(x), fmt.Sprintf("loop over %d items is too many to analyse one by one", len(items)))
		return
	}
	// The passes share the shell's state, as they do in bash: each starts from what the
	// one before left, and the loop variable keeps the last item afterwards.
	leaves, _ := leftEarly(x.Do)
	st.passes(st.text(x), sc, len(items), leaves, func(i int) {
		st.assign(sc, st.text(x), name, items[i], false)
		st.stmts(x.Do, sc)
	})
	if len(items) > 0 {
		st.virt.doubt()
	}
}

func (st *state) declClause(x *syntax.DeclClause, sc *scope) {
	st.collectNode(x, sc)
	var items []declItem
	for _, as := range x.Args {
		if as.Name != nil {
			items = append(items, declItem{as: as, known: true})
			continue
		}
		if as.Value == nil {
			continue
		}
		v, err := st.literal(as.Value, sc)
		items = append(items, declItem{raw: v, known: err == nil})
	}
	st.declare(x.Variant.Value, st.text(x), items, sc)
}

// bind applies one assignment word (f=x, f+=x, a=(x y), a[i]=x).
func (st *state) bind(as *syntax.Assign, sc *scope) {
	name := as.Name.Value
	if as.Array != nil || as.Index != nil {
		sc.forget(name) // an array, which the analysis does not follow
		return
	}
	v := ""
	if as.Value != nil {
		var err error
		if v, err = st.literal(as.Value, sc); err != nil {
			sc.forget(name)
			return
		}
	}
	st.assign(sc, st.text(as), name, v, as.Append)
}

// collectNode analyses every command or process substitution inside n. Their
// effects happen when the enclosing word is expanded, whether or not the
// enclosing command is one this package understands.
func (st *state) collectNode(n syntax.Node, sc *scope) {
	if n == nil {
		return
	}
	syntax.Walk(n, func(x syntax.Node) bool {
		switch s := x.(type) {
		case *syntax.CmdSubst:
			c := st.child(st.depth + 1)
			if c.depth > st.a.MaxDepth {
				st.issue(IssueOpaque, st.text(s), "substitution nested too deeply")
				return false
			}
			st.onCondition(func() { c.stmts(s.Stmts, sc.clone()) })
			st.substs[s] = c.an
			st.an.merge(c.an)
			st.settle()
			return false
		case *syntax.ProcSubst:
			c := st.child(st.depth + 1)
			st.onCondition(func() { c.stmts(s.Stmts, sc.clone()) })
			m := st.mark()
			st.an.merge(c.an)
			st.settle()
			st.job(m) // it keeps running after the command that reads or writes it starts
			return false
		}
		return true
	})
}

func (st *state) redirect(r *syntax.Redirect, sc *scope) {
	if r.N != nil && strings.HasPrefix(r.N.Value, "{") {
		// {name}>file stores the descriptor it opens in name.
		sc.forgetInt(strings.Trim(r.N.Value, "{}"))
	}
	if r.Word != nil {
		st.collectNode(r.Word, sc)
	}
	if r.Hdoc != nil {
		st.collectNode(r.Hdoc, sc)
	}
	if st.unopened(r, sc) {
		return
	}
	switch r.Op {
	case syntax.RdrOut, syntax.AppOut, syntax.ClbOut, syntax.RdrInOut, syntax.RdrAll, syntax.AppAll, syntax.DplOut:
	default:
		return
	}
	if r.Word == nil {
		return
	}
	src := st.text(r)
	f, err := st.expand([]*syntax.Word{r.Word}, sc)
	if err != nil || len(f) != 1 {
		st.issue(IssueUnresolved, src, "redirect target could not be determined")
		return
	}
	target := f[0]
	if r.Op == syntax.DplOut && (target == "-" || isDigits(target)) {
		return
	}
	p := st.rawAbs(sc, target)
	switch {
	case strings.HasPrefix(p, "/dev/"):
		if !deviceOK(p) {
			st.issue(IssueUnrecoverable, src, "writes to a raw device "+p)
		}
		return
	case strings.HasPrefix(p, unknownWD):
		st.issue(IssueUnresolved, src, errUnknownWD.Error())
		return
	}
	// A redirect onto a folder always fails, and the command it belongs to
	// does not run. Reading it as a write made `echo y > logs; rm -r logs`
	// look like a file written and then removed, protected by a content
	// capture that cannot restore a folder (defect 14, found by
	// make composecheck on seed 3134150). What the line does after a failure
	// it did not expect is not predicted here; it asks.
	if st.isDir(p) {
		st.issue(IssueUnresolved, src, "redirects into "+p+", which is a folder, so the command fails and what follows is not predictable")
		return
	}
	kind := Create
	if st.exists(p) {
		kind = Write
	}
	st.add(&call{src: src}, Effect{Kind: kind, Path: p})
}

func deviceOK(p string) bool {
	switch p {
	case "/dev/null", "/dev/stdout", "/dev/stderr", "/dev/stdin", "/dev/tty", "/dev/zero":
		return true
	}
	return strings.HasPrefix(p, "/dev/fd/") || strings.HasPrefix(p, "/dev/pts/")
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// absIn is p as a path from the scope's folder, cleaned as text.
func absIn(sc *scope, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	if sc.wd == unknownWD {
		return unknownWD + "/" + p
	}
	return filepath.Clean(filepath.Join(sc.wd, p))
}

// ---- expansion ----

func (st *state) env(sc *scope) []string {
	out := make([]string, 0, len(st.a.Env)+len(sc.vars))
	for _, kv := range st.a.Env {
		i := strings.IndexByte(kv, '=')
		if i < 0 {
			continue
		}
		k := kv[:i]
		// bash does not take IFS from the environment, and sets PWD itself.
		if _, ok := sc.vars[k]; ok || sc.unset[k] || k == "PWD" || k == "IFS" {
			continue
		}
		out = append(out, kv)
	}
	if sc.wd != unknownWD {
		out = append(out, "PWD="+sc.wd)
	}
	for k, v := range sc.vars {
		out = append(out, k+"="+v)
	}
	return out
}

// cfg is the configuration words are expanded with. A read of a variable whose
// value is not known is recorded in hit, and the caller refuses the expansion.
func (st *state) cfg(sc *scope, hit *string) *expand.Config {
	return &expand.Config{
		Env:     scopeEnv{Environ: expand.ListEnviron(st.env(sc)...), sc: sc, hit: hit},
		NoUnset: true,
		ReadDir2: func(p string) ([]fs.DirEntry, error) {
			if sc.wd == unknownWD {
				return nil, errUnknownWD
			}
			if !filepath.IsAbs(p) {
				p = filepath.Join(sc.wd, p)
			}
			if st.globBeforeLine {
				return os.ReadDir(p)
			}
			// An error here would read as "no match" and leave the pattern standing
			// as a literal name, so expand is told instead: when the line changed
			// the names in the directory, and when the directory exists only because
			// the line made or moved it there.
			if st.namesChangedIn(p) || st.madeByTheLine(p) {
				st.globOverChange = true
			}
			st.globDirs = append(st.globDirs, p)
			return readDirLikeBash(p)
		},
		CmdSubst:  func(w io.Writer, cs *syntax.CmdSubst) error { return st.runSubst(w, cs, sc) },
		ProcSubst: func(*syntax.ProcSubst) (string, error) { return "/dev/fd/63", nil },
	}
}

func (st *state) expand(words []*syntax.Word, sc *scope) ([]string, error) {
	hit := ""
	st.globOverChange = false
	st.globDirs = nil
	f, err := expand.Fields(st.cfg(sc, &hit), words...)
	if hit != "" {
		return nil, unknownVarError(hit)
	}
	if st.globOverChange {
		return nil, errGlobOverChange
	}
	return f, err
}

// nondeterministic matches text whose output differs from one run to the next, so
// resolving it once and running it later would act on different names. Commands that
// read the network are not listed here: a list of names misses every client it does
// not name (defect 13), so DefaultRunner refuses any resolver that opens a socket.
var nondeterministic = regexp.MustCompile(`/dev/u?random|\$RANDOM|\$\$|\bshuf\b|\bmktemp\b|\buuidgen\b|\bdate\b|\bopenssl\s+rand\b|\$SRANDOM|\bpgrep\b|\bps\b|\bpidof\b`)

// listsChangedNames reports whether text, shell run to resolve a substitution or the
// input of a pipeline, may list a directory after an earlier part of the line
// created, moved or removed a name. The text runs against the disk as it is before
// the line, so a listing in it (a glob, ls, find) would miss or invent names. Which
// directory it lists cannot be read reliably ($D, a cd), so any unquoted glob,
// parameter expansion or command substitution, and any command outside a few
// that never list a directory, counts.
func (st *state) listsChangedNames(text string) bool {
	if len(st.virt.created) == 0 && len(st.virt.removed) == 0 {
		return false
	}
	f, err := syntax.NewParser().Parse(strings.NewReader(text), "")
	if err != nil {
		return true
	}
	lists := false
	syntax.Walk(f, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CallExpr:
			if len(n.Args) > 0 && !listsNoDirectory[n.Args[0].Lit()] {
				lists = true
			}
		case *syntax.Word:
			for _, p := range n.Parts {
				switch p := p.(type) {
				case *syntax.Lit:
					if strings.ContainsAny(p.Value, "*?[") {
						lists = true
					}
				case *syntax.ExtGlob:
					lists = true
				case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ProcSubst:
					// An unquoted expansion or substitution is globbed after it
					// is expanded, and what it holds ($p='dir_a/*', $(cat gf)) is
					// not read here.
					lists = true
				}
			}
		}
		return !lists
	})
	return lists
}

// listsNoDirectory holds commands that read only their arguments and the files
// named in them, never a directory's names. A file the line writes is caught by
// readsWhatTheLineWrites.
var listsNoDirectory = map[string]bool{
	"basename": true, "dirname": true, "echo": true, "printf": true, "expr": true,
	"seq": true, "tr": true, "cut": true, "head": true, "tail": true, "sort": true,
	"uniq": true, "wc": true, "cat": true,
}

// readsWhatTheLineWrites reports whether text mentions a file an earlier part of the
// same line writes or creates: what it would read now is not what it will read then.
// Git's write of its index is left out: matched by name, "index" would be any
// index.txt (#606).
func (st *state) readsWhatTheLineWrites(text string) bool {
	for _, e := range st.an.Effects {
		if (e.Kind == Write || e.Kind == Create) && !e.GitIndex {
			if b := filepath.Base(e.Path); b != "" && b != "." && strings.Contains(text, b) {
				return true
			}
		}
	}
	return false
}

func (st *state) literal(w *syntax.Word, sc *scope) (string, error) {
	hit := ""
	s, err := expand.Literal(st.cfg(sc, &hit), w)
	if hit != "" {
		return "", unknownVarError(hit)
	}
	return s, err
}

// runSubst resolves a command substitution by running it, but only if the
// analysis of its body found no effects and nothing unresolved.
func (st *state) runSubst(w io.Writer, cs *syntax.CmdSubst, sc *scope) error {
	info := st.substs[cs]
	if info == nil || !info.ReadOnly() {
		return errNotResolved
	}
	if v := readsUnknown(cs, sc); v != "" {
		return unknownVarError(v)
	}
	if st.a.Run == nil {
		return errNoRunner
	}
	if sc.wd == unknownWD {
		return errUnknownWD
	}
	var body bytes.Buffer
	if err := syntax.NewPrinter().Print(&body, &syntax.File{Stmts: cs.Stmts}); err != nil {
		return err
	}
	if hasPrivilege(body.String()) {
		return errNotResolved
	}
	if nondeterministic.MatchString(body.String()) || st.readsWhatTheLineWrites(body.String()) || st.listsChangedNames(body.String()) {
		return errNotResolved
	}
	out, err := st.a.Run(st.ctx, sc.wd, []string{"bash", "-c", varPrefix(sc) + body.String()})
	if err != nil {
		return err
	}
	_, err = w.Write(bytes.TrimRight(out, "\n"))
	return err
}

// varPrefix sets, in the resolver's shell, the variables as the line has them by then.
func varPrefix(sc *scope) string {
	var b strings.Builder
	for k, v := range sc.vars {
		b.WriteString("export " + k + "=" + shQuote(v) + "; ")
	}
	for k := range sc.unset {
		if identifier.MatchString(k) {
			b.WriteString("unset " + k + "; ")
		}
	}
	return b.String()
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// ---- commands ----

func (st *state) call(c *syntax.CallExpr, sc *scope, pc *pipeCtx) {
	st.collectNode(c, sc)
	if len(c.Args) == 0 {
		for _, as := range c.Assigns {
			st.bind(as, sc)
		}
		return
	}
	src := st.text(c)
	name, err := st.expand(c.Args[:1], sc)
	if errors.Is(err, errUnknownVar) {
		st.issue(IssueUnresolved, src, "the command name could not be determined: "+err.Error())
		return
	}
	if err != nil || len(name) != 1 {
		st.issue(IssueOpaque, src, "the command name is computed at run time")
		return
	}
	args, aerr := st.expand(c.Args[1:], sc)
	listed := st.globDirs
	cl := &call{name: name[0], args: args, aerr: aerr, src: src, sc: sc, pc: pc, words: c.Args[1:], st: st}
	if len(c.Assigns) > 0 {
		defer st.prefixAssigns(c.Assigns, sc, cl)()
	}
	defer st.listedByGlob(cl, listed, len(st.an.Effects))
	st.dispatch(cl)
}

// listedByGlob records, when a command whose words a glob expanded went on to change
// the tree, that it acted on the names the directories held before the line. A part
// of a pipeline running at the same time that adds a name there may or may not be in
// the set, so what the command did to it is unknown (#481); racingCopies asks.
// from is the number of effects before the command.
func (st *state) listedByGlob(c *call, dirs []string, from int) {
	if len(dirs) == 0 || len(st.an.Effects) == from {
		return
	}
	seen := map[string]bool{}
	var roots []string
	for _, d := range dirs {
		if !seen[d] {
			seen[d] = true
			roots = append(roots, d)
		}
	}
	st.an.reads = append(st.an.reads, copyRead{c: c, roots: roots})
}

// call is one command about to be interpreted.
type call struct {
	name  string
	args  []string
	aerr  error // set when the arguments could not be expanded
	src   string
	sc    *scope
	pc    *pipeCtx
	words []*syntax.Word
	st    *state // set where the command is built, so its paths can be checked against the line's links
	// priv is set when the command runs under sudo, doas, or similar. Resolving its
	// targets as the current user could miss what root can reach and read as "nothing
	// found", so such commands are never resolved.
	priv bool
	// removes holds the names this command itself removes or moves away while they
	// stand. A command that replaces a name (ln -sfn, mv -T) removes and makes it
	// at once.
	removes map[string]bool
}

func (c *call) abs(p string) string {
	if c.st != nil {
		return c.st.rawAbs(c.sc, p)
	}
	return absIn(c.sc, p)
}

// askRemade asks when an earlier part of the line removed or moved away p, or a
// folder above it, and this part makes or writes that name. Undo tells what was
// there before the line from what the line made there by the name alone, and the
// two have overwritten or buried each other (#416, #425, #549).
func (st *state) askRemade(c *call, p string) {
	if strings.HasPrefix(p, unknownWD) || !st.virt.wasRemoved(p) {
		return
	}
	for q := canonSpelling(p); q != "/" && q != "."; q = filepath.Dir(q) {
		if c.removes[q] {
			return
		}
	}
	st.issue(IssueUnfollowed, c.src, "makes or writes a name that the line removed or moved away earlier, which this analysis does not follow")
}

// add records an effect of the command c.
func (st *state) add(c *call, e Effect) {
	if e.Kind == Remove {
		// A name an earlier part removed and nothing made since is not this command's
		// to remove: the removal may not have run, so this one is recorded in case it
		// did not, and what the command makes there is still made again.
		p := canonSpelling(e.Path)
		if _, made := st.virt.created[p]; made || !st.virt.wasRemoved(p) {
			if c.removes == nil {
				c.removes = map[string]bool{}
			}
			c.removes[p] = true
		}
	} else {
		// The effect is still recorded, so that a confirmed line is captured.
		st.askRemade(c, e.Path)
	}
	st.record(c, e)
}

// record is add without the question about a name the line removed: it also takes
// an effect on data a move carried away, recorded at the path it had before.
func (st *state) record(c *call, e Effect) {
	if strings.HasPrefix(e.Path, unknownWD) {
		st.issue(IssueUnresolved, c.src, errUnknownWD.Error())
		return
	}
	e.Source = c.src
	if e.Kind == Write && e.Hint == "" {
		st.askOtherName(c, e.Path)
		// The effect is still recorded, so that a confirmed line is captured.
	}
	if e.Kind == Remove && e.MovedTo != "" && st.virt.fills(e.MovedTo) {
		st.issue(IssueUnfollowed, c.src, whyOntoFilled)
		// The effect is still recorded, so that a confirmed line is captured.
	}
	if st.virt.underDeclinable(e.Path) || (e.MovedTo != "" && st.virt.holdsDeclinable(e.Path)) {
		st.issue(IssueUnfollowed, c.src, whyDeclinable)
		// The effect is still recorded, so that a confirmed line is captured.
	}
	if e.Kind == Remove && e.MovedTo == "" && e.Hint == "" && (e.Path == st.a.WD || strings.HasPrefix(st.a.WD, e.Path+"/")) {
		// The directory the command runs in cannot be moved aside to a holding
		// directory while the command is running in it.
		st.issue(IssueUnrecoverable, c.src, "removes the directory it runs in, which cannot be captured beforehand")
		return
	}
	if st.underGoneLink(e.Path) {
		st.askGoneLink()
		return
	}
	if st.staleWalk(e.Path, e.Kind != Remove, false) {
		st.askStaleWalk()
		// The effect is still recorded, so that a confirmed line captures what the
		// disk shows there now.
	}
	if st.virt.underVacated(e.Path) {
		st.issue(IssueUnresolved, c.src, whyVacated)
		// The effect is still recorded, so that a confirmed line is captured.
	}
	// A change under a link the line made, or to the link, lands on what the link
	// reaches: it is not carried or rewritten as a change inside a moved folder.
	underLink := st.throughLink(e.Path) || (e.Kind != Remove && st.isLink(e.Path))
	if e.Hint == "" && e.Kind == Remove && e.MovedTo != "" && st.moveReusesAName(&e) {
		// A swap or rotation through a temporary name (mv a x && mv b a && mv x b):
		// the name a is two different files, which the chain of names cannot tell
		// apart, so demoting the chain would capture the wrong origin.
		st.issue(IssueUnresolved, c.src, "moves a file back through a name the line has already moved away and reused")
		return
	}
	if e.Hint == "" && e.Kind == Remove && e.MovedTo != "" && !underLink && st.carryMove(&e) {
		return
	}
	if e.Kind == Create && e.Hint == "" {
		// A new file at a name that still shares the inode a capture holds (a removal
		// that may not have run) writes through that inode.
		if org, ok := st.virt.shares[canonSpelling(e.Path)]; ok {
			st.keepBytes(org, e.Source)
		}
	}
	if e.Hint == "" && (e.Kind == Write || e.Kind == Remove || e.Kind == Meta || (e.Kind == Create && !underLink)) && st.destroyMoved(c, &e) {
		return
	}
	if st.throughLink(e.Path) || (e.Kind != Remove && st.isLink(e.Path)) {
		// Removing the link itself removes the link and nothing it reaches, and undo
		// puts the link back. Anything else lands on, or under, what the link reaches.
		st.askLink()
		return
	}
	if e.Hint == "" && (e.Kind == Write || e.Kind == Remove || e.Kind == Meta) {
		if _, made := st.virt.madeAt(e.Path); made {
			// The same command line created this path, so there is no earlier
			// content to lose and nothing to capture.
			if e.Kind == Remove {
				st.unmake(e.Path, e.MovedTo)
				// Recorded, so that if this part may not have run (false && rm new;
				// ...), the path is known to be possibly still there.
				st.virt.vacate(e.Path)
			}
			return
		}
	}
	switch e.Kind {
	case Create:
		ep := canonSpelling(e.Path)
		delete(st.virt.madeEmpty, ep)
		delete(st.virt.maybeMade, ep) // ruleMkdir marks its own after adding
		delete(st.virt.unrun, ep)     // onCondition marks it again if this part may not run
		st.virt.made = append(st.virt.made, ep)
		if st.virt.wasRemoved(ep) {
			st.virt.recreated[ep] = true
		}
		st.virt.created[ep] = e.Dir
	case Remove:
		st.unmake(e.Path, e.MovedTo)
		st.virt.vacate(e.Path)
		if e.MovedTo != "" {
			st.virt.recordMove(e.Path, e.MovedTo)
		}
	}
	st.an.Effects = append(st.an.Effects, e)
}

// carryMove records a move of data that an earlier part of the line moved into place
// (mv a b && mv b c): the same data goes on to a new path, so nothing is destroyed,
// and undo moves it back along the chain. The first move stays a move, and so does
// this one; demoteMove turns the whole chain into one captured removal of the origin
// if a later part destroys the data. It reports whether the move was recorded. A move
// onto a path of the chain (a cycle), or out of a path the earlier move overwrote
// (the old file there is captured, not the moved one), is left to destroyMoved.
func (st *state) carryMove(e *Effect) bool {
	ep := canonSpelling(e.Path)
	if _, moved := st.virt.movedFrom[ep]; !moved {
		return false
	}
	for _, x := range st.an.Effects {
		if x.Kind == Write && canonSpelling(x.Path) == ep {
			return false
		}
	}
	if st.inChain(e.Path, e.MovedTo) {
		return false
	}
	// The data is no longer at e.Path, but a later removal of that path is still a
	// removal of this chain's data when the move did not run, so it stays in movedFrom.
	// The name is no longer one the line made: left in created, its folder would
	// still read as filled, and an rmdir of it as failing (#258).
	st.unmake(e.Path, e.MovedTo)
	st.virt.vacate(e.Path)
	st.virt.recordMove(e.Path, e.MovedTo)
	st.virt.moveShares(e.Path, e.MovedTo)
	st.an.Effects = append(st.an.Effects, *e)
	return true
}

// moveReusesAName reports that e moves data back onto a path of its own chain
// (a cycle) and that the chain passes through a name used for two different
// files. Walking back from e.Path, each link is the effect that moved the data
// into that name; the links of a real chain were made in order, newest first. A
// link made later than the one it leads to means the name was emptied by an
// earlier move and then filled by another file (a swap, a rotation), which
// movedFrom, keyed by name, cannot tell from one file moved on.
func (st *state) moveReusesAName(e *Effect) bool {
	if !st.inChain(e.Path, e.MovedTo) {
		return false
	}
	linkOf := func(p string) int {
		src, ok := st.virt.movedFrom[p]
		if !ok {
			return -1
		}
		for i := len(st.an.Effects) - 1; i >= 0; i-- {
			x := st.an.Effects[i]
			if x.Kind == Remove && x.MovedTo != "" && canonSpelling(x.Path) == src && canonSpelling(x.MovedTo) == p {
				return i
			}
		}
		return -1
	}
	later := len(st.an.Effects)
	p, to := canonSpelling(e.Path), canonSpelling(e.MovedTo)
	for i := 0; i <= len(st.virt.movedFrom) && p != to; i++ {
		at := linkOf(p)
		if at < 0 {
			return false
		}
		if at > later {
			return true
		}
		later, p = at, st.virt.movedFrom[p]
	}
	return false
}

// moveOntoALinePath reports that a move from -> to moves onto a path an earlier move of the line
// already used in a way the chain of names cannot follow:
//   - the destination already holds data an earlier move put there, and the mover is
//     itself a path the line filled (mv a x && mv b a && mv a x: x is two different
//     files);
//   - the destination lies under a folder the line vacated and made again
//     (mv a x && mkdir a && mv x a/);
//   - the destination is a name the line vacated, and the moved path holds data the
//     line put there (mv a sub && mv b a && mv sub b, sub being a folder).
//
// A plain move onto a name the line vacated (mv f f.bak && mv new f) is not one, and
// neither is a move back along its own chain (mv a b && mv b a): moveReusesAName and
// destroyMoved deal with that, and the names of those chains do say which file is which.
// The caller checks it before it adds the move's effects: the Create or Write of the
// destination would already be read as destroying what an earlier move put there.
func (st *state) moveOntoALinePath(from, to string) bool {
	e := Effect{Path: canonSpelling(from), MovedTo: canonSpelling(to)}
	if st.inChain(e.Path, e.MovedTo) {
		return false
	}
	if _, put := st.virt.movedFrom[e.MovedTo]; put {
		// Overwriting moved data with a file the line did not touch is a plain
		// overwrite, which destroyMoved captures at the origin. It is the mover that
		// the line filled (or made) earlier that the names cannot follow.
		if _, carried := st.virt.movedFrom[e.Path]; carried {
			return true
		}
		if _, made := st.virt.created[e.Path]; made {
			return true
		}
	}
	for q := filepath.Dir(e.MovedTo); q != "/" && q != "." && q != ""; q = filepath.Dir(q) {
		if st.virt.recreated[q] {
			return true
		}
	}
	if st.virt.removed[e.MovedTo] {
		under := e.Path + "/"
		for k := range st.virt.movedFrom {
			if strings.HasPrefix(k, under) {
				return true
			}
		}
		for k := range st.virt.created {
			if strings.HasPrefix(k, under) {
				return true
			}
		}
	}
	return false
}

// recordMove records a move of from to to. Data an earlier move of the line put at
// from keeps the origin it had. What earlier moves put below from goes with it, so it
// is recorded under to as well; the old names stay, in case the move did not run
// (#559).
func (o *overlay) recordMove(from, to string) {
	from, to = canonSpelling(from), canonSpelling(to)
	var below []string
	for k := range o.movedFrom {
		if strings.HasPrefix(k, from+"/") {
			below = append(below, k)
		}
	}
	for _, k := range below {
		n := to + strings.TrimPrefix(k, from)
		o.movedFrom[n], o.origin[n] = o.movedFrom[k], o.chainRoot(k)
		if o.vacated[k] {
			o.vacated[n] = true
		}
	}
	o.origin[to] = o.chainRoot(from)
	o.movedFrom[to] = from
}

// movedHere reports the origin of the data a move of the line put at p itself and
// that has not been moved away or removed since. The destination of a move into a
// renamed folder is recorded as made at the folder's origin, so without this p reads
// as holding nothing, and what a later part destroys there is not captured (#559).
func (o *overlay) movedHere(p string) (root string, ok bool) {
	p = canonSpelling(p)
	if _, moved := o.movedFrom[p]; !moved || o.underVacated(p) {
		return "", false
	}
	return o.chainRoot(p), true
}

// moveShares follows a move of from to to, or a removal of from when to is empty:
// the shared names at and under from go with it.
func (o *overlay) moveShares(from, to string) {
	if len(o.shares) == 0 {
		return
	}
	from = canonSpelling(from)
	if to != "" {
		to = canonSpelling(to)
	}
	if org, ok := o.shares[from]; ok {
		delete(o.shares, from)
		// If the removal or move does not run, the name keeps the share.
		o.lost[from] = org
		if to != "" {
			o.shares[to] = org
		}
	}
	moved := map[string]string{}
	for q, org := range o.shares {
		if strings.HasPrefix(q, from+"/") {
			delete(o.shares, q)
			if to != "" {
				rel, _ := filepath.Rel(from, q)
				moved[filepath.Join(to, rel)] = org
			}
		}
	}
	for q, org := range moved {
		o.shares[q] = org
	}
}

// vacate records that the line moved p away or removed it. A name a move filled is
// then vacated, and underVacated covers whatever moves had put below it: removing a
// folder has already demoted those (destroyMoved), and moving it on carries them.
func (o *overlay) vacate(p string) {
	p = canonSpelling(p)
	o.removed[p] = true
	if _, filled := o.movedFrom[p]; filled {
		o.vacated[p] = true
	}
}

const (
	whyVacated    = "changes a name that the line moved something to and then moved away or removed, so what is there cannot be told"
	whyDeclinable = "names a file that an earlier rm -i may have kept, since rm succeeds when the answer is no"
)

// underDeclinable reports whether p, or a directory above it, is a name an rm
// that asks first removed.
func (o *overlay) underDeclinable(p string) bool {
	if len(o.declinable) == 0 {
		return false
	}
	for q := canonSpelling(p); q != "/" && q != "."; q = filepath.Dir(q) {
		if o.declinable[q] {
			return true
		}
	}
	return false
}

// holdsDeclinable reports whether such a name is below the directory p, which a
// move of p would carry elsewhere.
func (o *overlay) holdsDeclinable(p string) bool {
	under := canonSpelling(p) + "/"
	for q := range o.declinable {
		if strings.HasPrefix(q, under) {
			return true
		}
	}
	return false
}

// underVacated reports whether p, or a directory above it, is a vacated name.
func (o *overlay) underVacated(p string) bool {
	if len(o.vacated) == 0 {
		return false
	}
	for q := canonSpelling(p); q != "/" && q != "."; q = filepath.Dir(q) {
		if o.vacated[q] {
			return true
		}
	}
	return false
}

// chainRoot is the path the data at p first came from, where it is at capture time.
func (o *overlay) chainRoot(p string) string {
	p = canonSpelling(p)
	if root, ok := o.origin[p]; ok {
		return root
	}
	return p
}

// inChain reports whether q is on the chain that p belongs to.
func (st *state) inChain(p, q string) bool {
	p, q = canonSpelling(p), canonSpelling(q)
	for i := 0; i <= len(st.virt.movedFrom); i++ {
		if p == q {
			return true
		}
		src, ok := st.virt.movedFrom[p]
		if !ok {
			return false
		}
		p = src
	}
	return true
}

// destroyMoved handles an effect that overwrites or removes data an earlier part of
// this line moved into place. Moving it back would no longer return the right data,
// so the earlier move is demoted to a plain removal, which is captured before the
// command runs; and an effect on something inside a moved directory is applied to
// the original location, which is where the data is at capture time. It reports
// whether the effect was fully handled.
func (st *state) destroyMoved(c *call, e *Effect) bool {
	if len(st.virt.shares) == 0 && len(st.virt.movedFrom) == 0 {
		return false
	}
	// Both books are keyed by the path as the kernel names the file, so another
	// spelling of it (through a link, or after a `..`) is found too (#474).
	ep := canonSpelling(e.Path)
	// A path holding the inode of a file the line removed (#403): a write to it needs
	// that file's bytes, and a move or removal of it carries or ends the sharing.
	if org, ok := st.virt.shares[ep]; ok && e.Kind == Write {
		st.keepBytes(org, e.Source)
	}
	if e.Kind == Remove {
		st.virt.moveShares(e.Path, e.MovedTo)
	}
	// Removing a directory also destroys whatever an earlier part of the line moved
	// into it, which the directory's own capture, taken before the line runs, does not
	// hold: demote each such move to a captured removal of its source.
	if e.Kind == Remove {
		// Listed before demoting, which forgets every name of a chain.
		under := map[string]string{} // name under e.Path -> where its data was
		for q := range st.virt.movedFrom {
			if strings.HasPrefix(q, ep+"/") {
				under[q] = st.virt.chainRoot(q)
			}
		}
		for q, root := range under {
			if src, still := st.virt.movedFrom[q]; still {
				st.demoteMove(src, q, false)
			}
			if e.MovedTo != "" {
				// The folder moved on with the file in it, still the inode the
				// origin's capture holds, under the folder's new name.
				rel, _ := filepath.Rel(ep, q)
				st.virt.shares[filepath.Join(canonSpelling(e.MovedTo), rel)] = root
			}
		}
	}
	for q := ep; q != "/" && q != "."; q = filepath.Dir(q) {
		src, moved := st.virt.movedFrom[q]
		if !moved {
			continue
		}
		if q == ep {
			root := st.virt.chainRoot(q)
			switch e.Kind {
			case Create:
				continue
			case Meta:
				// The moved directory's own mode, which is the original's: the move
				// carried the inode, and the mode is restored once it is moved back.
				orig := *e
				orig.Path = root
				return st.addOriginal(c, root, orig)
			}
			st.demoteMove(src, q, e.Kind == Write)
			if e.Kind == Remove && e.MovedTo != "" {
				// Moved on: the data is now at the new name, still the inode the
				// origin's capture holds.
				st.virt.shares[canonSpelling(e.MovedTo)] = root
			}
			return false // still apply the effect: the destination is one the line made
		}
		rel, _ := filepath.Rel(q, ep)
		orig := *e
		root := st.virt.chainRoot(q)
		orig.Path = filepath.Join(root, rel)
		_, err := os.Lstat(orig.Path)
		there := st.virt.madeInMoved(root, orig.Path) || err == nil
		switch e.Kind {
		case Create, Write:
			// A file made or rewritten inside a moved folder is, at capture time, a
			// new file or an existing one in the folder's origin, which moving the
			// folder back puts it in.
			orig.Kind = Create
			if there {
				orig.Kind = Write
			}
		default:
			if !there {
				return true // nothing was there to lose
			}
		}
		return st.addOriginal(c, root, orig)
	}
	return false
}

// canonSpelling is p with the links above its last element resolved and the `..` and
// `.` in it applied, so that two spellings of one file give one string: the kernel
// names a file by where its parent really is. The last element is kept as it is,
// since a link there is the link itself, not what it points to. A path that is not
// absolute, or whose folder does not exist yet, is kept as far as it can be resolved.
func canonSpelling(p string) string {
	if !filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(resolvedPath(filepath.Dir(p)), filepath.Base(p))
}

// addOriginal records an effect on the data a move carried away, at the path it had
// before the move; root is where the moved data was. When the line made something
// new at that name since (a folder remade after the move), the effect is recorded
// without touching what the overlay holds of the new thing, which is not what the
// effect acts on. It reports true, the effect being fully handled.
func (st *state) addOriginal(c *call, root string, orig Effect) bool {
	if _, remade := st.virt.madeAt(root); remade {
		st.an.Effects = append(st.an.Effects, orig)
		return true
	}
	st.record(c, orig)
	return true
}

// keepBytes records a write of the regular file src, which the plan captures as
// content where a removal alone is captured by a hardlink the write would change.
func (st *state) keepBytes(src, source string) {
	fi, err := os.Lstat(src)
	if err != nil || !fi.Mode().IsRegular() {
		return
	}
	for _, x := range st.an.Effects {
		if x.Kind == Write && x.Path == src && x.Hint == "" {
			return
		}
	}
	st.an.Effects = append(st.an.Effects, Effect{Kind: Write, Path: src, Source: source})
}

// demoteMove turns the earlier move of src to dst into a plain removal of the origin
// of the data, which the plan captures, because moving back would no longer return
// the data. When the move is one link of a chain (mv a b && mv b c), the whole chain
// becomes one removal of its origin, as a single move does. When dst is then
// written, the capture of the origin must hold its bytes: a hardlink shares the
// inode the write goes into, so the origin would come back empty (#403). That is
// recorded as a write of the origin, which the plan captures as content.
func (st *state) demoteMove(src, dst string, written bool) {
	src, dst = canonSpelling(src), canonSpelling(dst)
	root := st.virt.chainRoot(src)
	if st.virt.movedFrom[dst] == src {
		root = st.virt.chainRoot(dst) // src may since hold another file's data
	}
	if !st.demoteChain(root, written) {
		// The move is in the list of an analysis this one will be merged into.
		st.virt.pending = append(st.virt.pending, pendingDemotion{root: root, written: written})
	}
	for q, o := range st.virt.origin {
		if o != root {
			continue
		}
		// If what ended the move did not run, any name of the chain may still hold
		// the inode the origin's capture holds.
		if _, kept := st.virt.lost[q]; !written && !kept {
			st.virt.lost[q] = root
		}
		delete(st.virt.movedFrom, q)
		delete(st.virt.origin, q)
	}
}

// demoteChain turns the moves of the data that was at root into one removal of
// root. It reports false when this analysis's list does not hold the first move.
func (st *state) demoteChain(root string, written bool) bool {
	// The moves of this data, in the order the line makes them. A name stops holding
	// it once a move puts something else there, so that file's own moves stay.
	holds := map[string]bool{root: true}
	chain := map[int]bool{}
	for i, x := range st.an.Effects {
		if x.Kind != Remove || x.MovedTo == "" {
			continue
		}
		from, to := canonSpelling(x.Path), canonSpelling(x.MovedTo)
		if holds[from] {
			chain[i], holds[to] = true, true
		} else {
			delete(holds, to)
		}
	}
	source, demoted := "", false
	kept := st.an.Effects[:0]
	for i, x := range st.an.Effects {
		if chain[i] {
			if canonSpelling(x.Path) != root {
				continue // an intermediate link: the origin's removal covers it
			}
			x.MovedTo = ""
			source, demoted = x.Source, true
		}
		kept = append(kept, x)
	}
	st.an.Effects = kept
	if written && demoted {
		st.keepBytes(root, source)
	}
	return demoted
}

// settle applies the demotions that found no move in the list when they were made,
// now that an analysis the line started has been merged into it.
func (st *state) settle() {
	var left []pendingDemotion
	for _, d := range st.virt.pending {
		if !st.demoteChain(d.root, d.written) {
			left = append(left, d)
		}
	}
	st.virt.pending = left
}

// lineChangesUnder reports whether an earlier part of the line created, moved into,
// removed, wrote, or changed the metadata of anything at or under one of roots, so
// that listing the tree now would not show what a later command will find there.
func (st *state) lineChangesUnder(roots []string) bool {
	_, changed := st.changesUnder(roots)
	return changed
}

// underAny returns a test for a path at or under one of roots, compared as the disk
// resolves them (a link to a root counts as the root).
func underAny(roots []string) func(string) bool {
	real := make([]string, len(roots))
	for i, r := range roots {
		real[i] = resolvedPath(r)
	}
	return func(p string) bool {
		p = resolvedPath(p)
		for _, r := range real {
			if p == r || r == "/" || strings.HasPrefix(p, r+"/") {
				return true
			}
		}
		return false
	}
}

// changesUnder reports what earlier parts of the line did at or under roots. added
// is a path that may exist by then and not now: a creation, a move in, or a removal
// that may not have happened (the removal erased the record of what it removed, which
// may have been a creation). changed is added, or any removal, write or metadata
// change: what a tool that compares contents or times (rsync) would see differently.
// Paths are compared with symlinks above them resolved, so a tree reached through a
// link is the same tree; a root of "/" covers everything.
func (st *state) changesUnder(roots []string) (added, changed bool) {
	under := underAny(roots)
	// A move that adds a path also records it as created, so created covers moves.
	for p := range st.virt.created {
		if under(p) {
			return true, true
		}
	}
	for p, certain := range st.virt.removed {
		if under(p) {
			if !certain {
				return true, true
			}
			changed = true
		}
	}
	for _, e := range st.an.Effects {
		if (e.Kind == Write || e.Kind == Meta) && !e.GitIndex && under(e.Path) {
			changed = true
		}
	}
	for p := range st.virt.touched {
		if under(p) {
			changed = true
		}
	}
	return false, changed
}

// removesAround reports whether an earlier part of the line removed or moved away p,
// something inside it, or a directory above it. The disk still shows what was there
// before the line, so a tool that reads p from the disk reads what the line took
// away. p is compared as written and with its symlinks resolved; a removed path is
// compared with the links above it resolved, not the link it may itself be.
func (st *state) removesAround(p string) bool {
	forms := []string{filepath.Clean(p), resolvedPath(p)}
	for k := range st.virt.removed {
		rk := filepath.Join(resolvedPath(filepath.Dir(k)), filepath.Base(k))
		for _, f := range forms {
			if rk == f || strings.HasPrefix(f, rk+"/") || strings.HasPrefix(rk, f+"/") {
				return true
			}
		}
	}
	return false
}

// namesThroughLink reports whether p is at or under a link an earlier part of the
// line wrote through.
func (st *state) namesThroughLink(p string) bool {
	if len(st.virt.through) == 0 {
		return false
	}
	for a := filepath.Clean(p); a != "/" && a != "." && a != ""; a = filepath.Dir(a) {
		if st.virt.through[a] {
			return true
		}
	}
	return false
}

// timesChangedUnder reports whether an earlier part of the line changed the times
// of anything at or under root (touch, an rsync that sets only times). A tool
// comparing size and time compares against times that are not on disk now, and
// may overwrite a file whose content nothing captured. A write captures the
// content first, so whatever comes next, undo restores it; a change of mode is not
// in the comparison.
func (st *state) timesChangedUnder(root string) bool {
	r := resolvedPath(root)
	under := func(p string) bool {
		p = resolvedPath(p)
		return p == r || strings.HasPrefix(p, r+"/")
	}
	for p := range st.virt.touched {
		if under(p) {
			return true
		}
	}
	return false
}

// readDirLikeBash lists dir for a glob. The library lists every directory on the
// glob's path, a literal one only to see that it is a directory, and drops the path
// when that listing fails. Bash lists only a directory a pattern is matched in. So
// a directory that exists but cannot be listed (mode 0711, as /tmp/user is) reads
// as empty: a literal step through it goes on, and a pattern in it matches nothing,
// as in bash.
func readDirLikeBash(dir string) ([]fs.DirEntry, error) {
	ents, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		if fi, serr := os.Stat(dir); serr == nil && fi.IsDir() {
			return nil, nil
		}
	}
	return ents, err
}

// madeByTheLine reports whether dir is one an earlier part of the line created or
// moved into place: the disk has nothing there yet. Its ancestors need no check,
// because the shell library lists every literal directory on a glob's path.
func (st *state) madeByTheLine(dir string) bool {
	_, ok := st.virt.madeAt(filepath.Clean(dir))
	return ok
}

// namesChangedIn reports whether an earlier part of the line created or moved in
// an entry directly in dir, which a glob there would miss. A removal only makes
// the glob match a name the command will not find, which lists more than happens
// and loses nothing. Paths are compared with symlinks resolved.
func (st *state) namesChangedIn(dir string) bool {
	d := resolvedPath(filepath.Clean(dir))
	in := func(p string) bool { return resolvedPath(filepath.Dir(p)) == d }
	for p := range st.virt.created {
		if in(p) {
			return true
		}
	}
	return false
}

// resolvedPath is p with every symlink in its longest existing prefix resolved, and
// the rest, which does not exist yet, kept as written.
func resolvedPath(p string) string {
	rest := ""
	for q := p; ; q = filepath.Dir(q) {
		if r, err := filepath.EvalSymlinks(q); err == nil {
			return filepath.Join(r, rest)
		}
		if q == "/" || q == "." {
			return p
		}
		rest = filepath.Join(filepath.Base(q), rest)
	}
}

// linkKey names a path in overlay.links: its directory resolved as the disk has it,
// and its own name as written, since the name itself may be a link.
func linkKey(p string) string { return filepath.Join(resolvedPath(filepath.Dir(p)), filepath.Base(p)) }

// markLink records that p is a link an earlier part of the line made.
func (st *state) markLink(p string) { st.virt.links[linkKey(p)] = true }

// isLink reports whether p is a link an earlier part of the line made.
func (st *state) isLink(p string) bool {
	return len(st.virt.links) > 0 && st.virt.links[linkKey(p)]
}

// throughLink reports whether p lies below a link an earlier part of the line made.
func (st *state) throughLink(p string) bool {
	if len(st.virt.links) == 0 {
		return false
	}
	for q := filepath.Dir(p); q != filepath.Dir(q) && q != "."; q = filepath.Dir(q) {
		if st.virt.links[linkKey(q)] {
			return true
		}
	}
	return false
}

// linkUnder reports whether a link an earlier part of the line made lies below p.
func (st *state) linkUnder(p string) bool {
	for q := range st.virt.links {
		if strings.HasPrefix(q, linkKey(p)+"/") {
			return true
		}
	}
	return false
}

// rawAbs is absIn for a path as written that the kernel walks, such as an
// operand or a redirect. absIn cleans the path as text, so it asks where a ".."
// does not lead where the text says (see checkDotDot).
func (st *state) rawAbs(sc *scope, p string) string {
	st.checkDotDot(sc.wd, p, true)
	return absIn(sc, p)
}

// checkDotDot makes the line ask about each ".." in p, written in the folder wd,
// that may not lead to the folder holding the part before it. The kernel goes to
// the folder above where that part leads, which after a symlink is not the folder
// holding the link, so cleaning the text would list the effect on the wrong file
// (#399). A link the line made or took away is not on disk as the line will find
// it, so a ".." after one of those asks too. onDisk is false where the text is
// what counts: a cd without -P moves on the logical path.
func (st *state) checkDotDot(wd, p string, onDisk bool) {
	if !strings.Contains(p, "..") {
		return
	}
	cur := wd
	if filepath.IsAbs(p) {
		cur = "/"
	}
	for _, part := range strings.Split(p, "/") {
		switch part {
		case "", ".":
		case "..":
			if st.isLink(cur) || st.throughLink(cur) {
				st.askLink()
			}
			if st.goneLink(cur) || st.underGoneLink(cur) {
				st.askGoneLink()
			}
			if onDisk && climbsElsewhere(cur) {
				st.askOnce("goes back with `..` past a symlink, which leads above the link's target and not to the folder holding the link")
			}
			cur = filepath.Dir(cur)
		default:
			cur = filepath.Join(cur, part)
		}
	}
}

// climbsElsewhere reports whether ".." after p leads somewhere other than the
// folder holding p: p is a symlink whose target lies in another folder, or
// cannot be resolved.
func climbsElsewhere(p string) bool {
	fi, err := os.Lstat(p)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return false
	}
	real, err := filepath.EvalSymlinks(p)
	return err != nil || filepath.Dir(real) != resolvedPath(filepath.Dir(p))
}

// askLink makes the line ask, once, because it touches p through a link the line
// made, whose target the analysis does not resolve.
func (st *state) askLink() {
	st.askOnce("uses a link an earlier part of the line made, so what it reaches is not known beforehand")
}

// goneLink reports whether p is a symlink on disk that an earlier part of the line
// removes or moves away, itself or with a folder above it.
func (st *state) goneLink(p string) bool {
	if !st.virt.wasRemoved(p) {
		return false
	}
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// underGoneLink reports whether p lies below a goneLink. The disk, which every
// lookup resolves against, still leads from that name to the link's target; when the
// line runs, the name is whatever the line has put there since, so a path below it
// would be recorded as a file it does not reach (#474).
func (st *state) underGoneLink(p string) bool {
	if len(st.virt.removed) == 0 {
		return false
	}
	for q := filepath.Dir(p); q != filepath.Dir(q) && q != "."; q = filepath.Dir(q) {
		if st.goneLink(q) {
			return true
		}
	}
	return false
}

func (st *state) askGoneLink() {
	st.askOnce("uses a path below a link an earlier part of the line removes or moves, so what it reaches is not known beforehand")
}

// staleWalk reports whether the kernel, walking p, follows a symlink on disk and
// then passes a name that an earlier part of the line removed, moved away or made
// into a link. The disk, which every lookup resolves against, no longer says what
// that name leads to when the line runs. It reports the same for a link that leads
// nowhere on disk once the line changes anything: the line may have made its target
// by then. With followLast a link at the last name is followed too, as a write does.
// With anyLink a link the line replaces or takes away counts wherever it stands, not
// only past another link: a process that goes to p later goes where the line's link
// leads (git -C, #432).
func (st *state) staleWalk(p string, followLast, anyLink bool) bool {
	if len(st.virt.removed) == 0 && len(st.virt.links) == 0 && len(st.virt.created) == 0 || !filepath.IsAbs(p) {
		return false
	}
	cur, followed := "/", false
	parts := strings.Split(p, "/")
	for len(parts) > 0 {
		part := parts[0]
		parts = parts[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		name := filepath.Join(cur, part)
		last := len(parts) == 0
		fi, err := os.Lstat(name)
		link := err == nil && fi.Mode()&os.ModeSymlink != 0
		if anyLink && link && (st.virt.wasRemoved(name) || st.virt.links[name]) {
			return true
		}
		if followed {
			// The file at the end of the walk may itself be gone: what is lost
			// with it is the moved-file bookkeeping's to tell.
			if _, gone := st.virt.removed[name]; gone && (!last || link) || st.virt.links[name] {
				return true
			}
		}
		if !link || last && !followLast {
			cur = name
			continue
		}
		// Matching names cannot tell what the line has put at the end of a link that
		// leads nowhere yet. Passing this also bounds the walk: a loop fails it.
		if _, err := os.Stat(name); err != nil {
			return true
		}
		target, err := os.Readlink(name)
		if err != nil {
			return true
		}
		if filepath.IsAbs(target) {
			cur = "/"
		}
		parts = append(strings.Split(target, "/"), parts...)
		followed = true
	}
	return false
}

func (st *state) askStaleWalk() {
	st.askOnce("goes through a link whose target an earlier part of the line may change, so what it reaches is not known beforehand")
}

// askOnce makes the line ask for the given reason, unless it already does.
func (st *state) askOnce(why string) {
	for _, is := range st.an.Issues {
		if is.Kind == IssueUnresolved && is.Reason == why {
			return
		}
	}
	st.issue(IssueUnresolved, st.src, why)
}

// unmake forgets that the line made p or anything under it. When p was moved, to
// movedTo, what the line made under it is under movedTo now: forgotten, a file moved
// into a folder that was then renamed read as missing, so moving it on went unseen
// and a later write to it was not saved (#552). Nothing is carried to a name the disk
// already holds: the move may fail there, and the file is the person's, to be saved.
func (st *state) unmake(p, movedTo string) {
	p = canonSpelling(p)
	delete(st.virt.created, p)
	delete(st.virt.madeEmpty, p)
	delete(st.virt.maybeMade, p)
	if movedTo != "" {
		var moved []string
		for q := range st.virt.unrun {
			if q == p || strings.HasPrefix(q, p+"/") {
				moved = append(moved, canonSpelling(movedTo)+strings.TrimPrefix(q, p))
			}
		}
		for _, q := range moved {
			st.virt.unrun[q] = true
		}
	}
	carried := map[string]bool{}
	for q := range st.virt.created {
		if strings.HasPrefix(q, p+"/") {
			carried[q] = true
		}
	}
	for q := range carried {
		if n := canonSpelling(movedTo) + strings.TrimPrefix(q, p); movedTo != "" && !onDisk(n) {
			st.virt.created[n] = st.virt.created[q]
			if st.virt.madeEmpty[q] {
				st.virt.madeEmpty[n] = true
			}
			if st.virt.maybeMade[q] {
				st.virt.maybeMade[n] = true
			}
		}
		delete(st.virt.created, q)
		delete(st.virt.madeEmpty, q)
		delete(st.virt.maybeMade, q)
	}
}

// onDisk reports that something is at p now, a link included.
func onDisk(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// emptyByNow reports whether dir will be an empty directory when the command at hand
// runs, and whether that is certain. What is on disk is not enough: an earlier part
// of the line may have emptied it (rm d/x && rmdir d), filled it (touch d/x && rmdir
// d) or made it. So it is the disk listing minus what the line certainly removed,
// plus what the line created in it. A removal that may not have happened (after ;
// or ||), a directory made by anything but mkdir, and a listing that fails leave it
// unsure, and the caller asks (#258).
func (st *state) emptyByNow(dir string) (empty, sure bool) {
	rd := resolvedPath(dir)
	// A child's own link is not followed: linkKey resolves its parent only.
	for k := range st.virt.created {
		if filepath.Dir(linkKey(k)) == rd {
			return false, !st.virt.maybeMade[k]
		}
	}
	for k, certain := range st.virt.removed {
		if !certain && filepath.Dir(linkKey(k)) == rd {
			return false, false
		}
	}
	if _, made := st.virt.madeAt(dir); made {
		return true, st.virt.madeEmpty[canonSpelling(dir)]
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false, false
	}
	for _, e := range ents {
		gone := false
		for k, certain := range st.virt.removed {
			if certain && linkKey(k) == filepath.Join(rd, e.Name()) {
				gone = true
				break
			}
		}
		if !gone {
			return false, true
		}
	}
	return true, true
}

type fakeInfo struct {
	name string
	dir  bool
}

func (f fakeInfo) Name() string { return f.name }
func (f fakeInfo) Size() int64  { return 0 }
func (f fakeInfo) Mode() fs.FileMode {
	if f.dir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.dir }
func (f fakeInfo) Sys() any           { return nil }

// lstat is os.Lstat as the filesystem will look once the earlier parts of the
// command line have run.
func (st *state) lstat(p string) (fs.FileInfo, bool) {
	fi, ok := st.lstatOverlay(p)
	if !ok && st.virt.underVacated(p) && !st.virt.removedUnder(p) {
		// The removal of this name may not have run, so it may hold the data the
		// line moved there. Read as empty, a later rm or mv of it records nothing,
		// and the loss is not asked about (#560).
		st.issue(IssueUnfollowed, st.src, whyVacated)
	}
	return fi, ok
}

// lstatOverlay is what lstat reads, before it doubts a name found empty.
func (st *state) lstatOverlay(p string) (fs.FileInfo, bool) {
	if st.throughLink(p) {
		st.askLink()
	}
	if st.virt.underDeclinable(p) {
		st.issue(IssueUnfollowed, st.src, whyDeclinable)
	}
	if st.staleWalk(p, false, false) {
		// What the disk shows is what gets captured if the line is confirmed.
		st.askStaleWalk()
		fi, err := os.Lstat(p)
		return fi, err == nil
	}
	if dir, ok := st.virt.madeAt(p); ok {
		return fakeInfo{name: filepath.Base(p), dir: dir}, true
	}
	if root, ok := st.virt.movedHere(p); ok {
		fi, err := os.Lstat(root)
		return fi, err == nil
	}
	if orig, root, ok := st.virt.movedOrigin(p); ok {
		if st.virt.madeInMoved(root, orig) {
			return fakeInfo{name: filepath.Base(p), dir: st.virt.created[canonSpelling(orig)]}, true
		}
		fi, err := os.Lstat(orig)
		return fi, err == nil
	}
	if st.virt.removedUnder(p) {
		return nil, false
	}
	fi, err := os.Lstat(p)
	return fi, err == nil
}

func (st *state) exists(p string) bool { _, ok := st.lstat(p); return ok }

// movedOrigin maps a path inside a directory an earlier part of the line moved to
// where its data is now on disk: the path it had before the line's moves, of which
// there may be several (mv a b && mv b c). The disk does not show it until the line
// runs, so without this a later write or removal of the path reads as a creation of
// nothing, and what it destroys is never captured (#430). root is the moved
// directory's own place on disk. ok is false when p is not inside a moved directory,
// or its original was removed.
func (o *overlay) movedOrigin(p string) (orig, root string, ok bool) {
	if len(o.movedFrom) == 0 {
		return "", "", false
	}
	p = canonSpelling(p)
	for q := filepath.Dir(p); q != "/" && q != "."; q = filepath.Dir(q) {
		if _, moved := o.movedFrom[q]; !moved {
			continue
		}
		rel, err := filepath.Rel(q, p)
		if err != nil {
			return "", "", false
		}
		root = o.chainRoot(q)
		orig = filepath.Join(root, rel)
		// root itself is removed by the move; anything below it that the line removed
		// since is gone.
		for r := orig; r != root; r = filepath.Dir(r) {
			if o.removed[canonSpelling(r)] {
				return "", "", false
			}
		}
		return orig, root, true
	}
	return "", "", false
}

// madeInMoved reports that the line made orig, the origin of a path inside a moved
// folder whose own origin is root, through the folder's new name. Once something new
// is made at root, what the overlay holds under it belongs to that instead.
func (o *overlay) madeInMoved(root, orig string) bool {
	if _, remade := o.madeAt(root); remade {
		return false
	}
	_, made := o.madeAt(orig)
	return made
}

// diskTree maps a path that is, or is inside, a directory an earlier part of the line
// moved to the path its data has on disk now, which a listing of it must walk: the
// moved name does not exist on disk until the line runs. ok is false for a path that
// is not part of a moved directory.
func (st *state) diskTree(p string) (string, bool) {
	if _, ok := st.virt.movedFrom[canonSpelling(p)]; ok {
		return st.virt.chainRoot(p), true
	}
	orig, _, ok := st.virt.movedOrigin(p)
	return orig, ok
}

// isDir follows symlinks for real paths and consults the overlay for virtual ones.
func (st *state) isDir(p string) bool {
	if st.isLink(p) || st.throughLink(p) {
		// Whether a link the line made leads to a directory is not known.
		st.askLink()
		return false
	}
	if dir, ok := st.virt.madeAt(p); ok {
		return dir
	}
	if root, ok := st.virt.movedHere(p); ok {
		fi, err := os.Stat(root)
		return err == nil && fi.IsDir()
	}
	if orig, root, ok := st.virt.movedOrigin(p); ok {
		if st.virt.madeInMoved(root, orig) {
			return st.virt.created[canonSpelling(orig)]
		}
		fi, err := os.Stat(orig)
		return err == nil && fi.IsDir()
	}
	if st.virt.removedUnder(p) {
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

var privilegeWord = regexp.MustCompile(`(^|[\s;&|(])(sudo|doas|su|pkexec)(\s|$)`)

func hasPrivilege(text string) bool { return privilegeWord.MatchString(text) }

func (st *state) unresolved(c *call, why string) { st.issue(IssueUnresolved, c.src, why) }
func (st *state) opaque(c *call, why string)     { st.issue(IssueOpaque, c.src, why) }
func (st *state) unrec(c *call, why string)      { st.issue(IssueUnrecoverable, c.src, why) }

func (c *call) sub(argv []string) *call {
	n := *c
	n.name, n.args, n.aerr, n.words = argv[0], argv[1:], nil, nil
	return &n
}

var stdBinDirs = map[string]bool{"/bin": true, "/usr/bin": true, "/sbin": true, "/usr/sbin": true, "/usr/local/bin": true}

func (st *state) dispatch(c *call) {
	st.noteFindNamed(c)
	if strings.Contains(c.name, "/") {
		if !stdBinDirs[filepath.Dir(c.name)] {
			st.opaque(c, "runs "+c.name+" by path, which is not modelled")
			return
		}
		c.name = filepath.Base(c.name)
	}
	name := c.name
	if c.sc.funcs[name] {
		st.opaque(c, "runs the function "+name+", whose body is not analysed")
		return
	}
	if !st.shellState(c) {
		return
	}
	if c.sc.wd != unknownWD && name == "cd" {
		st.cd(c)
		return
	}
	if name == "cd" || name == "pushd" || name == "popd" {
		c.sc.wd = unknownWD
		c.sc.forget("OLDPWD")
		c.sc.forget("DIRSTACK")
		return
	}
	if name == "export" || name == "declare" || name == "local" || name == "readonly" || name == "typeset" {
		return // its assignments were applied by shellState
	}
	if name == "unset" || name == "read" || name == "mapfile" || name == "readarray" {
		st.forgetVars(c)
		return
	}
	if w, ok := wrappers[name]; ok {
		if !st.a.Compose {
			st.opaque(c, "composition disabled (ablation): wrapper not resolved through")
			return
		}
		st.wrapper(c, w)
		return
	}
	switch name {
	case "find":
		if !st.a.Compose {
			st.opaque(c, "composition disabled (ablation): find not resolved through")
			return
		}
		st.find(c)
		return
	case "xargs":
		if !st.a.Compose {
			st.opaque(c, "composition disabled (ablation): xargs not resolved through")
			return
		}
		st.xargs(c)
		return
	case "sh", "bash", "zsh", "dash", "ksh", "ash":
		if !st.a.Compose {
			st.opaque(c, "composition disabled (ablation): shell -c string not resolved through")
			return
		}
		st.shell(c)
		return
	case "eval":
		if !st.a.Compose {
			st.opaque(c, "composition disabled (ablation): eval not resolved through")
			return
		}
		// eval runs its arguments, joined by spaces, as shell: analyse that text.
		if !st.needArgs(c) {
			return
		}
		// It runs in the current shell, so its assignments and cd outlive it.
		an := st.a.analyzeText(st.ctx, strings.Join(c.args, " "), c.sc, st.depth+1, st.virt)
		st.an.merge(an)
		st.settle()
		return
	}
	if st.fed && readsKeystrokes(name, c.args) {
		st.opaque(c, name+" takes the input fed to it as editing commands")
		return
	}
	// Ahead of the reads: a variable can turn any of them into a program git runs.
	if name == "git" && gitVarSet(c.sc) {
		// The analysis goes on, so an approved line still has its copies taken.
		st.issue(IssueUnfollowed, c.src, "git runs with a variable the line set, which can name a program it runs or a file it writes")
	}
	// Ahead of the reads too: wget -qO- only reads until a settings file says otherwise.
	if name == "wget" && wgetSettingsChosen(c.sc, st.a.Env) {
		// The analysis goes on, so an approved line still has its copies taken.
		st.issue(IssueUnfollowed, c.src, "wget reads a settings file the line names, which can name a file to write")
	}
	if name == "wget" && wgetSends(wgetOpts(c.args)) {
		// Not unrec: the send cannot be taken back, but the line's file changes
		// can, so it asks and the plan is still copied first. The issue also
		// keeps the line from being run ahead of consent (ReadOnly).
		st.issue(IssueUnfollowed, c.src, wgetSendsWhy)
	}
	if readOnlyForm(name, c.args, c.aerr == nil) {
		return
	}
	if c.sc.wd == unknownWD {
		// Every rule checks whether its targets exist before recording an effect, and
		// nothing exists under a directory that is unknown, so a rule run here would
		// report "no effect" and the line would pass silently. It is unresolved instead,
		// even for an absolute path the rule could have placed: that costs a question.
		st.unresolved(c, errUnknownWD.Error())
		return
	}
	if len(st.virt.through) > 0 {
		through := st.namesThroughLink(c.sc.wd)
		for _, a := range c.args {
			if _, v, has := strings.Cut(a, "="); has && st.namesThroughLink(c.abs(v)) {
				through = true
			}
			if st.namesThroughLink(c.abs(a)) {
				through = true
			}
		}
		if through {
			st.unresolved(c, "names a path under a symlink that an earlier part of the line copied through, where the copied files are recorded under what the link leads to")
			return
		}
	}
	if r, ok := rules[name]; ok {
		st.knownLongOptions(c, name)
		r(st, c)
		return
	}
	if t, ok := stateTools[name]; ok {
		st.stateTool(c, t)
		return
	}
	if why, ok := unrecoverableNames[name]; ok || strings.HasPrefix(name, "mkfs") || strings.HasPrefix(name, "mkfs.") {
		if !ok {
			why = "creates a filesystem"
		}
		st.unrec(c, why)
		return
	}
	if interpreters[name] {
		if c.pc != nil && c.pc.idx > 0 && len(c.args) == 0 {
			st.unrec(c, "executes code piped in from another command")
			return
		}
		st.opaque(c, name+" runs arbitrary code; its effects are not modelled")
		return
	}
	st.opaque(c, "unknown command "+name)
}

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// forgetVars handles the builtins that unset or assign variables without an
// assignment word: unset, read, mapfile, readarray. Each variable they name is marked
// unset in the scope, so a later expansion of it fails and the command using it asks.
// Otherwise the variable keeps the value it had in the environment, which is not what
// bash expands: after `unset HOME`, "$HOME/x" is /x, not the home directory's x. Every
// argument shaped like a name is dropped, option values included, which can only make
// the analysis ask more. Names computed at run time cannot be known, so they ask.
func (st *state) forgetVars(c *call) {
	if c.aerr != nil {
		st.unresolved(c, "the variables "+c.name+" changes could not be determined")
		return
	}
	if c.name == "unset" && hasAny(c.args, "-f") {
		return // functions, which the analysis does not track
	}
	if c.name == "unset" {
		for _, a := range c.args {
			if identifier.MatchString(a) {
				c.sc.drop(a)
			} else {
				// A subscript (unset 'x[expr]') is arithmetic bash evaluates, so it
				// can assign another variable or run a command substitution.
				st.forgetTarget(c.sc, c.src, a)
			}
		}
		return
	}
	switch c.name {
	case "read":
		c.sc.forget("REPLY")
	case "mapfile", "readarray":
		c.sc.forget("MAPFILE")
	}
	for _, a := range c.args {
		if identifier.MatchString(a) {
			if c.sc.fixed[a] == 'i' {
				// Reading runtime input into an integer-attributed variable evaluates
				// that input as arithmetic, which may run a command substitution.
				st.opaque(c, "reads runtime input into an integer variable, evaluated as arithmetic")
			}
			c.sc.forget(a)
		} else {
			// A subscripted target (read 'x[expr]') evaluates the subscript as
			// arithmetic too; an option or its value has no leading name and is a no-op.
			st.forgetTarget(c.sc, c.src, a)
		}
	}
}

func (st *state) cd(c *call) {
	sc := c.sc
	lost := func() {
		sc.wd = unknownWD
		sc.forget("OLDPWD")
	}
	if c.aerr != nil {
		lost()
		return
	}
	var ops []string
	physical := false
	for _, a := range c.args {
		if !strings.HasPrefix(a, "-") || a == "-" {
			ops = append(ops, a)
		} else if i := strings.LastIndexAny(a, "LP"); i >= 0 {
			// Where both are given, bash takes the one named last.
			physical = a[i] == 'P'
		}
	}
	target := ""
	switch {
	case len(ops) == 0:
		home, set, ok := sc.lookup("HOME", st.a.Env)
		if !ok {
			lost()
			return
		}
		if !set || home == "" {
			return // cd fails: HOME not set
		}
		target = home
	case ops[0] == "-":
		lost()
		return
	default:
		target = ops[0]
	}
	// A tilde the shell left unexpanded (~-, ~+, ~N, ~user) names a folder the
	// analysis cannot work out, and cd then goes there, or fails, with no way to
	// tell which from here.
	if strings.HasPrefix(target, "~") {
		lost()
		return
	}
	// A relative name not starting with . or .. is looked up in CDPATH first.
	if !filepath.IsAbs(target) && target != "." && target != ".." && !strings.HasPrefix(target, "./") && !strings.HasPrefix(target, "../") {
		if cdpath, _, ok := sc.lookup("CDPATH", st.a.Env); !ok || cdpath != "" {
			lost()
			return
		}
	}
	// cd moves on the logical path, so a `..` past a link on disk is only read
	// physically under -P.
	st.checkDotDot(sc.wd, target, physical)
	p := absIn(sc, target)
	if st.isLink(p) || st.throughLink(p) {
		// The link is not on disk, so the directory it leads to is not known.
		lost()
		return
	}
	if physical {
		// -P leaves the shell in the folder a link leads to, and resolves links
		// before "..", where the textual path does not (#457). The path is resolved
		// as written: cleaning it first would drop a "..", and with it the link
		// before it.
		raw := target
		if !filepath.IsAbs(raw) {
			raw = sc.wd + "/" + raw
		}
		// The disk is followed here, so it must still say what the line will find.
		if st.goneLink(p) || st.underGoneLink(p) || st.staleWalk(raw, true, false) {
			lost()
			return
		}
		if _, err := filepath.EvalSymlinks(raw); err != nil && strings.Contains(target, "..") {
			lost()
			return
		}
		// The resolver git -C uses, so that cd and git cannot read a folder
		// differently. A folder the line makes is not on disk yet; what is above it
		// is.
		p = resolvedPath(gitChdir(c, sc.wd, target))
	}
	if st.isDir(p) {
		// isDir, not the disk alone: a folder the line made or moved into place is
		// not on disk yet, and staying put would resolve what follows in the wrong
		// folder (#478).
		old := sc.wd
		sc.wd, sc.cded = p, true
		sc.set("OLDPWD", old)
		return
	}
	// A link that leads nowhere yet may lead to a folder by the time cd runs.
	if st.staleWalk(p, true, false) {
		lost()
		return
	}
	// The directory does not exist, so cd fails and the shell stays where it was.
}
