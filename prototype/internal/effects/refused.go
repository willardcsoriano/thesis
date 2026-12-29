package effects

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"mvdan.cc/sh/v3/syntax"
)

// A mkdir, mv, cp, ln or install that is refused changes nothing, while the rules read
// it as done. Where that leaves a folder taken to be there and missing, the next move
// renames a file instead of putting it inside, and the one after overwrites it (#641,
// #642, #643). So a command is taken at its word only when nothing in its words or in
// the folder's state lets the tool refuse it. Anything else asks, without trying to
// say what a refused command leaves behind.

const whyMayRefuse = " may refuse this and change nothing, so what the rest of the line finds cannot be told beforehand"

// refusalShape is what a tool accepts: its one-letter options, the long options that
// need a value, and those that may have one.
type refusalShape struct {
	short    string
	required []string
	optional map[string][]string // the values taken; none means a value is refused or in doubt
}

var unreadOptions = strings.Fields("help version exchange no-copy strip strip-program owner group")

var backupControls = strings.Fields("none off numbered t existing nil simple never")

var refusalShapes = map[string]refusalShape{
	"mkdir": {short: "mpvZ", required: strings.Fields("mode"), optional: map[string][]string{"context": nil}},
	"mv": {short: "bfinStTuvZ", required: strings.Fields("suffix target-directory"),
		optional: map[string][]string{"backup": backupControls, "update": strings.Fields("all none older")}},
	"cp": {short: "abdfHilLnPpRrsStTuvxZ", required: strings.Fields("suffix target-directory no-preserve sparse"),
		optional: map[string][]string{"backup": backupControls, "update": strings.Fields("all none older"),
			"preserve": strings.Fields("mode ownership timestamps links context xattr all"),
			"reflink":  strings.Fields("auto never"), "context": nil}},
	"ln": {short: "bdFfiLnPrsStTv", required: strings.Fields("suffix target-directory"),
		optional: map[string][]string{"backup": backupControls}},
	"install": {short: "bcCdDgmopsStTvZ", required: strings.Fields("group mode owner strip-program suffix target-directory"),
		optional: map[string][]string{"backup": backupControls, "context": nil}},
}

// takesOptions reports whether the tool cmd accepts every option of o as written.
func takesOptions(cmd string, o optSet) bool {
	shape := refusalShapes[cmd]
	targets := 0
	for _, name := range o.order {
		switch {
		case name == "t" || name == "target-directory":
			targets++
		case len(name) == 1 && !strings.Contains(shape.short, name):
			return false
		case slices.Contains(unreadOptions, name):
			return false // does nothing, or can fail on what is not read here
		}
	}
	for _, g := range o.given {
		if len(g.name) == 1 || g.val == "" || slices.Contains(shape.required, g.name) {
			continue
		}
		takes := shape.optional[g.name]
		for _, v := range strings.Split(g.val, ",") {
			if !slices.Contains(takes, v) {
				return false
			}
		}
	}
	return targets < 2
}

// refusesOptions reports whether the tool refuses the options of o, one by one or
// together.
func refusesOptions(cmd string, args []string, o optSet) bool {
	if !takesOptions(cmd, o) {
		return true
	}
	// A value given as "--name=" reads as no value in o.
	for _, a := range args {
		if a == "--" {
			break
		}
		if name, ok := strings.CutPrefix(a, "--"); ok && strings.HasSuffix(name, "=") {
			return true
		}
	}
	if k := o.lastOf("m", "mode"); k != "" && (cmd == "mkdir" || cmd == "install") && !mkdirMode.MatchString(o.flags[k]) {
		return true
	}
	backs := o.has("b", "backup")
	switch cmd {
	case "mv", "cp":
		if backs && (o.has("n", "no-clobber") || o.lastOf("u", "update") == "update" && o.flags["update"] == "none") {
			return true
		}
	}
	linksSymbolic := o.has("s", "symbolic", "symbolic-link")
	switch cmd {
	case "cp":
		if linksSymbolic && o.has("l", "link") {
			return true
		}
	case "ln":
		if o.has("r", "relative") && !linksSymbolic {
			return true
		}
	case "install":
		if o.has("s") {
			return true // strips the file, which fails on what is not a program
		}
		if o.has("o", "g") {
			return true
		}
	}
	return o.has("t", "target-directory") && o.has("T", "no-target-directory")
}

