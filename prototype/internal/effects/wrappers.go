package effects

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ---- transparent wrappers: sudo, env, nohup, timeout ... ----

type wrapperSpec struct {
	withArg     string // short options that take a value
	longWithArg []string
	positional  int  // positional arguments before the command (timeout DURATION)
	assigns     bool // skips leading VAR=value words
	// longNames, when set, are all of the wrapper's long options. getopt_long
	// takes any unambiguous prefix of one (env --ignore-env), so a prefix is read
	// as the option it names, and a long option that names none, or more than
	// one, is not modelled and asks.
	longNames []string
}

var wrappers = map[string]wrapperSpec{
	"sudo": {withArg: "ugCDhprtTU", longWithArg: []string{"user", "group", "chdir", "host", "prompt", "role", "type"}, assigns: true},
	"doas": {withArg: "uC"},
	"env": {withArg: "uSCa", assigns: true,
		longWithArg: []string{"unset", "chdir", "split-string", "argv0"},
		longNames: []string{"argv0", "ignore-environment", "null", "unset", "chdir", "split-string", "block-signal",
			"default-signal", "ignore-signal", "list-signal-handling", "debug", "help", "version"}},
	"nohup":    {},
	"nice":     {withArg: "n", longWithArg: []string{"adjustment"}},
	"ionice":   {withArg: "cnp", longWithArg: []string{"class", "classdata", "pid"}},
	"timeout":  {withArg: "sk", longWithArg: []string{"signal", "kill-after"}, positional: 1},
	"stdbuf":   {withArg: "ioe", longWithArg: []string{"input", "output", "error"}},
	"setsid":   {},
	"command":  {},
	"builtin":  {},
	"exec":     {withArg: "a"},
	"unbuffer": {},
}

// longPrefix spells out a long option as getopt_long reads it: "--name" or
// "--name=value", where name is one of names or an unambiguous prefix of exactly
// one of them. It reports false for a name that matches none, or several.
func longPrefix(a string, names []string) (string, bool) {
	name, val, hasVal := strings.Cut(a[2:], "=")
	for _, n := range names {
		if n == name {
			return a, true
		}
	}
	match := ""
	for _, n := range names {
		if strings.HasPrefix(n, name) && name != "" {
			if match != "" {
				return "", false
			}
			match = n
		}
	}
	if match == "" {
		return "", false
	}
	if hasVal {
		return "--" + match + "=" + val, true
	}
	return "--" + match, true
}

var assignWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

func (st *state) wrapper(c *call, w wrapperSpec) {
	if c.aerr != nil {
		st.unresolved(c, "arguments could not be determined: "+c.aerr.Error())
		return
	}
	long := setOf(strings.Join(w.longWithArg, " "))
	args := c.args
	// opts are the wrapper's own options, before the command it runs, each with its
	// value: "-C" or "--chdir", as spelled.
	type opt struct{ name, val string }
	var opts []opt
	i := 0
scan:
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--":
			i++
			break scan
		case strings.HasPrefix(a, "--"):
			if len(w.longNames) > 0 {
				full, ok := longPrefix(a, w.longNames)
				if !ok {
					st.unresolved(c, c.name+" option "+a+" is not one the analysis knows, or is ambiguous")
					return
				}
				a = full
			}
			if name, val, ok := strings.Cut(a, "="); ok {
				opts = append(opts, opt{name, val})
			} else if long[a[2:]] && i+1 < len(args) {
				opts = append(opts, opt{a, args[i+1]})
				i++
			} else {
				opts = append(opts, opt{a, ""})
			}
		case len(a) > 1 && a[0] == '-':
			cl := a[1:]
			for j := 0; j < len(cl); j++ {
				name := "-" + string(cl[j])
				if strings.ContainsRune(w.withArg, rune(cl[j])) {
					val := cl[j+1:]
					if val == "" && i+1 < len(args) {
						i++
						val = args[i]
					}
					opts = append(opts, opt{name, val})
					break
				}
				opts = append(opts, opt{name, ""})
			}
		default:
			break scan
		}
		i++
	}
	first := i
	for k := 0; k < w.positional && i < len(args); k++ {
		i++
	}
	if i < len(args) {
		names, vals := make([]string, len(opts)), make([]string, len(opts))
		for k, o := range opts {
			names[k], vals[k] = o.name, o.val
		}
		if wrapperRefuses(c.name, names, vals, args[first:i], w.positional, args[i]) && !st.aloneOnLine(c.name) {
			// No plan is kept: the copies taken of the files the line names put back
			// more than a plan that read the command as run.
			st.unresolved(c, c.name+whyMayRefuse)
		}
	}
	var assigns []string
	if w.assigns {
		for i < len(args) && assignWord.MatchString(args[i]) {
			assigns = append(assigns, args[i])
			i++
		}
	}
	// What the wrapped command runs with: a directory to run in (env -C, sudo -D), the
	// variables env sets or removes, an environment cleared (env -i, exec -c) or reset
	// (sudo, doas), in which no variable of this shell is known.
	dir, cleared := "", c.name == "sudo" || c.name == "doas"
	var unsets []string
	for _, o := range opts {
		switch {
		case c.name == "command" && (o.name == "-v" || o.name == "-V"):
			return // command -v NAME looks the name up and runs nothing
		case c.name == "env" && (o.name == "-S" || o.name == "--split-string"):
			st.opaque(c, "env -S splits a string into the command it runs, which is not modelled")
			return
		case (c.name == "env" && o.name == "-C") || o.name == "--chdir" || (c.name == "sudo" && o.name == "-D"):
			dir = o.val
		case c.name == "env" && (o.name == "-u" || o.name == "--unset"):
			unsets = append(unsets, o.val)
		case c.name == "env" && (o.name == "-i" || o.name == "--ignore-environment"),
			c.name == "exec" && o.name == "-c":
			cleared = true
		}
	}
	if i >= len(args) {
		if c.name == "sudo" && hasAny(args, "-i", "-s") {
			st.opaque(c, "opens an interactive root shell")
		}
		return
	}
	inner := c.sub(args[i:])
	if c.name == "sudo" || c.name == "doas" || c.priv {
		inner.priv = true
	}
	if dir != "" || len(assigns) > 0 || len(unsets) > 0 || cleared {
		// A separate process: what it changes does not reach this shell.
		isc := c.sc.clone()
		if dir != "" {
			if isc.wd == unknownWD {
				st.unresolved(c, errUnknownWD.Error())
				return
			}
			p := st.rawAbs(isc, dir)
			// isDir and not the disk alone, as for cd: the line may have made or
			// moved the folder into place (#474).
			if st.staleWalk(p, true, false) {
				st.askStaleWalk()
				return
			}
			if !st.isDir(p) {
				return // the wrapper cannot change to it, and runs nothing
			}
			isc.wd = p
		}
		if cleared {
			isc.vars, isc.envUnknown = map[string]string{}, true
		}
		for _, k := range unsets {
			isc.drop(k)
		}
		for _, kv := range assigns {
			k, v, _ := strings.Cut(kv, "=")
			if behaviourVars[k] {
				st.unresolved(c, "runs with "+k+" changed, which changes how it is found or what it loads")
				return
			}
			isc.set(k, v)
		}
		inner.sc = isc
	}
	st.dispatch(inner)
}

