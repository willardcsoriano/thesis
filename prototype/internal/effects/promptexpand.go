package effects

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// whyPromptExpands is the reason given for ${name@P}. bash expands the value as it
// would a prompt, and that runs every command substitution the value holds: after
// x='$(rm keep)', the word "${x@P}" removes keep. The value is data to every other
// rule, so nothing the hidden command does is listed.
const whyPromptExpands = "expands a value as a prompt (@P), which runs any command the value holds"

// askPromptExpansions asks about every ${name@P} in f, whatever the value is: the
// operator is rare, and following what a value would run as a prompt is not built.
func (st *state) askPromptExpansions(f *syntax.File) {
	syntax.Walk(f, func(n syntax.Node) bool {
		p, ok := n.(*syntax.ParamExp)
		if !ok || p.Exp == nil || p.Exp.Op != syntax.OtherParamOps {
			return true
		}
		if p.Exp.Word == nil || strings.Contains(p.Exp.Word.Lit(), "P") {
			// What the rules list is still kept for undo: the rest of the line is
			// read as before, and only what the value runs is unseen.
			st.issue(IssueUnfollowed, st.text(p), whyPromptExpands)
		}
		return true
	})
}

// whyTracePrompt is the reason given for a value of PS4. While tracing (set -x,
// bash -x) bash expands PS4 as a prompt before every command, so after
// PS4='$(rm keep)' the trace of any later command removes keep.
const whyTracePrompt = "sets PS4 to a value bash expands as a prompt while tracing, which runs any command the value holds"

// askTracePrompts asks about every place f gives PS4 a value that could run a
// command, whether or not the line turns tracing on: a child script or an inherited
// option can. The quoting does not matter, since the text survives the assignment
// and is expanded later.
func (st *state) askTracePrompts(f *syntax.File) {
	syntax.Walk(f, func(n syntax.Node) bool {
		gives := false
		switch x := n.(type) {
		case *syntax.Assign:
			switch {
			case x.Name == nil: // export "PS4=..."
				gives = x.Value != nil && namesTracePrompt(x.Value) && st.promptRuns(x.Value)
			case x.Name.Value != "PS4":
			case x.Array != nil: // $PS4 is the first element
				for _, el := range x.Array.Elems {
					gives = gives || st.promptRuns(el.Value)
				}
			default:
				gives = st.promptRuns(x.Value)
			}
		case *syntax.CallExpr:
			gives = st.callSetsTracePrompt(x.Args)
		case *syntax.WordIter: // for PS4 in ...
			if x.Name.Value == "PS4" {
				gives = !x.InPos.IsValid() // for PS4; do: the positional parameters
				for _, w := range x.Items {
					gives = gives || st.promptRuns(w)
				}
			}
		case *syntax.ParamExp: // ${PS4:=...}
			gives = x.Param != nil && x.Param.Value == "PS4" && x.Exp != nil &&
				(x.Exp.Op == syntax.AssignUnset || x.Exp.Op == syntax.AssignUnsetOrNull) && st.promptRuns(x.Exp.Word)
		}
		if gives {
			st.issue(IssueUnfollowed, st.text(n), whyTracePrompt)
		}
		return true
	})
}

// promptRuns reports whether w, expanded as a prompt, could be more than its text.
// A backslash counts as well as $ and a backtick: prompt decoding turns \044 into a
// $ and \140 into a backtick before the value is expanded.
func (st *state) promptRuns(w *syntax.Word) bool {
	return w != nil && (strings.ContainsAny(st.text(w), "$`") || strings.Contains(staticWord(w), `\`))
}

// namesTracePrompt reports whether the argument w reads as an assignment to PS4.
// A word that cannot be resolved keeps its quotes, so they are trimmed.
func namesTracePrompt(w *syntax.Word) bool {
	s := strings.TrimLeft(staticWord(w), `"'`)
	return strings.HasPrefix(s, "PS4=") || strings.HasPrefix(s, "PS4+=") || strings.HasPrefix(s, "PS4[")
}

// callSetsTracePrompt reports whether a command gives PS4 a value: env and sudo
// from an argument, checked like any assignment, and read, mapfile and printf -v
// from input or a format, whatever it is.
func (st *state) callSetsTracePrompt(words []*syntax.Word) bool {
	args := make([]string, len(words))
	passes := false // an env or sudo word was seen, perhaps behind nice or timeout
	for i, w := range words {
		args[i] = staticWord(w)
		if passes && namesTracePrompt(w) && st.promptRuns(w) {
			return true
		}
		base := args[i][strings.LastIndexByte(args[i], '/')+1:]
		passes = passes || base == "env" || base == "sudo"
	}
	for len(args) > 1 && (args[0] == "builtin" || args[0] == "command") {
		args = args[1:]
	}
	if len(args) == 0 {
		return false
	}
	for i, a := range args[1:] {
		named := a == "PS4" || strings.HasPrefix(a, "PS4[")
		switch args[0] {
		case "read":
			// -aPS4 and -raPS4 name the array in the option's own word.
			if named || strings.HasPrefix(a, "-") && strings.HasSuffix(a, "aPS4") {
				return true
			}
		case "mapfile", "readarray":
			if named {
				return true
			}
		case "printf":
			// args[i] is the word before a.
			if named && args[i] == "-v" || strings.HasPrefix(a, "-vPS4") {
				return true
			}
		}
	}
	return false
}

// askTracePromptHeld asks about a command that runs while PS4 holds a value the
// line gave it which could run a command, or one it gave that is not known.
// askTracePrompts reads the line's words, and so does not see a name that is itself
// held in a variable (v='PS4=$(rm keep)'; export "$v"; n=PS4; read -r "$n"). Here
// the name has been resolved, whichever way the line set it.
func (st *state) askTracePromptHeld(s *syntax.Stmt, sc *scope) {
	v, set := sc.vars["PS4"]
	if !(set && strings.ContainsAny(v, "$`\\")) && sc.unknown["PS4"] == 0 {
		return
	}
	if n := len(st.an.Issues); n > 0 && st.an.Issues[n-1].Reason == whyTracePrompt {
		return // said of the command before this one
	}
	st.issue(IssueUnfollowed, st.text(s), whyTracePrompt)
}
