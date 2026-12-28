package classifier

// Reading redirects for the capture side of this package. The verdicts Classify
// returns still come from its character scan, which over-asks on purpose; what
// to back up, and whether anything can be, needs to know which '>' is a
// redirect, what it writes, and which words are not arguments at all.

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// maxNestedShells bounds the sh -c / eval strings read inside one another.
const maxNestedShells = 4

type redirectReading struct {
	// args is the command with each output redirect blanked out, so that
	// "2>/dev/null" is not read as a path by the argument readers.
	args string
	// writes are the files the command's redirects truncate, in order. Appends,
	// descriptor copies, pseudo-devices and targets known only at run time are
	// not among them.
	writes []string
	// unread is the word after the command's last truncating '>' when the
	// parse found no redirect there: the '>' may be in a script it did not
	// read (bash -o pipefail -c, su -c, ksh -c), so the word is saved too.
	// It may name nothing, which the backup skips.
	unread string
	// unknown is set when the command truncates a file that cannot be told
	// from its text, so the person cannot be promised a copy of it.
	unknown bool
	// moved is set when some command of the line changes folder.
	moved bool
	// blind is set when a command replaces files whose names the reading cannot
	// resolve: its operands follow a change of folder, or an option names the
	// folder they go to.
	blind bool
}

// RedirectTargetsUnknown reports a redirect whose file cannot be told from the
// command: a name known only at run time, a relative name in a line that
// changes folder, or a script holding a '>' that could not be read.
func RedirectTargetsUnknown(cmd string) bool { return readRedirects(cmd).unknown }

// ChangesFolder reports a line holding a command that runs in another folder, in
// a substitution or a script it runs too.
func ChangesFolder(cmd string) bool { return readRedirects(cmd).moved }

type redirectFindings struct {
	writes []redirectWrite
	// unknown and moved: a target that could not be told, and a change of
	// folder, which leaves relative names unresolvable.
	unknown, moved bool
	// writer and aimed: a command that replaces files by its operands (cp, mv,
	// ln, install, truncate, tee, sed -i, dd, rsync), and one of them that names
	// its destination folder by an option, which no operand then shows.
	writer, aimed bool
}

type redirectWrite struct {
	offset int
	target string
	// tilde marks an unquoted "~/", which the shell expands.
	tilde bool
}

// readRedirects parses cmd as bash. A command that does not parse keeps its
// text as args and has only the word the character scan finds.
func readRedirects(cmd string) redirectReading {
	blanked := []byte(cmd)
	var found redirectFindings
	seen := make([]bool, len(cmd))
	scanRedirects(cmd, 0, 0, blanked, seen, &found)
	writes := found.writes
	// A relative name in a line that changes folder, or "~/" in one that sets
	// HOME, may be a file the line never writes: undo would put an old copy
	// over the person's later edits, so it is not saved.
	setsHome := strings.Contains(cmd, "HOME=")
	elsewhere := func(target string) bool {
		return found.moved && !filepath.IsAbs(target) || setsHome && strings.HasPrefix(target, "~/")
	}
	sort.SliceStable(writes, func(i, j int) bool { return writes[i].offset < writes[j].offset })
	r := redirectReading{args: string(blanked), unknown: found.unknown, moved: found.moved, blind: found.moved && found.writer || found.aimed}
	for _, w := range writes {
		if elsewhere(w.target) {
			r.unknown = true
			continue
		}
		if w.tilde {
			w.target = filepath.Join(os.Getenv("HOME"), strings.TrimPrefix(w.target, "~/"))
		}
		r.writes = append(r.writes, w.target)
	}
	if i := lastTruncatingRedirectIndex(cmd); i >= 0 && !seen[i] {
		if words := tokenizeShellWords(cmd[i+1:]); len(words) > 0 && !pseudoDevice(words[0]) {
			if elsewhere(words[0]) {
				r.unknown = true
			} else {
				r.unread = words[0]
			}
		}
	}
	return r
}

// lastTruncatingRedirectIndex returns the position of the last '>' that is not
// part of ">>", or -1.
func lastTruncatingRedirectIndex(cmd string) int {
	last := -1
	for i := 0; i < len(cmd); i++ {
		if cmd[i] != '>' {
			continue
		}
		if i+1 < len(cmd) && cmd[i+1] == '>' {
			i++
			continue
		}
		last = i
	}
	return last
}