// ---- sh -c ----

func (st *state) shell(c *call) {
	if !st.needArgs(c) {
		return
	}
	args := c.args
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			i = len(args)
		case a == "-o" || a == "+o":
			i++
		case strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.HasSuffix(a, "c"):
			if i+1 < len(args) {
				an := st.a.analyzeText(st.ctx, args[i+1], c.sc.clone(), st.depth+1, st.virt)
				st.an.merge(an)
				st.settle()
				return
			}
			return
		case strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+"):
		default:
			if strings.HasPrefix(a, "/dev/fd/") {
				st.unrec(c, "executes code from a process substitution")
				return
			}
			st.opaque(c, "runs the script file "+a+", which is not modelled")
			return
		}
	}
	if c.pc != nil && c.pc.idx > 0 {
		st.unrec(c, "executes code piped in from another command")
		return
	}
	st.opaque(c, "starts a shell whose input is not visible")
}

// ---- find ----

var findActionTokens = setOf("-delete -exec -execdir -ok -okdir -fprint -fprint0 -fprintf -fls")

type findAct struct {
	kind  string // delete | exec | execdir
	inner []string
	plus  bool
	// guarded reports that whether this action runs on a file depends on the result
	// of a command find runs first, in a way the rewritten expression cannot show.
	guarded bool
	// stale reports that a test of a file's state stands between an action that
	// changes files and this one, so the files listed for it beforehand are those
	// the test passed before that change, and find may act on others.
	stale bool
	// watched reports that the expression has a test of a file's state, so a
	// command that changes a file other than the one it is run for may change
	// which files the expression goes on to match.
	watched bool
}

// findArgTests are find's tests and options that take one argument. The argument is
// find's to read, whatever it looks like: in `-name -delete` nothing is deleted.
var findArgTests = setOf("-amin -anewer -atime -cmin -cnewer -context -ctime -files0-from -fstype -gid -group " +
	"-ilname -iname -inum -ipath -iregex -iwholename -links -lname -maxdepth -mindepth -mmin -mtime -name -newer " +
	"-path -perm -regex -regextype -samefile -size -type -uid -used -user -wholename -xtype")

func findTakesArg(t string) bool {
	// -newerXY compares two of a file's times, named by its last two letters.
	return findArgTests[t] || len(t) == len("-newerXY") && strings.HasPrefix(t, "-newer")
}

