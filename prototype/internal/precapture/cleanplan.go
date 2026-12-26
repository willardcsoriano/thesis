package precapture

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"mvdan.cc/sh/v3/syntax"
)

// Saving copies for a line that holds git clean means knowing what each part of
// it will remove while running none of it. Only git clean's own dry run is run
// (#306: the preview used to be the whole line with -n added, so every other
// part ran before anything was saved). That is exact only for a line made of
// cd, rm and one git clean, joined by ; or &&, with literal arguments: any
// other part can change what git clean removes, or lose something no copy here
// covers, and the person is told so before being asked.

// preview is one git clean dry run and the folder it runs in.
type preview struct{ dir, line string }

type cleanPlan struct {
	src      string
	found    bool // the line holds a git clean call
	complete bool // everything the line removes is in removes or a preview
	linked   bool // the starting folder is named through a symlink
	removes  []string
	previews []preview
	writes   []string // files a redirect writes, copied before the line runs

	funcs  map[string]bool // functions the line defines, which may run anything
	other  bool            // some part can do more than remove: cd, rm and git clean cannot
	moves  bool            // some part is mv or git mv
	unsure bool            // a cd may not get where the plan followed it
	astray bool            // something is removed or written after such a cd
}

func planClean(cmd, wd string) cleanPlan {
	p := &cleanPlan{src: cmd, complete: true, funcs: map[string]bool{}}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil {
		p.complete, p.other = false, true
		return *p
	}
	// git names files by where the folder really is, so paths are joined to that.
	dir, err := filepath.EvalSymlinks(wd)
	if err != nil {
		dir, p.complete = "", false
	}
	p.linked = err == nil && dir != filepath.Clean(wd)
	syntax.Walk(f, func(n syntax.Node) bool {
		if fn, ok := n.(*syntax.FuncDecl); ok {
			p.funcs[fn.Name.Value] = true
		}
		return true
	})
	for _, st := range f.Stmts {
		p.stmt(st, &dir)
	}
	return *p
}

// stmt adds st to the plan. dir is the folder it runs in, "" once that can no
// longer be told.
func (p *cleanPlan) stmt(st *syntax.Stmt, dir *string) {
	if st.Negated || st.Background || st.Coprocess || len(st.Redirs) > 0 {
		p.complete = false
	}
	if st.Background || st.Coprocess {
		// Run in a shell of its own: a cd there does not move this one.
		own := *dir
		dir = &own
	}
	// A redirect that fails skips the command, so a cd it goes with may not happen.
	if len(st.Redirs) > 0 && st.Cmd != nil && p.shifts(st.Cmd) {
		defer p.lose(dir)
	}
	p.redirects(st.Redirs, *dir)
	switch c := st.Cmd.(type) {
	case *syntax.CallExpr:
		p.call(c, dir)
	case *syntax.BinaryCmd:
		switch c.Op {
		case syntax.AndStmt:
			p.stmt(c.X, dir)
			p.stmt(c.Y, dir)
			// A cd after a command that can fail may be skipped, and what the
			// line does next then runs in the folder it started in.
			if p.shifts(c.Y) && !onlyCds(c.X) {
				p.lose(dir)
			}
		case syntax.OrStmt:
			p.complete = false
			p.stmt(c.X, dir)
			p.stmt(c.Y, dir)
			if p.shifts(c.Y) { // runs only when X failed
				p.lose(dir)
			}
		default: // a pipe: each side is its own shell
			p.complete = false
			x, y := *dir, *dir
			p.stmt(c.X, &x)
			p.stmt(c.Y, &y)
		}
	case *syntax.Block:
		p.complete = false
		for _, s := range c.Stmts {
			p.stmt(s, dir)
		}
	case *syntax.Subshell:
		p.complete = false
		sub := *dir
		for _, s := range c.Stmts {
			p.stmt(s, &sub)
		}
	default:
		p.complete = false
		if st.Cmd != nil {
			// A folder change inside if, for, while or case may happen, repeat
			// or cancel out, and what runs in it or after it is in a folder this
			// plan cannot name.
			if p.shifts(st.Cmd) {
				p.lose(dir)
			}
			syntax.Walk(st.Cmd, func(n syntax.Node) bool {
				if call, ok := n.(*syntax.CallExpr); ok {
					here := *dir
					p.call(call, &here)
				}
				return true
			})
		}
	}
}

