package termsafe

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestDisplay(t *testing.T) {
	for in, want := range map[string]string{
		"plain text\n\tindented":                 "plain text\n\tindented",
		"\x1b[2Jcleared":                         "^[[2Jcleared",
		"\x1b]0;title\x07":                       "^[]0;title^G",
		"windows\r\nline":                        "windows\nline",
		"progress 10%\rprogress 20%":             "progress 10%^Mprogress 20%",
		"del\x7f":                                "del^?",
		"c1 \u009b31m":                           `c1 \u009b31m`,
		"bad \xff byte":                          `bad \xff byte`,
		"nul\x00":                                "nul^@",
		"unicode é 日本 ✓":                         "unicode é 日本 ✓",
		"right to left \u05e9\u05dc\u05d5\u05dd": "right to left \u05e9\u05dc\u05d5\u05dd",
		"mark \u061c":                            `mark \u061c`,
		"marks \u200e\u200f":                     `marks \u200e\u200f`,
		"\u202a\u202b\u202c\u202d\u202e":         `\u202a\u202b\u202c\u202d\u202e`,
		"\u2066\u2067\u2068\u2069":               `\u2066\u2067\u2068\u2069`,
		"if a != \"\u202e \u2066// é\x1b":        `if a != "\u202e \u2066// é^[`,
	} {
		if got := Display(in); got != want {
			t.Errorf("Display(%q) = %q, want %q", in, got, want)
		}
	}
}

func FuzzDisplay(f *testing.F) {
	for _, s := range []string{"", "a\x1b[31mb", "\r\n\r", "\xff\xfe", "\u009b", "ok\n", "a\u202eb"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out := Display(in)
		if !utf8.ValidString(out) {
			t.Fatalf("Display(%q) is not valid UTF-8", in)
		}
		for _, r := range out {
			if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || (r >= 0x80 && r <= 0x9f) || unicode.Is(unicode.Bidi_Control, r) {
				t.Fatalf("Display(%q) = %q still holds control %U", in, out, r)
			}
		}
		if strings.Count(out, "\n") > strings.Count(in, "\n") {
			t.Fatalf("Display(%q) added lines", in)
		}
	})
}

// Line leaves no line break of any kind, so text cannot print a line of its
// own, and it still shows control bytes rather than obeying them.
func TestLineIsOneLineWhateverTheBreaks(t *testing.T) {
	in := "a\nb\rc\vd\fe\u0085f\u2028g\u2029h\r\ni\t\tj \x1b[2Jk"
	got := Line(in)
	if strings.ContainsAny(got, "\n\r\v\f\u0085\u2028\u2029\t\x1b") {
		t.Errorf("Line(%q) = %q still breaks lines or carries controls", in, got)
	}
	for _, w := range []string{"a", "b", "e", "f", "g", "h", "i", "j", "k"} {
		if !strings.Contains(got, w) {
			t.Errorf("Line lost %q: %q", w, got)
		}
	}
	if Line("  one   two  ") != "one two" {
		t.Errorf("Line(%q) = %q", "  one   two  ", Line("  one   two  "))
	}
}

func TestLineShowsBidiControls(t *testing.T) {
	if got, want := Line("a\u202eb\nc"), `a\u202eb c`; got != want {
		t.Errorf("Line = %q, want %q", got, want)
	}
}
