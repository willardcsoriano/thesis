package effects

import "strings"

// sedScriptMayWrite reports whether a GNU sed script writes a file or runs a
// command, or holds anything this reader does not know. A script is safe only when
// every command in it is read and none is w, W, e, or an s with a w or e flag.
// Looking for those spellings instead missed most of them, since an address, a
// delimiter or a label can be written in many ways, and what was missed ran unasked.
//
// It reads as compile.c of sed 4.9 does. Where sed refuses a script, sed runs
// none of it and has opened no file that comes after the point of refusal, so the
// reader need not refuse the same scripts; it must only never pass over a w or an e
// that sed would reach.
func sedScriptMayWrite(script string) bool {
	r := &sedReader{s: script}
	for {
		r.skip(" \t\n\v\f\r;")
		if r.done() {
			return false
		}
		if !r.command() {
			return true
		}
	}
}

type sedReader struct {
	s string
	i int
}

func (r *sedReader) done() bool { return r.i >= len(r.s) }

// peek is the next byte, or 0 at the end.
func (r *sedReader) peek() byte {
	if r.done() {
		return 0
	}
	return r.s[r.i]
}

func (r *sedReader) next() byte {
	c := r.peek()
	if !r.done() {
		r.i++
	}
	return c
}

func (r *sedReader) take(c byte) bool {
	if r.done() || r.s[r.i] != c {
		return false
	}
	r.i++
	return true
}

func (r *sedReader) skip(set string) {
	for !r.done() && strings.IndexByte(set, r.s[r.i]) >= 0 {
		r.i++
	}
}

func (r *sedReader) blanks() { r.skip(" \t") }

func (r *sedReader) digits() bool {
	start := r.i
	r.skip("0123456789")
	return r.i > start
}

func (r *sedReader) toNewline() {
	for !r.done() && r.next() != '\n' {
	}
}

// end reports whether the command just read is over: nothing but blanks is left
// before the next separator, closing brace or comment.
func (r *sedReader) end() bool {
	r.blanks()
	return r.done() || strings.IndexByte(";\n}#", r.peek()) >= 0
}

// command reads one command with its address, and reports whether it is one that
// neither writes a file nor runs anything.
func (r *sedReader) command() bool {
	present, ok := r.address(false)
	if !ok {
		return false
	}
	if present {
		r.blanks()
		if r.take(',') {
			r.blanks()
			if present, ok = r.address(true); !present || !ok {
				return false
			}
		}
	}
	r.blanks()
	for r.take('!') {
		r.blanks()
	}
	switch r.next() {
	case '{':
		// {} alone is where find and xargs put a name, which can then be any script.
		return r.peek() != '}'
	case '}', '=', 'd', 'D', 'g', 'G', 'h', 'H', 'x', 'n', 'N', 'p', 'P', 'z', 'F':
		return r.end()
	case 'l', 'q', 'Q':
		r.blanks()
		r.digits()
		return r.end()
	case 'a', 'i', 'c':
		r.text()
		return true
	case ':', 'b', 't', 'T':
		// sed 4.9 ends a label at a blank, ;, } or #, and reads what follows a blank
		// as the next command (:x w b writes b). Other versions read the blank as part
		// of the label, so anything more on the line is not read.
		r.blanks()
		for !r.done() && strings.IndexByte(" \t\n;}#", r.peek()) < 0 {
			r.i++
		}
		return r.end()
	case 'r', 'R':
		r.toNewline() // the file it reads takes the rest of the line
		return true
	case '#':
		r.toNewline()
		return true
	case 's':
		return r.substitute()
	case 'y':
		d, ok := r.delimiter()
		return ok && r.part(d, false) && r.part(d, false) && r.end()
	}
	return false // w, W, e, a missing command, or one not known here
}

// address reads an address if one starts here. ok is false for one it cannot read.
// +N and ~N are addresses only after a comma.
func (r *sedReader) address(second bool) (present, ok bool) {
	switch c := r.peek(); {
	case c >= '0' && c <= '9':
		r.digits()
		r.blanks()
		if r.take('~') {
			r.blanks()
			return true, r.digits()
		}
		return true, true
	case c == '$':
		r.i++
		return true, true
	case second && (c == '+' || c == '~'):
		r.i++
		r.blanks()
		return true, r.digits()
	case c == '/' || c == '\\':
		r.i++
		d := byte('/')
		if c == '\\' {
			if d, ok = r.delimiter(); !ok {
				return true, false
			}
		}
		if !r.part(d, true) {
			return true, false
		}
		for r.blanks(); r.take('I') || r.take('M'); r.blanks() {
		}
		return true, true
	}
	return false, true
}

// delimiter reads the character that delimits a regex or the parts of s and y.
func (r *sedReader) delimiter() (byte, bool) {
	if r.done() {
		return 0, false
	}
	d := r.next()
	return d, d != '\n' && d != '\\' && d < 0x80
}

// part reads up to and over the next delimiter d that no backslash escapes. In a
// regex a bracket expression is read as one piece.
func (r *sedReader) part(d byte, regex bool) bool {
	for !r.done() {
		switch c := r.next(); {
		case c == d:
			return true
		case c == '\n':
			return false
		case c == '\\':
			if r.done() {
				return false
			}
			r.i++
		case c == '[' && regex:
			if !r.bracket() {
				return false
			}
		}
	}
	return false
}

// bracket reads a bracket expression after its [, ending it where sed 4.9's
// snarf_char_class does: the delimiter does not end a part inside one, and a
// backslash escapes nothing.
func (r *sedReader) bracket() bool {
	r.take('^')
	r.take(']')
	// 1 after an inner [, 2 inside [. [: or [=, 3 after their closing . : or =.
	state, kind := 0, byte(0)
	for !r.done() {
		switch c := r.next(); c {
		case '\n':
			return false
		case '.', ':', '=':
			if state == 1 {
				kind, state = c, 2
				continue
			}
			if state == 2 && c == kind {
				state = 3
				continue
			}
		case '[':
			if state == 0 {
				state = 1
			}
			continue
		case ']':
			if state == 0 || state == 1 {
				return true
			}
			if state == 3 {
				state = 0
			}
		}
		state &^= 1
	}
	return false
}

// substitute reads an s command after its s, and reports whether its flags neither
// write a file (w) nor run the result (e).
func (r *sedReader) substitute() bool {
	d, ok := r.delimiter()
	if !ok || !r.part(d, true) || !r.part(d, false) {
		return false
	}
	for !r.end() {
		if strings.IndexByte("0123456789gpiImM", r.peek()) < 0 {
			return false
		}
		r.i++
	}
	return true
}

// text reads the text of a, i or c. It runs to the first newline no backslash
// escapes. The character after a leading backslash is text whatever it is, so
// after a\ the next line is text too, and after a\\ it is not.
func (r *sedReader) text() {
	r.blanks()
	if r.take('\\') {
		r.next()
	}
	for !r.done() {
		switch r.next() {
		case '\n':
			return
		case '\\':
			r.next()
		}
	}
}