// findExecEnd returns the index of the word that ends the command of an -exec that
// starts at expr[from], read as GNU find reads it: at the first `;`, or at a `+`
// that comes straight after a word holding `{}`, which -ok and -okdir do not take.
// A `+` anywhere else is an argument of the command (round 8's N372: `-exec echo
// '+' \;` was ended at the `+`, the `;` left over made find refuse the rewritten
// expression, and the empty answer read as nothing to change).
func findExecEnd(expr []string, from int, plusAllowed bool) (end int, plus bool, err error) {
	braces, last := 0, false
	for k := from; k < len(expr); k++ {
		switch {
		case expr[k] == ";":
			if k == from {
				return 0, false, fmt.Errorf("no command")
			}
			return k, false, nil
		case expr[k] == "+" && last && plusAllowed:
			// find refuses these two forms, so nothing would run.
			if expr[k-1] != "{}" {
				return 0, false, fmt.Errorf("{} must stand alone before +")
			}
			if braces > 1 {
				return 0, false, fmt.Errorf("more than one {} before +")
			}
			return k, true, nil
		}
		if last = strings.Contains(expr[k], "{}"); last {
			braces++
		}
	}
	return 0, false, fmt.Errorf("no ; or {} + ends it")
}

func splitFind(args []string) (pre, paths, expr []string) {
	i := 0
	for i < len(args) && (args[i] == "-H" || args[i] == "-L" || args[i] == "-P" || strings.HasPrefix(args[i], "-D") || strings.HasPrefix(args[i], "-O")) {
		pre = append(pre, args[i])
		i++
	}
	for i < len(args) && !isFindExprStart(args[i]) {
		paths = append(paths, args[i])
		i++
	}
	return pre, paths, args[i:]
}

func isFindExprStart(a string) bool {
	return strings.HasPrefix(a, "-") || a == "(" || a == ")" || a == "!" || a == ","
}

// rewriteFind replaces each action that would change something with a -printf that
// prints which action fired and on what, so the same expression resolves its own
// targets. Actions that only print become -true. It returns the argv tail, the
// actions in order, and files that -fprint-style actions would write.
//
// The printf that stands for an action is always true, and the command of an -exec
// ended by `;` is not: find goes on only if it succeeds. Under plain "and" that lists
// more than will run, which is safe. It lists less where the command's failure is
// what lets a later action run (`! -exec grep -q x {} \; -exec rm {} \;`, or an -o
// after it), and where a -prune or -quit after it stops find from reaching files it
// would otherwise act on. Those actions are marked guarded, for the caller to ask
// about.
func rewriteFind(expr []string) (out []string, acts []findAct, files []string, err error) {
	var (
		groups    []bool // for each open parenthesis, whether a ! stands before it
		neg       bool   // a ! stands before the next test or group
		decides   bool   // a command whose failure lets later actions run has been read
		cond      bool   // a command whose result is not known has been read
		cutsShort bool   // a -prune or -quit follows such a command
		changed   bool   // an action that changes files has been read
		stale     bool   // a test after it reads what the action may have changed
		readsFile bool   // some test reads a file's state, wherever it stands
		delFails  bool   // a -delete, which is false where the removal fails, has been read
		staleAll  bool   // a -prune or -quit follows a -delete
		deletes   bool   // the expression has a -delete
	)
	// test notes a test or option t: one that reads the state of a file, after an
	// action that changes files, is answered at listing time as the file was before.
	test := func(t string) {
		if findReadsNoFile[t] {
			return
		}
		readsFile = true
		stale = stale || changed
	}
	negated := func() bool { return neg || slices.Contains(groups, true) }
	for j := 0; j < len(expr); j++ {
		t := expr[j]
		wasNeg := negated()
		switch t {
		case "!", "-not":
			neg = true
			out = append(out, t)
			continue
		case "(":
			groups = append(groups, neg)
		case ")":
			if len(groups) > 0 {
				groups = groups[:len(groups)-1]
			}
		}
		neg = false
		switch {
		case findTakesArg(t):
			test(t)
			out = append(out, t)
			if j+1 < len(expr) {
				j++
				out = append(out, expr[j])
			}
		case t == "-o" || t == "-or":
			decides = decides || cond
			stale = stale || delFails
			out = append(out, t)
		case t == "-prune" || t == "-quit":
			cutsShort = cutsShort || cond
			staleAll = staleAll || delFails
			out = append(out, t)
		case t == "-delete":
			out = append(out, "-printf", fmt.Sprintf("%d\\t%%p\\0", len(acts)))
			acts = append(acts, findAct{kind: "delete", guarded: decides, stale: stale})
			// -delete is false where the removal fails (a folder that is not empty
			// or cannot be written): find then takes the other side of an -o, and
			// does not reach a -quit after it. What is listed is still removed, so
			// this makes what follows unsure, not unknown.
			changed, delFails, deletes = true, true, true
			stale = stale || wasNeg
		case t == "-exec" || t == "-execdir" || t == "-ok" || t == "-okdir":
			k, plus, e := findExecEnd(expr, j+1, t == "-exec" || t == "-execdir")
			if e != nil {
				return nil, nil, nil, fmt.Errorf("%s: %v", t, e)
			}
			kind := "exec"
			if t == "-execdir" || t == "-okdir" {
				kind = "execdir"
			}
			out = append(out, "-printf", fmt.Sprintf("%d\\t%%p\\0", len(acts)))
			acts = append(acts, findAct{kind: kind, inner: expr[j+1 : k], plus: plus, guarded: decides, stale: stale})
			if inner := expr[j+1 : k]; !readOnlyForm(inner[0], inner[1:], true) {
				// With + the command runs later, on files whose tests have all
				// been answered, so no test after it reads what it changed.
				changed = changed || !plus
			}
			// With + the command runs once for many files and find always goes on.
			if !plus {
				cond = true
				decides = decides || wasNeg
			}
			j = k
		case t == "-fprint" || t == "-fprint0" || t == "-fls":
			if j+1 >= len(expr) {
				return nil, nil, nil, fmt.Errorf("%s needs a file", t)
			}
			files = append(files, expr[j+1])
			out = append(out, "-true")
			j++
		case t == "-fprintf":
			if j+2 >= len(expr) {
				return nil, nil, nil, fmt.Errorf("-fprintf needs a file and a format")
			}
			files = append(files, expr[j+1])
			out = append(out, "-true")
			j += 2
		case t == "-print" || t == "-print0" || t == "-ls":
			out = append(out, "-true")
		case t == "-printf":
			out = append(out, "-true")
			j++
		default:
			test(t)
			out = append(out, t)
		}
	}
	for i := range acts {
		acts[i].guarded = acts[i].guarded || cutsShort
		acts[i].stale = acts[i].stale || staleAll
		acts[i].watched = readsFile
	}
	// -delete makes find visit a folder's contents before the folder. The listing
	// is made in that order too: a -quit then stops at the same file, and a -prune
	// is without effect, as it is for find (which refuses the pair unless -depth is
	// written out, so the listing can only name more than is removed).
	if deletes && !slices.Contains(out, "-depth") && !slices.Contains(out, "-d") {
		out = append([]string{"-depth"}, out...)
	}
	return out, acts, files, nil
}

