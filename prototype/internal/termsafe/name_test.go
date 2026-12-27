package termsafe

import (
	"strings"
	"testing"
)

// A file name is shown on one line, with what would break it visible as an
// escape (#357).
func TestName(t *testing.T) {
	for in, want := range map[string]string{
		"plain.txt":            "plain.txt",
		"dir/with space/é.txt": "dir/with space/é.txt",
		"a\nb":                 `a\nb`,
		"a\r\nb":               `a\r\nb`,
		"a\rb":                 `a\rb`,
		"a\tb":                 `a\tb`,
		"a\u2028b\u2029c":      `a\u2028b\u2029c`,
		"a\u0085b":             `a\u0085b`,
		"a\vb\fc":              "a^Kb^Lc",
		"a\x1b[2Jb":            "a^[[2Jb",
		"a\xffb":               `a\xffb`,
		"a\u202eb":             `a\u202eb`,
		"":                     "",
	} {
		if got := Name(in); got != want {
			t.Errorf("Name(%q) = %q, want %q", in, got, want)
		}
	}
}

// Whatever the name holds, nothing in the result starts or ends a line.
func TestNameNeverBreaksTheLine(t *testing.T) {
	for _, in := range []string{"x\ny", "x\r\ny", "\n\n", "x\u2028y", "x\u0085y", "x\vy", "x\fy", "x\x00y", "x\x7fy", "\x1b]0;t\x07"} {
		got := Name(in)
		if strings.ContainsAny(got, "\n\r\t\v\f\u0085\u2028\u2029\x00\x1b\x07\x7f") {
			t.Errorf("Name(%q) = %q still holds a character that moves the cursor or ends the line", in, got)
		}
	}
}