func (p *cleanPlan) call(c *syntax.CallExpr, dir *string) {
	if len(c.Assigns) > 0 || len(c.Args) == 0 {
		p.complete = false
	}
	if len(c.Args) == 0 {
		return
	}
	name, _, ok := plainWord(c.Args[0])
	args := c.Args[1:]
	switch {
	case !ok || p.funcs[name]:
		// A name read at run time, or a function of the line, may be cd.
		p.other = true
		p.lose(dir)
	case folderMovers[name]:
		p.other = true
		p.lose(dir)
	case name == "command" || name == "builtin":
		// They run what follows them, as cd and rm for the plan's purposes.
		rest := args
		for len(rest) > 0 {
			if v, _, ok := plainWord(rest[0]); ok && (v == "-p" || v == "--") {
				rest = rest[1:]
				continue
			}
			break
		}
		if len(rest) > 0 {
			if v, _, ok := plainWord(rest[0]); !ok || strings.HasPrefix(v, "-") {
				p.other = true
				p.lose(dir)
				return
			}
			p.call(&syntax.CallExpr{Args: rest}, dir)
		}
	case ok && filepath.Base(name) == "mv":
		p.complete, p.other, p.moves = false, true, true
	case ok && name == "cd":
		if len(c.Assigns) > 0 { // CDPATH=x cd y
			p.lose(dir)
			return
		}
		*dir = p.cd(args, *dir)
	case ok && name == "rm":
		p.rm(args, *dir)
	case ok && name == "git" && len(args) > 0:
		if sub, _, ok := plainWord(args[0]); ok && sub == "clean" {
			p.gitClean(args[1:], *dir)
			return
		}
		p.complete, p.other = false, true
		p.moves = p.moves || behindOptions(args) == "mv"
		// git -C dir clean, git -c k=v clean: a git clean all the same, run
		// somewhere or some way the dry run here would not copy.
		p.found = p.found || behindOptions(args) == "clean"
	default:
		p.complete, p.other = false, true
	}
}

// redirects notes the files written by name. A redirect writes into the file
// itself, which a hardlink kept for undo shares, so only a copy keeps the old
// content.
func (p *cleanPlan) redirects(redirs []*syntax.Redirect, dir string) {
	for _, r := range redirs {
		switch r.Op {
		case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll, syntax.RdrInOut:
		default:
			continue
		}
		p.other = true
		p.astray = p.astray || p.unsure
		v, glob, ok := plainWord(r.Word)
		if !ok || glob || (dir == "" && !filepath.IsAbs(v)) {
			continue
		}
		if !filepath.IsAbs(v) {
			v = filepath.Join(dir, v)
		}
		if fi, err := os.Stat(v); err == nil && fi.Mode().IsRegular() {
			p.writes = append(p.writes, v)
		}
	}
}

// behindOptions is the git subcommand that follows git's own options.
func behindOptions(args []*syntax.Word) string {
	for i := 0; i < len(args); i++ {
		v, _, ok := plainWord(args[i])
		switch {
		case ok && (v == "-C" || v == "-c" || v == "--git-dir" || v == "--work-tree" || v == "--namespace"):
			i++
		case ok && strings.HasPrefix(v, "-"):
		default:
			return v
		}
	}
	return ""
}

// cd returns the folder after cd args, or "" when it cannot be followed, and
// notes when it may not get there. A cd that fails at run time leaves what
// follows ; in the folder above, which was never previewed, so it must be sure
// to succeed: the folder not removed before it, one that may be entered, and no
// symlink, where the shell's ".." and the kernel's differ. That holds for the
// starting folder too: bash takes ".." from the name it was started under. An
// unsure folder is still followed, so that what it holds is saved.
func (p *cleanPlan) cd(args []*syntax.Word, dir string) string {
	// -L and -P differ only where a symlink is on the way, which is not sure.
	for len(args) > 0 {
		v, _, ok := plainWord(args[0])
		if !ok || (v != "-L" && v != "-P" && v != "--") {
			break
		}
		args = args[1:]
		if v == "--" {
			break
		}
	}
	if len(args) == 1 && dir != "" {
		to, glob, ok := plainWord(args[0])
		if ok && !glob && to != "" && !strings.HasPrefix(to, "-") &&
			(os.Getenv("CDPATH") == "" || filepath.IsAbs(to) || strings.HasPrefix(to, ".")) {
			dots := slices.Contains(strings.Split(to, "/"), "..")
			asWritten := to
			if !filepath.IsAbs(to) {
				asWritten = dir + string(filepath.Separator) + to
				to = filepath.Join(dir, to)
			}
			if fi, err := os.Stat(to); err == nil && fi.IsDir() {
				// Both spellings must reach the same folder, with no symlink
				// on the way: "nx/.." cleans to a folder the shell refuses.
				const mayEnter = 1 // X_OK
				real, err := filepath.EvalSymlinks(asWritten)
				sure := err == nil && filepath.Clean(real) == to && syscall.Access(to, mayEnter) == nil &&
					!p.found && !p.gone(to) && !(dots && (p.linked || len(p.removes) > 0))
				if !sure {
					p.complete, p.unsure = false, true
				}
				if err == nil {
					return real
				}
				return to
			}
		}
	}
	p.complete, p.unsure = false, true
	return ""
}