// findStaleWhy is the reason given when a test reads what an action of the same
// find may have changed by then. The files listed are still saved; find may reach
// others.
const findStaleWhy = "a test in the find expression reads what a command or a removal find runs before it may change, so find may act on more files than could be listed beforehand"

// findGuardedWhy is the reason given when an action's run depends on a command's
// result.
const findGuardedWhy = "whether find acts on a file depends on the result of a command it runs first, so what it changes cannot be listed beforehand"

// findReadsNoFile are the words of a find expression that read nothing an action
// can change: its operators and constants, the options that set how it walks, and
// the tests of a file's name as find holds it. Every other test or option is taken
// to read a file's state (its times, mode, owner, size, kind, contents or links),
// so a new or unknown one is read as the cautious case.
var findReadsNoFile = setOf("( ) , ! -not -a -and -o -or -true -false -depth -d -maxdepth -mindepth -xdev -mount " +
	"-daystart -noleaf -warn -nowarn -ignore_readdir_race -noignore_readdir_race -regextype " +
	"-name -iname -path -ipath -wholename -iwholename -regex -iregex")

func (st *state) findLiterallyReadOnly(c *call) bool {
	for _, w := range c.words {
		if l := w.Lit(); l != "" && findActionTokens[l] {
			return false
		}
	}
	return true
}

