package effects

import (
	"path/filepath"
	"regexp"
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
var setsNoClobber = regexp.MustCompile(`\bset\s+(-[A-Za-z]*C|-o\s+noclobber)\b`)

const (
	mayRead  = 4 // access(2) R_OK
	mayWrite = 2 // access(2) W_OK
)

// unopened asks when bash may fail to open the redirect r, and reports whether it
// asked. A redirect on a command that is the whole line is left alone: the command
// does not run, and nothing is left to misread.
func (st *state) unopened(r *syntax.Redirect, sc *scope) bool {
	if r.Word == nil || sc.wd == unknownWD || st.oneCommandLine() {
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
	f, err := st.expand([]*syntax.Word{r.Word}, sc)
	if err != nil || len(f) != 1 {
		return false // the caller asks about a target it cannot determine
	}
	if dup {
		// <&N and >&N copy a descriptor, which must be open: 0, 1 and 2 are. >&word
		// with any other word writes a file.
		if n, err := strconv.Atoi(f[0]); err == nil {
			if n > 2 {
				st.issue(IssueUnresolved, st.text(r), "copies descriptor "+f[0]+", which may not be open"+whyNotOpened)
				return true
			}
			return false
		}
		if f[0] == "-" || r.Op == syntax.DplIn {
			return false
		}
	}
	p := absIn(sc, f[0])
	if strings.HasPrefix(p, "/dev/") {
		return false // bash reads some of these names itself (/dev/tcp, /dev/fd)
	}
	why := st.whyUnopened(p, reads, r.Op == syntax.RdrOut)
	if why == "" && !st.reachable(sc, f[0], false) {
		// e/nope/../keep reads as e/keep once cleaned, and bash cannot walk it.
		why = "opens " + f[0] + ", a path with a name on the way that is not a folder"
	}
	if why == "" {
		return false
	}
	st.issue(IssueUnresolved, st.text(r), why+whyNotOpened)
	return true
}

// whyUnopened says why the file p may not open for reading (reads) or for writing, or
// "" when nothing found says so. clobbers is true for a plain >.
func (st *state) whyUnopened(p string, reads, clobbers bool) string {
	dir := filepath.Dir(p)
	there := st.exists(p)
	// A name the line took away or made only where an earlier part ran may or may
	// not be there.
	inDoubt := func(q string) bool { return st.virt.unrun[canonSpelling(q)] || st.virt.wasRemoved(q) }
	switch {
	case reads && !there:
		return "reads " + p + ", which is not there"
	case reads && inDoubt(p):
		return "reads " + p + ", which an earlier part of the line may have made or taken away"
	case reads && onDisk(p) && syscall.Access(p, mayRead) != nil:
		return "reads " + p + ", which cannot be read"
	case reads:
		return ""
	case !st.isDir(dir):
		return "opens " + p + " in a folder that is not there"
	case inDoubt(dir):
		return "opens " + p + " in a folder that an earlier part of the line may have made or taken away"
	case onDisk(p) && syscall.Access(p, mayWrite) != nil && syscall.Access(p, mayRead) == nil:
		// One that cannot be read either is left to the copy taken before the line
		// runs: that copy fails, and the line is not run at all.
		return "writes " + p + ", which cannot be written"
	case !there && onDisk(dir) && syscall.Access(dir, mayWrite) != nil:
		return "makes " + p + " in a folder that cannot be written"
	case there && clobbers && setsNoClobber.MatchString(st.src):
		return "writes " + p + " with noclobber set, which refuses a file that is there"
	}
	return ""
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