// reachable reports whether the kernel can walk to the last name of the path as it is
// written: every name before it is a folder, or is missing where makes says the
// command creates it. new/. and x/../new read as new once cleaned, and are refused.
func (st *state) reachable(sc *scope, path string, makes bool) bool {
	if path == "" {
		return false
	}
	cur := sc.wd
	if filepath.IsAbs(path) {
		cur = "/"
	} else if cur == unknownWD {
		return true // asked about for the folder itself
	}
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if len(part) > 255 {
			return false
		}
		if part == "" {
			continue
		}
		if part == "." || part == ".." {
			if !st.folderOrMade(cur, makes) {
				return false
			}
			if part == ".." {
				cur = filepath.Dir(cur)
			}
			continue
		}
		if i > 0 && !st.folderOrMade(cur, makes) {
			return false
		}
		cur = filepath.Join(cur, part)
	}
	return true
}

// folderOrMade reports whether d is a folder, or is missing and about to be made.
func (st *state) folderOrMade(d string, makes bool) bool {
	if _, ok := st.lstat(d); !ok {
		return makes
	}
	return st.isDir(d)
}

// folder reports whether p, as written, names a folder that is there.
func (st *state) folder(sc *scope, path string) bool {
	if !st.reachable(sc, path, false) {
		return false
	}
	p := absIn(sc, path)
	_, ok := st.lstat(p)
	return ok && st.isDir(p)
}

// writable reports whether the folder d takes new names and gives them up. A folder
// the line makes, and one reached under sudo, does.
func (st *state) writable(c *call, d string) bool {
	if c.priv {
		return true
	}
	if _, err := os.Lstat(d); err != nil {
		return true
	}
	const wOK, xOK = 2, 1
	return syscall.Access(d, wOK|xOK) == nil
}

// mayRefuse reports whether cmd, run with the options o, may be refused.
func (st *state) mayRefuse(c *call, cmd string, o optSet) bool {
	args := c.args
	if refusesOptions(cmd, args, o) {
		return true
	}
	ops := o.operands
	if len(ops) == 0 {
		return false
	}
	makes := cmd == "mkdir" && o.has("p", "parents") || cmd == "install" && o.has("D", "d", "directory")
	if cmd == "mkdir" || cmd == "install" && o.has("d", "directory") {
		for _, op := range ops {
			if !st.reachable(c.sc, op, makes) || !st.writable(c, filepath.Dir(c.abs(op))) {
				return true
			}
		}
		return false
	}

	into, hasInto := o.val("t", "target-directory")
	srcs, last := ops, into
	if !hasInto {
		if len(ops) == 1 {
			if cmd != "ln" {
				return true // missing destination
			}
			srcs, last = ops, "."
		} else {
			srcs, last = ops[:len(ops)-1], ops[len(ops)-1]
		}
	}
	plain := o.has("T", "no-target-directory") || cmd == "ln" && !hasInto && st.lnNamesLast(o, last, c.abs(last))
	intoFolder := !plain && st.folder(c.sc, last)
	if !intoFolder && (hasInto && !makes || len(srcs) > 1) {
		return true
	}
	if o.has("parents") && !intoFolder {
		return true
	}
	if !st.reachable(c.sc, last, makes) {
		return true
	}
	dest := c.abs(last)
	linksSymbolic := o.has("s", "symbolic", "symbolic-link")
	links := cmd == "ln" || cmd == "cp" && (linksSymbolic || o.has("l", "link"))
	recursive := o.has("r", "R", "a", "recursive", "archive")
	slashed := strings.HasSuffix(last, "/") || strings.HasSuffix(last, "/.")
	for _, s := range srcs {
		// A symbolic link's target is only text, whatever it names.
		if cmd == "ln" && linksSymbolic {
			if s == "" {
				return true
			}
		} else if !st.reachable(c.sc, s, false) {
			return true
		}
		sp := c.abs(s)
		sfi, ok := st.lstat(sp)
		if ok && (strings.HasSuffix(s, "/") || strings.HasSuffix(s, "/.")) && !st.isDir(sp) && !(cmd == "ln" && linksSymbolic) {
			return true
		}
		if cmd == "mv" && (filepath.Base(s) == "." || filepath.Base(s) == "..") {
			return true
		}
		// An earlier part of the line took this name away, though it may not have
		// run. Where it did, there is nothing here to move or copy.
		if ok && !(cmd == "ln" && linksSymbolic) && st.takenAway(sp) {
			return true
		}
		// A missing source is left alone by mv and cp, and the rules add nothing for
		// it. A hard link needs one.
		if cmd == "ln" && !linksSymbolic && (!ok || sfi.IsDir()) {
			return true
		}
		if cmd == "cp" && linksSymbolic && !filepath.IsAbs(s) && filepath.Dir(absIn(c.sc, filepath.Join(last, "x"))) != c.sc.wd {
			if intoFolder && dest != c.sc.wd || !intoFolder && filepath.Dir(dest) != c.sc.wd {
				return true
			}
		}
		target := dest
		contents := cmd == "cp" && filepath.Base(s) == "."
		if intoFolder && !contents {
			target = filepath.Join(dest, filepath.Base(sp))
		}
		if !st.writable(c, filepath.Dir(target)) || cmd == "mv" && ok && !st.writable(c, filepath.Dir(sp)) {
			return true
		}
		if !ok {
			continue
		}
		isDir := sfi.IsDir() && !(links && linksSymbolic)
		if isDir && (cmd == "mv" || cmd == "cp" && recursive) && target != sp && strings.HasPrefix(target, sp+"/") {
			return true // into itself
		}
		tfi, there := st.lstat(target)
		switch {
		case !there:
			// Only a folder can be made at a name that ends in a slash.
			if slashed && !intoFolder && !isDir {
				return true
			}
		case cmd == "mv" || cmd == "cp" && !links:
			if slashed && !intoFolder && !st.isDir(target) {
				return true
			}
			folderThere := st.isDir(target)
			if isDir && !folderThere && (cmd == "mv" || recursive) {
				return true // a folder does not replace a file
			}
			if !isDir && folderThere && !contents && target != sp {
				return true // nor a file a folder
			}
			if cmd == "mv" && isDir && tfi.IsDir() && target != sp && !st.emptyFolder(target) {
				return true
			}
		case links && !o.has("f", "force", "b", "backup", "remove-destination") && !onDisk(target):
			// The name is there only where an earlier part of the line ran and made it.
			// Where it did not, the link is made, and a later write goes through it (#587).
			return true
		case cmd == "ln" && plain && tfi.IsDir():
			return true
		}
	}
	return false
}

