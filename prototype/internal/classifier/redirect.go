package classifier

// Reading redirects for the capture side of this package. The verdicts Classify
// returns still come from its character scan, which over-asks on purpose; what
// to back up, and whether anything can be, needs to know which '>' is a
// redirect, what it writes, and which words are not arguments at all.

import (
	"path"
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
}

type redirectWrite struct {
	offset int
	target string
}

// readRedirects parses cmd as bash. A command that does not parse keeps its
// text as args and has only the word the character scan finds.
func readRedirects(cmd string) redirectReading {
	blanked := []byte(cmd)
	var writes []redirectWrite
	seen := make([]bool, len(cmd))
	scanRedirects(cmd, 0, 0, blanked, seen, &writes)
	sort.SliceStable(writes, func(i, j int) bool { return writes[i].offset < writes[j].offset })
	r := redirectReading{args: string(blanked)}
	for _, w := range writes {
		r.writes = append(r.writes, w.target)
	}
	if i := lastTruncatingRedirectIndex(cmd); i >= 0 && !seen[i] {
		if words := tokenizeShellWords(cmd[i+1:]); len(words) > 0 && !pseudoDevice(words[0]) {
			r.unread = words[0]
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
func scanRedirects(src string, base, depth int, blanked []byte, seen []bool, writes *[]redirectWrite) {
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
					scanRedirects(p.Value, at+1, depth+1, blanked, seen, writes)
					return
				}
			case *syntax.DblQuoted:
				if len(p.Parts) == 1 && !p.Dollar {
					if lit, ok := p.Parts[0].(*syntax.Lit); ok && !strings.Contains(lit.Value, `\`) {
						scanRedirects(lit.Value, at+1, depth+1, blanked, seen, writes)
						return
					}
				}
			}
		}
		if s, ok := literalWord(w); ok {
			scanRedirects(s, at, depth+1, nil, seen, writes)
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
			if literal && truncates(x.Op, target) && !pseudoDevice(target) {
				*writes = append(*writes, redirectWrite{base + int(x.OpPos.Offset()), target})
			}
		case *syntax.CallExpr:
			for _, w := range shellScripts(x.Args) {
				nested(w)
			}
		}
		return true
	})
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

// shellScripts returns the words that a shell will read as commands: the string
// after a shell's -c, and eval's arguments. The shell or eval may be anywhere in
// the line's arguments, as after sudo, xargs or find -exec.
func shellScripts(args []*syntax.Word) []*syntax.Word {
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