func (st *state) find(c *call) {
	if c.aerr != nil {
		if !st.findLiterallyReadOnly(c) {
			st.unresolved(c, "find arguments could not be determined: "+c.aerr.Error())
		}
		return
	}
	pre, paths, expr := splitFind(c.args)
	rewritten, acts, files, err := rewriteFind(expr)
	if err != nil {
		st.unresolved(c, "could not parse the find expression: "+err.Error())
		return
	}
	for _, f := range files {
		st.writeTo(c, c.abs(f))
	}
	needRun, sends, guarded, stale := false, false, false, false
	for _, a := range acts {
		if a.kind == "delete" || len(a.inner) == 0 || !readOnlyForm(a.inner[0], a.inner[1:], true) {
			needRun, guarded, stale = true, guarded || a.guarded, stale || a.stale
			continue
		}
		sends = sends || a.inner[0] == "wget" && wgetSends(wgetOpts(a.inner[1:]))
		// env runs the command named after it, and git with a variable the line set
		// or wget with another settings file is not a read by its words: all are
		// analysed as commands (#552, #580).
		if a.inner[0] == "env" && len(a.inner) > 1 || a.inner[0] == "git" && gitVarSet(c.sc) ||
			a.inner[0] == "wget" && wgetSettingsChosen(c.sc, st.a.Env) {
			needRun, guarded = true, guarded || a.guarded
		}
	}
	if guarded {
		st.unresolved(c, findGuardedWhy)
		return
	}
	if stale {
		// What is listed is still what to save: the line may go on to more.
		st.issue(IssueUnfollowed, c.src, findStaleWhy)
	}
	if !needRun {
		// The inner command is not analysed, so its send is asked about here (#581).
		if sends {
			st.issue(IssueUnfollowed, c.src, wgetSendsWhy)
		}
		return
	}
	if st.a.Run == nil {
		st.unresolved(c, "find's targets need resolving and resolution is disabled")
		return
	}
	argv := append(append(append([]string{"find"}, pre...), paths...), rewritten...)
	for _, t := range argv[1:] {
		if findActionTokens[t] {
			st.unresolved(c, "refusing to resolve a find that still contains action "+t)
			return
		}
	}
	if c.sc.wd == unknownWD {
		st.unresolved(c, errUnknownWD.Error())
		return
	}
	if c.priv {
		st.unresolved(c, "runs with elevated privilege, so its targets cannot be resolved as the current user")
		return
	}
	roots := paths
	if len(roots) == 0 {
		roots = []string{"."}
	}
	absRoots := make([]string, len(roots))
	for i, r := range roots {
		absRoots[i] = c.abs(r)
		// A root reached through a link the line's changes lead to is not on disk
		// to be compared with them.
		if st.staleWalk(absRoots[i], true, false) {
			st.askStaleWalk()
			return
		}
	}
	// What is under a link the line made is not on disk yet, so a search that starts
	// there would list nothing.
	for _, r := range absRoots {
		if st.isLink(r) || st.throughLink(r) {
			st.unresolved(c, "searches through a link an earlier part of the line made, so its matches cannot be listed beforehand")
			return
		}
	}
	if st.lineChangesUnder(absRoots) {
		st.unresolved(c, "an earlier part of the line changes the tree it searches, so its matches cannot be listed beforehand")
		return
	}
	// A start folder that is not there makes find fail and act on nothing under it,
	// when it lists as when it runs. It is left out of the listing, so that the
	// failure find reports for it does not read as a listing that stopped part way.
	if len(paths) > 0 {
		var there []string
		for i, r := range paths {
			if _, err := os.Lstat(absRoots[i]); !os.IsNotExist(err) {
				there = append(there, r)
			}
		}
		if len(there) == 0 {
			return
		}
		argv = append(append(append([]string{"find"}, pre...), there...), rewritten...)
	}
	// A find that fails has not listed everything: one that refuses the expression
	// prints nothing, which would read as "nothing matches".
	out, ok := st.dryChecked(c, argv, false)
	if !ok {
		return
	}
	matches := make([][]string, len(acts))
	total := 0
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		idx, path, ok := strings.Cut(string(rec), "\t")
		var n int
		if _, e := fmt.Sscanf(idx, "%d", &n); !ok || e != nil || n < 0 || n >= len(acts) {
			continue
		}
		if total++; total > st.a.MaxItems {
			st.unresolved(c, errTooManyItems.Error())
			return
		}
		matches[n] = append(matches[n], path)
	}
	before := len(st.an.Effects)
	for n, act := range acts {
		ms := matches[n]
		switch act.kind {
		case "delete":
			for _, m := range ms {
				st.add(c, Effect{Kind: Remove, Path: c.abs(m)})
			}
		default:
			st.findExec(c, act, ms)
		}
	}
	// An action that creates files inside the tree find is searching feeds itself: find
	// visits what it has just made, so the matches it resolved beforehand are not the
	// matches it will act on.
	for _, e := range st.an.Effects[before:] {
		if e.Kind != Create {
			continue
		}
		for _, root := range absRoots {
			if e.Path == root || strings.HasPrefix(e.Path, root+"/") {
				st.unresolved(c, "creates files inside the tree it is searching, so the set of matches changes while it runs")
				return
			}
		}
	}
}

func (st *state) findExec(c *call, act findAct, ms []string) {
	if len(ms) == 0 || len(act.inner) == 0 {
		return
	}
	if act.plus {
		// -execdir runs the command in each file's folder, on the files of that folder.
		batches, dirs := [][]string{ms}, []string{""}
		if act.kind == "execdir" {
			batches, dirs = nil, nil
			at := map[string]int{}
			for _, m := range ms {
				dir, name := execdirAt(c, m)
				i, seen := at[dir]
				if !seen {
					i = len(batches)
					at[dir] = i
					batches, dirs = append(batches, nil), append(dirs, dir)
				}
				batches[i] = append(batches[i], name)
			}
		}
		for i, batch := range batches {
			var argv []string
			for _, tok := range act.inner {
				if tok == "{}" {
					argv = append(argv, batch...)
				} else {
					argv = append(argv, tok)
				}
			}
			sub := c.sub(argv)
			if dirs[i] != "" {
				sub.sc = c.sc.clone()
				sub.sc.wd = dirs[i]
			}
			st.findRun(c, act, sub, ms)
		}
		return
	}
	for _, m := range ms {
		p, sc := m, c.sc
		if act.kind == "execdir" {
			sc = c.sc.clone()
			sc.wd, p = execdirAt(c, m)
		}
		argv := make([]string, len(act.inner))
		for i, tok := range act.inner {
			argv[i] = strings.ReplaceAll(tok, "{}", p)
		}
		sub := c.sub(argv)
		sub.sc = sc
		st.findRun(c, act, sub, []string{m})
	}
}

