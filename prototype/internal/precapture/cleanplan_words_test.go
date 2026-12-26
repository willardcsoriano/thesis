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
