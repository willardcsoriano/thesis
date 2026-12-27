package classifier

// Reading the commands a line runs inside substitutions. The text scans in this
// package take the first match of a command name and stop at ; | &, so a
// command inside $( ), backquotes, <( ) or >( ) is read with the ")" that
// closes it (cp a important) names a file that does not exist) or not at all
// (rm u > >(rm a) reads only rm u). Reading each such command on its own, cut
// out of the line by the parser, gives the scans the text they were written for.

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// substitutionMark finds a substitution in text the parser could not read.
var substitutionMark = regexp.MustCompile("\\$\\(|`|[<>]\\(")

// SubstitutionCommands returns the source text of every simple command that
// sits inside a command or process substitution, at any depth, in the order
// they appear. ok is false when the line holds a substitution whose commands
// cannot be cut out faithfully: the line does not parse, or a backquoted
// stretch holds a backslash, which the shell takes off before it parses so the
// source text is not what runs.
func SubstitutionCommands(cmd string) (cmds []string, ok bool) {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil {
		return nil, !substitutionMark.MatchString(cmd)
	}
	ok = true
	var visit func(n syntax.Node, inside bool)
	visit = func(root syntax.Node, inside bool) {
		syntax.Walk(root, func(n syntax.Node) bool {
			switch x := n.(type) {
			case *syntax.CmdSubst:
				if x.Backquotes && strings.Contains(cmd[x.Pos().Offset():x.End().Offset()], `\`) {
					ok = false
				}
				for _, s := range x.Stmts {
					visit(s, true)
				}
				return false
			case *syntax.ProcSubst:
				for _, s := range x.Stmts {
					visit(s, true)
				}
				return false
			case *syntax.Stmt:
				if inside && simpleStmt(x) {
					cmds = append(cmds, strings.TrimRight(cmd[x.Pos().Offset():x.End().Offset()], "; \t\n"))
				}
			}
			return true
		})
	}
	visit(f, false)
	return cmds, ok
}

// simpleStmt reports a statement that is one command, not a group of them.
func simpleStmt(s *syntax.Stmt) bool {
	switch s.Cmd.(type) {
	case nil, *syntax.CallExpr, *syntax.DeclClause, *syntax.TestClause, *syntax.ArithmCmd, *syntax.LetClause:
		return true
	}
	return false
}
