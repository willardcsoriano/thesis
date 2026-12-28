package precapture

import (
	"strings"
	"testing"
)

// The dry run of a git clean is built from the words as the parser read them,
// each quoted, never from the source text: the shell reads the source a second
// time, and what it sees there can differ (#361, review).
func TestCleanPreviewIsBuiltFromParsedWordsNotSource(t *testing.T) {
	for _, tc := range []struct{ name, cmd, want string }{
		{"plain", `git clean -fd -- build`, ` -- build`},
		{"quoted keeps its text", `git clean -fd -- "a b"`, ` -- 'a b'`},
		{"single quote inside", `git clean -fd -- "it's"`, ` -- 'it'\''s'`},
		{"glob stays live", `git clean -fd -- 'x y'*`, ` -- 'x y'*`},
		{"continuation joined (two quoted pieces)", "git clean -fd -- \"$\\\n(rm important)\"", ` -- '$''(rm important)'`},
		{"exclude", "git clean -fd --exclude=\"$\\\n(rm important)\"", `--exclude='$''(rm important)'`},
		{"pattern word", "git clean -fd -e \"a;b\" -- c", ` -e 'a;b' -- c`},
		{"empty word stays a word", `git clean -fd -e "" -- --no-dry-run`, ` -e '' -- --no-dry-run`},
		{"empty single quotes", `git clean -fd -e '' -e keep`, ` -e '' -e keep`},
		{"negated bracket", `git clean -fd -- log[!0]`, ` -- log[!0]`},
		{"caret bracket", `git clean -fd -- log[^0]`, ` -- log[^0]`},
		{"negated bracket with quoted member", `git clean -fd -- [!a]*`, ` -- [!a]*`},
		{"tilde after equals", `git clean -fd -e a=~ -- c`, ` -e a=~ -- c`},
		{"empty quotes before a tilde", `git clean -f -- u ""~`, ` -- u ''~`},
		{"empty quotes before equals-tilde", `git clean -f -- a""=~`, ` -- a''=~`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := planClean(tc.cmd, t.TempDir())
			if len(p.previews) != 1 {
				t.Fatalf("previews = %v, want one", p.previews)
			}
			if got := p.previews[0].line; !strings.Contains(got, tc.want) {
				t.Errorf("preview line = %q, want it to contain %q", got, tc.want)
			}
		})
	}
}

// The parser drops a carriage return before a newline and splits a word at any
// other, where bash keeps it in the word, so a line holding one is not
// previewed and the person is warned instead (#361, review).
func TestCleanWithCarriageReturnIsNotPreviewed(t *testing.T) {
	for _, cmd := range []string{
		"git clean -fd -e keep\r\nrm -f u",
		"git clean -fd -e keep\rzz",
		// bash runs the git clean; the parser reads it as part of a comment.
		"echo x\r#; git -c clean.requireForce=false clean -d",
	} {
		p := planClean(cmd, t.TempDir())
		if len(p.previews) != 0 || p.complete {
			t.Errorf("%q: previews = %v, complete = %v, want no preview and incomplete", cmd, p.previews, p.complete)
		}
		if Covered(cmd, t.TempDir()) {
			t.Errorf("%q is reported covered", cmd)
		}
	}
}