// scanRedirects reads src, which starts at byte base of the whole command.
// blanked is that whole command, or nil when src is not a verbatim part of it.
// seen marks the bytes of that command that hold a redirect operator read here.
func scanRedirects(src string, base, depth int, blanked []byte, seen []bool, found *redirectFindings) {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil {
		return
	}
	blank := func(from, to syntax.Pos) {
		if blanked == nil {
			return
		}
		for i := base + int(from.Offset()); i < base+int(to.Offset()) && i < len(blanked); i++ {
			if blanked[i] != '\n' {
				blanked[i] = ' '
			}
		}
	}
	nested := func(w *syntax.Word) {
		if depth >= maxNestedShells {
			return
		}
		at := base + int(w.Pos().Offset())
		if len(w.Parts) == 1 {
			switch p := w.Parts[0].(type) {
			case *syntax.SglQuoted:
				if !p.Dollar {
					scanRedirects(p.Value, at+1, depth+1, blanked, seen, found)
					return
				}
			case *syntax.DblQuoted:
				// Read as written, expansions and all: a name that needs one
				// is then an unknown target, and the others are still found.
				inner := src[w.Pos().Offset()+1 : w.End().Offset()-1]
				if !p.Dollar && !strings.Contains(inner, `\`) {
					scanRedirects(inner, at+1, depth+1, blanked, seen, found)
					return
				}
			}
		}
		if s, ok := literalWord(w); ok {
			scanRedirects(s, at, depth+1, nil, seen, found)
		} else if strings.Contains(src[w.Pos().Offset():w.End().Offset()], ">") {
			found.unknown = true
		}
	}

	syntax.Walk(f, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.Redirect:
			if x.Word == nil {
				return true
			}
			if blanked != nil {
				from := base + int(x.OpPos.Offset())
				for i := from; i < from+len(x.Op.String()) && i < len(seen); i++ {
					seen[i] = true
				}
			}
			// What a command reads from stays: xargs takes its operands from
			// a here-string, so blanking it would lose the file it removes.
			if !reads(x.Op) {
				// A word that runs commands is left readable: what it runs may
				// delete things.
				end := x.Word.End()
				if runsCommands(x.Word) {
					end = x.Word.Pos()
				}
				blank(x.Pos(), end)
			}
			target, literal := literalWord(x.Word)
			switch {
			case !literal:
				// ">(cmd)" feeds a command and truncates nothing.
				if truncates(x.Op, "file") && !processSubstitution(x.Word) {
					found.unknown = true
				}
			case truncates(x.Op, target) && !pseudoDevice(target):
				tilde := strings.HasPrefix(target, "~/") && unquotedTilde(x.Word)
				found.writes = append(found.writes, redirectWrite{base + int(x.OpPos.Offset()), target, tilde})
			}
		case *syntax.CallExpr:
			if changesFolder(x.Args) {
				found.moved = true
			}
			if w, a := replacesByOperands(x.Args); w {
				found.writer = true
				found.aimed = found.aimed || a
			}
			for _, w := range shellScripts(x.Args) {
				nested(w)
			}
		}
		return true
	})
}

// changesFolder reports a command that runs something in another folder.
func changesFolder(args []*syntax.Word) bool {
	var wrapper string
	for i, w := range args {
		word, _ := literalWord(w)
		switch word {
		case "cd", "pushd", "popd":
			if i == 0 || wrapper == "builtin" || wrapper == "command" {
				return true
			}
		case "-execdir", "-okdir":
			return true
		}
		switch base := path.Base(word); base {
		case "builtin", "command", "env", "sudo":
			wrapper = base
			continue
		}
		short := strings.HasPrefix(word, "-") && !strings.HasPrefix(word, "--")
		switch {
		case wrapper == "env" && (short && strings.Contains(word, "C") || strings.HasPrefix(word, "--chdir")),
			wrapper == "sudo" && (short && strings.Contains(word, "D") || strings.HasPrefix(word, "--chdir")):
			return true
		}
	}
	return false
}

// reads reports a redirect that only feeds the command its input.
func reads(op syntax.RedirOperator) bool {
	switch op {
	case syntax.RdrIn, syntax.WordHdoc, syntax.Hdoc, syntax.DashHdoc:
		return true
	}
	return false
}

func truncates(op syntax.RedirOperator, target string) bool {
	switch op {
	case syntax.RdrOut, syntax.ClbOut, syntax.RdrAll:
		return true
	case syntax.DplOut: // ">&file" writes the file; ">&2" and ">&-" do not
		return target != "-" && strings.Trim(strings.TrimSuffix(target, "-"), "0123456789") != ""
	}
	return false
}

func pseudoDevice(target string) bool {
	switch target {
	case "/dev/null", "/dev/zero", "/dev/stdin", "/dev/stdout", "/dev/stderr", "/dev/tty":
		return true
	}
	return strings.HasPrefix(target, "/dev/fd/")
}

func processSubstitution(w *syntax.Word) bool {
	if len(w.Parts) != 1 {
		return false
	}
	_, ok := w.Parts[0].(*syntax.ProcSubst)
	return ok
}

func unquotedTilde(w *syntax.Word) bool {
	lit, ok := w.Parts[0].(*syntax.Lit)
	return ok && strings.HasPrefix(lit.Value, "~/")
}

// shellScripts returns the words that a shell will read as commands: the string
// after a shell's -c, eval's arguments and trap's action. The shell or eval may be anywhere in
// the line's arguments, as after sudo, xargs or find -exec.
func shellScripts(args []*syntax.Word) []*syntax.Word {
	// trap is a builtin, so it is only ever the command itself.
	if len(args) > 2 {
		if name, _ := literalWord(args[0]); name == "trap" {
			action := args[1:]
			if s, _ := literalWord(action[0]); s == "--" {
				action = action[1:]
			}
			if s, _ := literalWord(action[0]); len(action) > 1 && !strings.HasPrefix(s, "-") {
				return action[:1]
			}
			return nil
		}
	}
	for i, w := range args {
		name, _ := literalWord(w)
		if name == "eval" {
			return args[i+1:]
		}
		switch path.Base(name) {
		case "sh", "bash", "zsh", "dash", "ash":
		default:
			continue
		}
		for j := i + 1; j+1 < len(args); j++ {
			flag, _ := literalWord(args[j])
			if !strings.HasPrefix(flag, "-") {
				break
			}
			if !strings.HasPrefix(flag, "--") && strings.Contains(flag, "c") {
				return args[j+1 : j+2]
			}
		}
	}
	return nil
}

func runsCommands(w *syntax.Word) bool {
	found := false
	syntax.Walk(w, func(n syntax.Node) bool {
		switch n.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			found = true
		}
		return !found
	})
	return found
}

// literalWord returns the value of a word that needs no expansion to know.
func literalWord(w *syntax.Word) (string, bool) {
	var b strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			for i := 0; i < len(p.Value); i++ {
				if p.Value[i] == '\\' && i+1 < len(p.Value) {
					i++
				}
				b.WriteByte(p.Value[i])
			}
		case *syntax.SglQuoted:
			if p.Dollar {
				return "", false
			}
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, inner := range p.Parts {
				lit, ok := inner.(*syntax.Lit)
				if !ok {
					return "", false
				}
				b.WriteString(strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, `$`, "\\`", "`").Replace(lit.Value))
			}
		default:
			return "", false
		}
	}
	return b.String(), true
}

// WritesUnresolvable reports a line whose cp, mv, ln, install, truncate, tee,
// sed -i, dd or rsync replaces files that cannot be named from its text: the
// line changes folder, so the operands are not relative to the folder the
// reading starts in, or an option (-t) names the folder they go to. Such a file
// is neither found to be there nor saved, so the line asks and says undo may
// not bring it back (#550, #568: the ask rule of #552, D34 "unknown asks"). A
// line that changes folder and copies something to a new name asks too, which
// costs one question; a file lost unasked cannot be brought back.
func WritesUnresolvable(cmd string) bool { return readRedirects(cmd).blind }

// replacesByOperands reports a command that writes over the files its operands
// name, and whether it takes the folder they go to from an option. It looks
// behind the wrappers that run what follows them.
func replacesByOperands(args []*syntax.Word) (writes, aimed bool) {
	var words []string
	for _, w := range args {
		v, _ := literalWord(w)
		words = append(words, v)
	}
	wrapped := false
	for i, v := range words {
		name := path.Base(v)
		switch {
		case i > 0 && (strings.HasPrefix(v, "-") || strings.Contains(v, "=")):
			continue // an option or a NAME=value of the wrapper before it
		case wrapperCommands[name], i > 0 && strings.Trim(v, "0123456789.") == "":
			wrapped = wrapped || wrapperCommands[name]
			continue // timeout and nice take a number before the command
		case wrapped && !writerCommands[name]:
			// Behind a wrapper this may be the value of one of its options
			// (sudo -u root, env -C sub): look on for the command itself.
			continue
		}
		rest := words[i+1:]
		switch name {
		case "cp", "mv", "ln", "install":
			for _, f := range rest {
				short := strings.HasPrefix(f, "-") && !strings.HasPrefix(f, "--")
				if f == "-t" || longOption(f, "--target-directory") || short && strings.Contains(f, "t") {
					aimed = true
				}
			}
			return true, aimed
		case "truncate", "tee", "dd", "rsync":
			return true, false
		case "sed":
			for _, f := range rest {
				short := strings.HasPrefix(f, "-") && !strings.HasPrefix(f, "--")
				if strings.HasPrefix(f, "--in-place") || short && strings.Contains(f, "i") {
					return true, false
				}
			}
		}
		return false, false
	}
	return false, false
}

// writerCommands are the commands replacesByOperands reads.
var writerCommands = map[string]bool{
	"cp": true, "mv": true, "ln": true, "install": true,
	"truncate": true, "tee": true, "dd": true, "rsync": true, "sed": true,
}

// longOption reports f as the long option name, or an abbreviation of it that
// getopt_long accepts (at least "--ta"), with or without "=value".
func longOption(f, name string) bool {
	f, _, _ = strings.Cut(f, "=")
	return len(f) >= 4 && strings.HasPrefix(name, f)
}

// wrapperCommands run the command that follows them.
var wrapperCommands = map[string]bool{
	"sudo": true, "doas": true, "env": true, "command": true, "builtin": true, "nohup": true,
	"time": true, "xargs": true, "exec": true, "nice": true, "ionice": true, "stdbuf": true, "timeout": true,
}
