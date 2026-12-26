package classifier

import (
	"strings"
	"testing"
)

// #407: git takes any unique prefix of a long option, and --hard is the only
// option of reset that starts with "h", so --h, --ha and --har are --hard.
func TestAnAbbreviatedResetHardIsTheResetHardRule(t *testing.T) {
	for _, line := range []string{
		"git reset --har", "git reset --ha HEAD~1", "git reset --h", "git reset -q --har HEAD",
		"git -C sub reset --har", "cd x && git reset --ha",
	} {
		if v, rule := Classify(line); v != Irreversible || !strings.HasPrefix(rule, "git reset --hard") {
			t.Errorf("%q: %v %q, want the git reset --hard rule", line, v, rule)
		}
		if !IsGitResetHard(line) && !IsOptionedGitResetHard(line) {
			t.Errorf("%q: neither the plain nor the optioned reset --hard", line)
		}
	}
	for _, line := range []string{
		"git reset --help", "git reset --hex", "git reset --soft HEAD", "git reset --mixed",
		"git commit -m 'reset --har'", "git log --grep 'reset --ha'", "git status; echo reset --har",
	} {
		if IsGitResetHard(line) || IsOptionedGitResetHard(line) {
			t.Errorf("%q: read as a reset --hard", line)
		}
	}
}