// findRun reads one run of an action's command, given for the matches own. Where the expression tests a file's state, a command
// that changes a file that is there and is not one it was run for can change what
// the tests say of a file find has yet to reach, on either side of the command:
// `-newer ref -exec touch {} other \; -delete` deletes other, which was not newer
// when the matches were listed. Such a file is one the command's effects name, or
// one its own words name, since a change of times alone is no effect (touch). A
// folder named as a destination and a file made anew are not such files. The line
// is asked about and what is listed is still saved.
func (st *state) findRun(c *call, act findAct, sub *call, own []string) {
	if !act.watched {
		st.dispatch(sub)
		return
	}
	var others []string
	outer := st.virt.findNamed
	st.virt.findNamed = &others
	n := len(st.an.Effects)
	st.dispatch(sub)
	st.virt.findNamed = outer
	for _, e := range st.an.Effects[min(n, len(st.an.Effects)):] {
		if _, err := os.Lstat(e.Path); err == nil {
			others = append(others, e.Path)
		}
	}
	for _, p := range others {
		mine := false
		for _, m := range own {
			abs := c.abs(m)
			mine = mine || p == abs || strings.HasPrefix(p, strings.TrimSuffix(abs, "/")+"/")
		}
		if !mine {
			if n := len(st.an.Issues); n == 0 || st.an.Issues[n-1].Reason != findStaleWhy {
				st.issue(IssueUnfollowed, c.src, findStaleWhy)
			}
			return
		}
	}
}

// noteFindNamed gathers, while a command find runs is read, the files that are
// there which c names, unless c only reads. It sees a command behind a wrapper or
// in a shell's text as well, since each is dispatched in its turn.
func (st *state) noteFindNamed(c *call) {
	if st.virt.findNamed == nil || readOnlyForm(c.name, c.args, c.aerr == nil) {
		return
	}
	for _, w := range c.args {
		if strings.HasPrefix(w, "-") {
			continue
		}
		if fi, err := os.Lstat(c.abs(w)); err == nil && !fi.IsDir() {
			*st.virt.findNamed = append(*st.virt.findNamed, c.abs(w))
		}
	}
}

// execdirAt returns the folder find runs an -execdir command in for the match m, and
// the name it gives the command for it. find splits the path as it is written, at
// its last name, and does not tidy it first: a start folder given as `.`, `..` or
// `x/.` is run inside that folder as `./.` or `./..`, where the tidied path would
// put the command in the folder above, acting on other files (`cd w && find . -type
// d -execdir rm -f junk {} +` removes w/junk). A trailing slash stays on the name.
func execdirAt(c *call, m string) (dir, name string) {
	body := strings.TrimRight(m, "/")
	if body == "" {
		return "/", "/"
	}
	slashes := m[len(body):]
	i := strings.LastIndex(body, "/")
	if i < 0 {
		return c.abs("."), "./" + body + slashes
	}
	parent := body[:i]
	if parent == "" {
		parent = "/"
	}
	return c.abs(parent), "./" + body[i+1:] + slashes
}

// ---- xargs ----