// takenAway reports whether an earlier part of the line removed p or moved it away,
// certainly or possibly, and has put nothing at the name since: `ln -sf x a && mv a b`
// moves the link it made.
func (st *state) takenAway(p string) bool {
	if !st.virt.wasRemoved(p) {
		return false
	}
	_, made := st.virt.madeAt(p)
	return !made
}

// emptyFolder reports whether the folder d is on the disk, unchanged by the line, and
// holds nothing.
func (st *state) emptyFolder(d string) bool {
	if _, made := st.virt.madeAt(d); made {
		return false
	}
	entries, err := os.ReadDir(d)
	if err != nil || len(entries) > 0 {
		return false
	}
	return !slices.ContainsFunc(st.virt.made, func(p string) bool { return strings.HasPrefix(p, d+"/") })
}

// askRefusal asks about a command the tool may refuse. What the rules list for it is
// still kept for undo, as it was before the question was added, so a line that undo put
// back keeps that. A command that is the whole line is not asked about: refused, it
// changes nothing, and there is no rest of the line to misread.
func (st *state) askRefusal(c *call, cmd string, o optSet) {
	if st.mayRefuse(c, cmd, o) && !st.aloneOnLine(cmd) {
		st.issue(IssueUnfollowed, c.src, cmd+whyMayRefuse)
	}
}

// aloneOnLine reports whether the line as typed is the one command cmd and nothing
// else: no second command, loop, substitution, assignment or redirect to a file.
func (st *state) aloneOnLine(cmd string) bool {
	if st.depth != 0 {
		return false
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(st.src), "")
	if err != nil || len(f.Stmts) != 1 {
		return false
	}
	s := f.Stmts[0]
	x, ok := s.Cmd.(*syntax.CallExpr)
	if !ok || s.Background || s.Coprocess || s.Negated || !harmlessRedirs(s.Redirs) || len(x.Assigns) > 0 || len(x.Args) == 0 {
		return false
	}
	for i, w := range x.Args {
		text, known, inert := inertWord(w.Parts)
		if !inert || i == 0 && (!known || text != cmd) {
			return false
		}
	}
	return true
}
