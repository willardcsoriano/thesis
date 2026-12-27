// Package termsafe makes text from outside synapse safe to write to a
// terminal. The CLI's text mode and the TUI both use it, so a command's output
// is shown, not obeyed, in every interface (docs/cli-breaking.md).
package termsafe

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Display makes text from outside synapse (a command's output, the model's
// command and reply) safe to write to a terminal in text mode. Control bytes
// are shown, not obeyed: ESC becomes ^[ and the rest of C0 and DEL take caret
// notation, C1 controls and invalid UTF-8 become visible escapes, and a lone
// carriage return becomes ^M. Unicode bidirectional controls become visible
// escapes too: a terminal that obeys them shows text in another order than it
// runs ("Trojan Source", CVE-2021-42574). Without this, output can clear the
// screen, retitle the window, hide or reorder text, or draw a fake prompt over
// the real one.
// Newlines and tabs pass through, and CRLF becomes a newline. --json is not
// filtered: it carries the raw bytes, escaped by the encoder.
func Display(s string) string {
	clean := true
	for i := 0; i < len(s); i++ {
		if b := s[i]; (b < 0x20 && b != '\n' && b != '\t') || b >= 0x7f {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var b strings.Builder
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[0])
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20:
			b.WriteByte('^')
			b.WriteByte(byte(r) + '@')
		case r == 0x7f:
			b.WriteString("^?")
		case r >= 0x80 && r <= 0x9f, unicode.Is(unicode.Bidi_Control, r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(s[:size])
		}
		s = s[size:]
	}
	return b.String()
}

// Line is Display on one line: every run of whitespace, line breaks of any
// kind included (CR, VT, FF, NEL, U+2028, U+2029), becomes one space. It is for
// text that must not print lines of its own, such as the chat character's
// reply, which could otherwise print lines that pass for steps.
func Line(s string) string {
	return strings.Join(strings.Fields(Display(s)), " ")
}

// Name is Display for a file name or path taken from the file system, which
// must stay on one line wherever a person reads it to decide: a name may hold
// a line break, and the text after it would start a line of its own that
// passes for the program's own words ("It deletes a" then a forged "Undo is
// complete."). Line break, carriage return and tab become the escapes \n, \r
// and \t, and the other line separators (NEL, U+2028, U+2029) become \u
// escapes; every other control is shown as Display shows it. A name without
// them comes back unchanged.
func Name(s string) string {
	var b strings.Builder
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		switch r {
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\u2028', '\u2029':
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(s[:size]) // an invalid byte stays a byte, for Display to show
		}
		s = s[size:]
	}
	return Display(b.String())
}