func (st *state) xargs(c *call) {
	if !st.needArgs(c) {
		return
	}
	args := c.args
	var (
		null    bool
		repl    string
		delim   string
		argFile string
		noRun   bool // -r: do nothing on empty input
		chunk   int  // -n: arguments per invocation
		lineCap int  // -L: input lines per invocation
		i       int
	)
scan:
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--":
			i++
			break scan
		case a == "-0" || a == "--null":
			null = true
		case a == "-r" || a == "--no-run-if-empty":
			noRun = true
		case a == "-I" && i+1 < len(args):
			i++
			repl = args[i]
		case strings.HasPrefix(a, "-I") && len(a) > 2:
			repl = a[2:]
		case a == "-i" || a == "--replace":
			repl = "{}"
		case strings.HasPrefix(a, "--replace="):
			repl = strings.TrimPrefix(a, "--replace=")
		case a == "-d" || a == "--delimiter":
			i++
			if i < len(args) {
				delim = args[i]
			}
		case strings.HasPrefix(a, "--delimiter="):
			delim = strings.TrimPrefix(a, "--delimiter=")
		case a == "-a" || a == "--arg-file":
			i++
			if i < len(args) {
				argFile = args[i]
			}
		case a == "-n" || a == "--max-args":
			i++
			if i < len(args) {
				chunk, _ = strconv.Atoi(args[i])
			}
		case strings.HasPrefix(a, "--max-args="):
			chunk, _ = strconv.Atoi(strings.TrimPrefix(a, "--max-args="))
		case a == "-L":
			i++
			if i < len(args) {
				lineCap, _ = strconv.Atoi(args[i])
			}
		case a == "-P" || a == "-s" || a == "-E" || a == "--max-procs" || a == "--max-chars" || a == "--eof" || a == "--max-lines":
			i++
		case strings.HasPrefix(a, "--"):
		case strings.HasPrefix(a, "-") && len(a) > 1:
			// A cluster of short flags such as -0i or -0n1: read them one by one.
			cl := a[1:]
		flags:
			for k := 0; k < len(cl); k++ {
				rest := cl[k+1:]
				switch cl[k] {
				case '0':
					null = true
				case 'r':
					noRun = true
				case 'i':
					repl = "{}"
					if rest != "" {
						repl = rest
					}
					break flags
				case 'I':
					if rest != "" {
						repl = rest
					} else if i+1 < len(args) {
						i++
						repl = args[i]
					}
					break flags
				case 'n', 'L':
					v := rest
					if v == "" && i+1 < len(args) {
						i++
						v = args[i]
					}
					n, _ := strconv.Atoi(v)
					if cl[k] == 'n' {
						chunk = n
					} else {
						lineCap = n
					}
					break flags
				case 'd', 'a', 'P', 's', 'E':
					v := rest
					if v == "" && i+1 < len(args) {
						i++
						v = args[i]
					}
					switch cl[k] {
					case 'd':
						delim = v
					case 'a':
						argFile = v
					}
					break flags
				}
			}
		default:
			break scan
		}
		i++
	}
	// A flag whose value is missing (`xargs -a`) steps past the end above.
	// xargs itself refuses such a line and runs nothing, which is what an
	// empty command reads as here (defect 13, found by FuzzAnalysisDecision).
	cmd := args[min(i, len(args)):]
	if len(cmd) == 0 {
		return
	}
	// Without -I xargs adds operands when it runs, so the words here are not all
	// the command will get.
	full := cmd
	if repl == "" {
		full = gitLateOperand(cmd)
	}
	// env is read-only whatever it runs, so judging it by its own name would pass
	// env git reset: judge what it runs, and let anything else reach dispatch
	// below (#412).
	ro := full
	for len(ro) > 0 && ro[0] == "env" {
		ro = stripWrapper(ro[1:], wrappers["env"])
	}
	// For git the operands xargs adds can be options that write (--output=FILE), so
	// its input is read and each call analysed even where the words here read (#471).
	// git config is judged above with a stand-in operand instead.
	gitReads := len(ro) > 0 && ro[0] == "git"
	if gitReads {
		if _, sub, _ := gitSplit(ro[1:]); sub == "config" {
			gitReads = false
		}
	}
	// xargs adds options and operands the words do not show (`echo --output=x |
	// xargs sort` writes x), so only a command read-only in every form passes on its
	// words. Another that reads by its words asks (#552). The one git that gets
	// here is git config, whose words already hold the stand-in operand.
	if !gitReads && len(ro) > 0 && readOnlyForm(ro[0], ro[1:], true) &&
		!(ro[0] == "wget" && wgetSettingsChosen(c.sc, st.a.Env)) {
		if !roAlways[ro[0]] && ro[0] != "git" {
			st.issue(IssueUnfollowed, c.src, "xargs can add an option that makes "+ro[0]+" write a file or run a program")
			return
		}
		// Behind env with an assignment or an option the command is analysed: what
		// env sets can load a program.
		if !slices.ContainsFunc(full[:len(full)-len(ro)], func(a string) bool { return a != "env" }) {
			return
		}
	}
	var data []byte
	switch {
	case argFile != "":
		if st.lineChangesUnder([]string{c.abs(argFile)}) {
			// The list on disk is the one from before the line; an earlier part of the
			// line (an extraction, a redirect, a copy, a move) may have made it name
			// other files, and acting on the old names would delete the wrong ones.
			st.unresolved(c, "an earlier part of the line changes xargs' argument file, so what it acts on cannot be listed beforehand")
			return
		}
		b, err := readPoptFile(c.abs(argFile))
		if err != nil {
			st.unresolved(c, "cannot read xargs' argument file")
			return
		}
		data = []byte(b)
	case c.pc != nil && c.pc.idx > 0:
		out, _, why := st.resolveProducer(c, "xargs", "xargs'")
		if why != "" {
			st.unresolved(c, why)
			return
		}
		data = out
	default:
		st.unresolved(c, "xargs reads input from somewhere the analysis cannot see")
		return
	}
	if !null && bytes.IndexByte(data, 0) >= 0 {
		// GNU xargs without -0 cuts each line at its first NUL, so only the text before
		// it is used; a -print0 list piped in without -0 therefore yields one item.
		var keep [][]byte
		for _, ln := range bytes.Split(data, []byte{'\n'}) {
			if k := bytes.IndexByte(ln, 0); k >= 0 {
				ln = ln[:k]
			}
			keep = append(keep, ln)
		}
		data = bytes.Join(keep, []byte{'\n'})
	}
	items := splitItems(data, null, delim, repl != "")
	if len(items) > st.a.MaxItems {
		st.unresolved(c, errTooManyItems.Error())
		return
	}
	if len(items) == 0 {
		// GNU xargs runs the command once with no arguments unless told not to, or
		// unless it was asked to substitute each item into it.
		if !noRun && repl == "" {
			st.dispatch(c.sub(append([]string{}, cmd...)))
		}
		return
	}
	if repl != "" {
		for _, it := range items {
			argv := make([]string, len(cmd))
			for k, tok := range cmd {
				argv[k] = strings.ReplaceAll(tok, repl, it)
			}
			st.dispatch(c.sub(argv))
		}
		return
	}
	if lineCap > 0 && chunk == 0 {
		// -L counts input lines; the input has been split into items, so run once per
		// line's worth of items.
		lc := 0
		for _, ln := range strings.Split(string(data), "\n") {
			if strings.TrimSpace(ln) != "" {
				lc++
			}
		}
		if lc > 0 {
			chunk = ((len(items) + lc - 1) / lc) * lineCap
		}
	}
	if chunk <= 0 || chunk >= len(items) {
		st.dispatch(c.sub(append(append([]string{}, cmd...), items...)))
		return
	}
	for k := 0; k < len(items); k += chunk {
		end := min(k+chunk, len(items))
		st.dispatch(c.sub(append(append([]string{}, cmd...), items[k:end]...)))
	}
}

