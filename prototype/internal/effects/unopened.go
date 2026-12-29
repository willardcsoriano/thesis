package effects

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"mvdan.cc/sh/v3/syntax"
)

// A redirect bash cannot open stops the command it hangs on, or the whole block or
// loop, before it starts, while the rules read it as run. A `mkdir new < nope` was
// taken to have made its folder, and the move after it was undone as one into the
// folder (#618). Such a redirect asks, without trying to say what the line does after
// a failure it did not expect. No plan is kept for such a line: undo then works from
// the copies taken of the files the line names, which put back more than a plan that
// took the folder as made.

const whyNotOpened = ", so what it hangs on may not run and what follows is not predictable"

// setsNoClobber matches a line that turns on noclobber, under which > onto a file
// that is there fails.
// It may be one letter among several (set -Cx) or come after other options (set -x -C,
// set -u -o noclobber). A line that sets it through shopt asks already.
var setsNoClobber = regexp.MustCompile(`\bset(\s+[-+]?\w+)*\s+(-\w*C\w*|-o\s+noclobber)\b`)

// bashSocket matches the names bash opens as a connection, not as a file.
var bashSocket = regexp.MustCompile(`^/dev/(tcp|udp)/`)

// fdPath matches a path that names a descriptor of the process that opens it.
var fdPath = regexp.MustCompile(`^/(?:dev/fd|proc/self/fd)/([0-9]+)$`)

const (
	mayRead  = 4 // access(2) R_OK
	mayWrite = 2 // access(2) W_OK
)

// unopened asks when bash may fail to open the redirect r, and reports whether it
// asked. A redirect on a command that is the whole line is left alone: the command
// does not run, and nothing is left to misread.
func (st *state) unopened(r *syntax.Redirect, sc *scope) bool {
	if r.Word == nil || sc.wd == unknownWD || st.oneCommandLine() || st.lastAndOnlyPrints(r) {
		return false
	}
	reads, dup := false, false
	switch r.Op {
	case syntax.RdrIn:
		reads = true
	case syntax.DplIn, syntax.DplOut:
		dup = true
	case syntax.RdrOut, syntax.AppOut, syntax.ClbOut, syntax.RdrInOut, syntax.RdrAll, syntax.AppAll:
	default:
		return false
	}
	if len(r.Word.Parts) == 1 {
		if _, ok := r.Word.Parts[0].(*syntax.ProcSubst); ok {
			return false // < <(cmd) reads a pipe bash itself opens
		}
	}
	f, err := st.expand([]*syntax.Word{r.Word}, sc)
	if err != nil || len(f) != 1 {
		// A word with no value known, or one that comes to several words or to none,
		// is one bash may refuse (an empty name, an ambiguous redirect). The caller
		// asks about a target it would write; nothing asks about one only read.
		if reads || r.Op == syntax.DplIn {
			st.issue(IssueUnresolved, st.text(r), "opens a name that is not known here, or is not one word"+whyNotOpened)
			return true
		}
		return false
	}
	if dup {
		// <&N and >&N copy a descriptor, which must be open: 0, 1 and 2 are. N- moves
		// it, and - closes one. Any other word after <& is refused, and so is one
		// after N>& for an N other than 1; a plain >&word writes a file.
		fd := strings.TrimSuffix(f[0], "-")
		if n, err := strconv.Atoi(fd); err == nil {
			if n > 2 {
				st.issue(IssueUnresolved, st.text(r), "copies descriptor "+fd+", which may not be open"+whyNotOpened)
				return true
			}
			return false
		}
		if f[0] == "-" {
			return false
		}
		if r.Op == syntax.DplIn || r.N != nil && r.N.Value != "1" {
			st.issue(IssueUnresolved, st.text(r), "copies "+f[0]+", which is not a descriptor"+whyNotOpened)
			return true
		}
	}
	p := absIn(sc, f[0])
	if m := fdPath.FindStringSubmatch(p); m != nil {
		// The descriptors of this process are not the line's: only 0, 1 and 2 are
		// known to be open there. Any other name under /dev is read like a file: one
		// that is not there does not open.
		if n, err := strconv.Atoi(m[1]); err != nil || n > 2 {
			st.issue(IssueUnresolved, st.text(r), "opens descriptor "+m[1]+", which may not be open"+whyNotOpened)
			return true
		}
		return false
	}
	if bashSocket.MatchString(p) {
		// Not a file: bash connects, and the network rule asks about what is read.
		return false
	}
	if strings.HasSuffix(f[0], "/") && (!reads || !st.isDir(p)) {
		st.issue(IssueUnresolved, st.text(r), "opens "+f[0]+", which is written as a folder"+whyNotOpened)
		return true
	}
	// Under noclobber >, &> and >& refuse a file that is there; >| and >> do not.
	why, kind := st.whyUnopened(p, reads, r.Op == syntax.RdrOut || r.Op == syntax.RdrAll || r.Op == syntax.DplOut)
	if why == "" && !st.reachable(sc, f[0], false) {
		// e/nope/../keep reads as e/keep once cleaned, and bash cannot walk it.
		why = "opens " + f[0] + ", a path with a name on the way that is not a folder"
		kind = IssueUnresolved
	}
	if why == "" {
		return false
	}
	// The one question that keeps the plan is about a file read, which changes nothing
	// the plan would list.
	st.issue(kind, st.text(r), why+whyNotOpened)
	return true
}

