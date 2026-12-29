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