// gitLateOperand adds one stand-in operand to a command that xargs will add
// operands to, when the command is git, possibly behind wrappers such as env or
// nice, and what xargs adds could change what git does. git config reads with a
// lone key and writes with a value after it (#346). With no subcommand yet, the
// operand xargs adds may be one: reset, stash and checkout all lose files
// (#389). Without the stand-in the words alone read as read-only. A wrapper
// hands its command the same operands, so env git reads as git (#412). cmd is
// the command with its name first; the result is cmd, extended when it needed to
// be.
func gitLateOperand(cmd []string) []string {
	inner := cmd
	for len(inner) > 0 {
		w, ok := wrappers[inner[0]]
		if !ok {
			break
		}
		inner = stripWrapper(inner[1:], w)
	}
	if len(inner) == 0 || inner[0] != "git" {
		return cmd
	}
	if _, sub, _ := gitSplit(inner[1:]); sub == "" || sub == "config" {
		cmd = append(slices.Clone(cmd), "operand")
		inner = append(slices.Clone(inner), "operand")
		// A trailing -C or -c takes that operand as its value, which leaves the
		// subcommand still missing: add the one xargs may supply after it.
		if _, sub, _ := gitSplit(inner[1:]); sub == "" {
			cmd = append(cmd, "operand")
		}
	}
	return cmd
}

// resolveProducer runs the stages before c in its pipeline and returns their output and
// text, but only once the analysis has proven them read-only, unprivileged, and
// deterministic, and not reading what the line writes. When it refuses it returns why,
// with who and whose naming the consumer; the caller decides whether that is an issue.
func (st *state) resolveProducer(c *call, who, whose string) (out []byte, producer, whyNot string) {
	producer = st.src[c.pc.stages[0].Pos().Offset():c.pc.stages[c.pc.idx-1].End().Offset()]
	pa := st.a.analyzeText(st.ctx, producer, c.sc.clone(), st.depth+1, newOverlay())
	if !pa.ReadOnly() {
		return nil, producer, "the command feeding " + who + " is not provably read-only, so its output cannot be resolved"
	}
	if st.a.Run == nil {
		return nil, producer, whose + " input needs resolving and resolution is disabled"
	}
	for _, stage := range c.pc.stages[:c.pc.idx] {
		if v := readsUnknown(stage, c.sc); v != "" {
			return nil, producer, "the command feeding " + who + " reads " + unknownVarError(v).Error()
		}
	}
	if c.priv || hasPrivilege(producer) {
		return nil, producer, "runs with elevated privilege, so its input cannot be resolved as the current user"
	}
	if c.sc.wd == unknownWD {
		return nil, producer, errUnknownWD.Error()
	}
	if nondeterministic.MatchString(producer) || st.readsWhatTheLineWrites(producer) || st.listsChangedNames(producer) {
		return nil, producer, "the command feeding " + who + " gives different output when the line runs than it does now"
	}
	out, err := st.a.Run(st.ctx, c.sc.wd, []string{"bash", "-c", varPrefix(c.sc) + producer})
	if err != nil {
		return nil, producer, "could not resolve " + whose + " input: " + err.Error()
	}
	return out, producer, ""
}

func splitItems(data []byte, null bool, delim string, lines bool) []string {
	var parts []string
	switch {
	case null:
		for _, p := range bytes.Split(data, []byte{0}) {
			parts = append(parts, string(p))
		}
	case delim != "":
		d := delim
		if d == `\n` {
			d = "\n"
		}
		parts = strings.Split(string(data), d)
	case lines:
		parts = strings.Split(string(data), "\n")
	default:
		return shellFields(string(data))
	}
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// shellFields splits on blanks the way xargs does, honouring quotes and backslashes.
func shellFields(s string) []string {
	var out []string
	var cur strings.Builder
	in := false
	var quote rune
	esc := false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && quote != '\'':
			esc, in = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}