// whyUnopened says why the file p may not open for reading (reads) or for writing, or
// "" when nothing found says so, and which kind of question that is. clobbers is true
// for a plain >.
//
// A name an earlier part of the line removed or moved away is one the analysis does
// not follow: the line may have made it again, as in `rm s; sort a > s; sort < s`.
// Reading one keeps the plan, as making such a name again does (askRemade), since
// undo for those lines works from it; writing into such a folder is askRemade's own
// question. The others drop the plan.
func (st *state) whyUnopened(p string, reads, clobbers bool) (string, IssueKind) {
	dir := filepath.Dir(p)
	there := st.exists(p)
	onCondition := func(q string) bool { return st.virt.unrun[canonSpelling(q)] }
	switch {
	case reads && !there:
		return "reads " + p + ", which is not there", IssueUnresolved
	case reads && onCondition(p):
		return "reads " + p + ", which an earlier part of the line makes only where it runs", IssueUnresolved
	case reads && st.virt.wasRemoved(p):
		return "reads " + p + ", which an earlier part of the line may have taken away", IssueUnfollowed
	case reads && onDisk(p) && syscall.Access(p, mayRead) != nil:
		return "reads " + p + ", which cannot be read", IssueUnresolved
	case reads:
		return "", 0
	case !st.isDir(dir):
		return "opens " + p + " in a folder that is not there", IssueUnresolved
	case onCondition(dir):
		return "opens " + p + " in a folder that an earlier part of the line makes only where it runs", IssueUnresolved
	case onDisk(p) && syscall.Access(p, mayWrite) != nil && syscall.Access(p, mayRead) == nil:
		// One that cannot be read either is left to the copy taken before the line
		// runs: that copy fails, and the line is not run at all.
		return "writes " + p + ", which cannot be written", IssueUnresolved
	case !there && onDisk(dir) && syscall.Access(dir, mayWrite) != nil:
		return "makes " + p + " in a folder that cannot be written", IssueUnresolved
	case there && clobbers && setsNoClobber.MatchString(st.src) && !special(p):
		return "writes " + p + " with noclobber set, which refuses a file that is there", IssueUnresolved
	}
	return "", 0
}

// printsOnly are the commands that change no file themselves: with a redirect that
// does not open, the one thing not done is the write the redirect asked for.
var printsOnly = strings.Fields(`echo printf : true`)

// lastAndOnlyPrints reports whether r is on the last command of the line as typed and
// that command only prints, as in `mv a b && mv b c; echo done >> c/log`. Nothing
// comes after it to be misread, and it leaves nothing undone but its own write.
func (st *state) lastAndOnlyPrints(r *syntax.Redirect) bool {
	if st.depth != 0 {
		return false
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(st.src), "")
	if err != nil || len(f.Stmts) == 0 {
		return false
	}
	s := f.Stmts[len(f.Stmts)-1]
	x, ok := s.Cmd.(*syntax.CallExpr)
	if !ok || s.Background || s.Coprocess || len(x.Args) == 0 || !slices.Contains(printsOnly, x.Args[0].Lit()) {
		return false
	}
	return slices.ContainsFunc(s.Redirs, func(o *syntax.Redirect) bool { return o.OpPos.Offset() == r.OpPos.Offset() })
}

// special reports whether p is on the disk and is not a regular file, as /dev/null is
// not: noclobber lets those be written.
func special(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.Mode().IsRegular()
}

// oneCommandLine reports whether the line as typed is a single simple command.
func (st *state) oneCommandLine() bool {
	if st.depth != 0 {
		return false
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(st.src), "")
	if err != nil || len(f.Stmts) != 1 {
		return false
	}
	_, call := f.Stmts[0].Cmd.(*syntax.CallExpr)
	return call
}