// gone reports that an earlier removal takes dir, or a folder above it, away.
func (p *cleanPlan) gone(dir string) bool {
	return slices.ContainsFunc(p.removes, func(r string) bool {
		if parent, err := filepath.EvalSymlinks(filepath.Dir(r)); err == nil {
			r = filepath.Join(parent, filepath.Base(r))
		}
		return dir == r || strings.HasPrefix(dir, r+string(filepath.Separator))
	})
}

func (p *cleanPlan) rm(args []*syntax.Word, dir string) {
	p.astray = p.astray || p.unsure
	if dir == "" {
		p.complete, p.astray = false, true
		return
	}
	operandsOnly := false
	for _, w := range args {
		v, glob, ok := plainWord(w)
		if !ok {
			p.complete = false
			continue
		}
		if !operandsOnly && v == "--" {
			operandsOnly = true
			continue
		}
		if !operandsOnly && strings.HasPrefix(v, "-") {
			continue
		}
		// Joining cleans "..", which after a symlink is not where rm goes, and
		// drops a trailing "/", with which rm follows a symlink.
		if slices.Contains(strings.Split(v, "/"), "..") || strings.HasSuffix(v, "/") && isSymlink(dir, v) {
			p.complete = false
		}
		// Go reads [!a] and [[:alpha:]] differently from the shell, and a
		// folder name holding a pattern character as a pattern.
		if glob && (strings.Contains(v, "[") || strings.ContainsAny(dir, `*?[\`)) {
			p.complete = false
		}
		if !filepath.IsAbs(v) {
			v = filepath.Join(dir, v)
		}
		targets := []string{v}
		if glob {
			matches, err := filepath.Glob(v)
			if err != nil {
				p.complete = false
			}
			// The shell's * leaves dot files alone; Go's does not.
			dots := strings.HasPrefix(filepath.Base(v), ".")
			targets = slices.DeleteFunc(matches, func(m string) bool {
				return !dots && strings.HasPrefix(filepath.Base(m), ".")
			})
		}
		for _, t := range targets {
			// Removing what tells git clean what to leave alone changes what
			// it removes after the dry run has answered.
			rel, err := filepath.Rel(dir, t)
			parts := strings.Split(rel, string(filepath.Separator))
			if err != nil || parts[0] == ".." || filepath.Base(t) == ".gitignore" || slices.Contains(parts, ".git") {
				p.complete = false
			}
			p.removes = append(p.removes, t)
		}
	}
}

func isSymlink(dir, v string) bool {
	v = strings.TrimRight(v, "/")
	if !filepath.IsAbs(v) {
		v = filepath.Join(dir, v)
	}
	fi, err := os.Lstat(v)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// gitClean adds the dry run of one git clean call. Only flags known to leave a
// dry run dry are passed on, and every path goes after "--", where no name can
// be read as an option such as --no-dry-run.
func (p *cleanPlan) gitClean(args []*syntax.Word, dir string) {
	// A second git clean can remove what the first one's removals left
	// unprotected (an untracked .gitignore).
	if p.found {
		p.complete = false
	}
	p.found = true
	var flags, paths []string
	operandsOnly, pattern, dry := false, false, false
	for _, w := range args {
		v, glob, ok := plainWord(w)
		if !ok {
			p.complete = false
			return
		}
		// The shell expands a pattern when git clean runs, not when the dry
		// run does: after a removal it can name different files (with no match
		// left it is passed as written), and one starting with the pattern can
		// be read as an option.
		if glob && (len(p.removes) > 0 || !operandsOnly && strings.ContainsAny(v[:1], "*?[")) {
			p.complete = false
		}
		src := p.src[w.Pos().Offset():w.End().Offset()]
		switch {
		case pattern:
			flags, pattern = append(flags, src), false
		case operandsOnly:
			paths = append(paths, src)
		case v == "--":
			operandsOnly = true
		case v == "--quiet":
			// A quiet dry run prints nothing, which would read as nothing to save.
		case v == "--force", strings.HasPrefix(v, "--exclude="):
			flags = append(flags, src)
		case v == "--dry-run":
			dry = true
		case v == "-e":
			flags, pattern = append(flags, src), true
		case strings.HasPrefix(v, "-e"):
			flags = append(flags, src)
		case len(v) > 1 && v[0] == '-' && strings.Trim(v[1:], "fdxXqn") == "":
			dry = dry || strings.Contains(v, "n")
			if rest := strings.ReplaceAll(v, "q", ""); rest != "-" {
				flags = append(flags, rest)
			}
		case strings.HasPrefix(v, "-"):
			p.complete = false
			return
		default:
			paths = append(paths, src)
		}
	}
	if dry {
		return // removes nothing
	}
	if dir == "" || pattern {
		p.complete = false
		return
	}
	line := "LC_ALL=C git -c core.fsmonitor=false -c core.hooksPath=/dev/null -c core.quotePath=false clean -n " +
		strings.Join(flags, " ") + " -- " + strings.Join(paths, " ")
	p.previews = append(p.previews, preview{dir, line})
}

// plainWord returns a word the shell takes as written, apart from filename
// expansion (glob): no variable, substitution, brace, tilde or escape.
func plainWord(w *syntax.Word) (value string, glob, ok bool) {
	var b strings.Builder
	quotedMeta := false
	quoted := func(s string) {
		quotedMeta = quotedMeta || strings.ContainsAny(s, "*?[")
		b.WriteString(s)
	}
	for i, part := range w.Parts {
		switch x := part.(type) {
		case *syntax.Lit:
			if strings.ContainsAny(x.Value, `\{`) || (i == 0 && strings.HasPrefix(x.Value, "~")) {
				return "", false, false
			}
			glob = glob || strings.ContainsAny(x.Value, "*?[")
			b.WriteString(x.Value)
		case *syntax.SglQuoted:
			if x.Dollar {
				return "", false, false
			}
			quoted(x.Value)
		case *syntax.DblQuoted:
			if x.Dollar {
				return "", false, false
			}
			for _, in := range x.Parts {
				l, isLit := in.(*syntax.Lit)
				if !isLit || strings.Contains(l.Value, `\`) {
					return "", false, false
				}
				quoted(l.Value)
			}
		default:
			return "", false, false
		}
	}
	// Quoted and unquoted pattern characters in one word cannot be told apart
	// once joined.
	if glob && quotedMeta {
		return "", false, false
	}
	return b.String(), glob, true
}

// unquotePath undoes git's quoting of an unusual file name.
func unquotePath(p string) (string, bool) {
	if !strings.HasPrefix(p, `"`) {
		return p, true
	}
	u, err := strconv.Unquote(p)
	return u, err == nil
}

// outermost drops repeats and paths inside another listed directory, which is
// saved, and put back, with everything in it.
func outermost(paths []string) []string {
	listed := map[string]bool{}
	for _, p := range paths {
		listed[filepath.Clean(p)] = true
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		p = filepath.Clean(p)
		skip := seen[p]
		for d := filepath.Dir(p); d != filepath.Dir(d); d = filepath.Dir(d) {
			skip = skip || listed[d]
		}
		seen[p] = true
		if !skip {
			out = append(out, p)
		}
	}
	return out
}

// lose notes that the folder the line is in can no longer be told.
func (p *cleanPlan) lose(dir *string) {
	p.complete, p.unsure = false, true
	*dir = ""
}

// folderMovers are the builtins whose effect on the folder the plan cannot
// follow: it gives the folder up when it meets one. They are names the plan
// reads, not programs it starts.
var folderMovers = map[string]bool{"pushd": true, "popd": true, "eval": true, "source": true, ".": true}

// movers are the commands that may change the folder the shell is in.
func movers(name string) bool {
	return folderMovers[name] || name == "cd" || name == "command" || name == "builtin"
}

// shifts reports whether running n may change the folder of the shell it runs
// in. A command whose name is not known until it runs, or is a function the
// line defines, may. A substitution or subshell has a shell of its own.
func (p *cleanPlan) shifts(n syntax.Node) bool {
	found := false
	syntax.Walk(n, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst, *syntax.Subshell:
			return false
		case *syntax.CallExpr:
			if len(x.Args) > 0 {
				name, _, ok := plainWord(x.Args[0])
				found = found || !ok || p.funcs[name] || movers(name)
			}
		}
		return !found
	})
	return found
}

// onlyCds reports whether st is nothing but cd calls joined by &&: each one
// that may fail is already marked as unsure, so what follows is followed.
func onlyCds(st *syntax.Stmt) bool {
	if st.Negated || st.Background || st.Coprocess || len(st.Redirs) > 0 {
		return false
	}
	switch c := st.Cmd.(type) {
	case *syntax.CallExpr:
		return len(c.Assigns) == 0 && len(c.Args) > 0 && c.Args[0].Lit() == "cd"
	case *syntax.BinaryCmd:
		return c.Op == syntax.AndStmt && onlyCds(c.X) && onlyCds(c.Y)
	}
	return false
}
