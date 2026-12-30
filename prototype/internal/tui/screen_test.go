package tui

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// screen replays what the program wrote and keeps what a terminal would be
// showing. The bytes alone cannot say whether a line was drawn twice or drawn
// over, which is the whole difference here. It knows only what the renderer is
// seen to emit, and fails on anything else rather than guessing.
type screen struct {
	w, h     int
	row, col int
	history  []string
	rows     [][]rune
}

func newScreen(w, h int) *screen {
	s := &screen{w: w, h: h, rows: make([][]rune, h)}
	for i := range s.rows {
		s.rows[i] = s.blank()
	}
	return s
}

func (s *screen) blank() []rune { return []rune(strings.Repeat(" ", s.w)) }

// text is the scrollback followed by the screen, a line per row.
func (s *screen) text() string {
	lines := append([]string(nil), s.history...)
	for _, r := range s.rows {
		lines = append(lines, strings.TrimRight(string(r), " "))
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func (s *screen) lineFeed() {
	if s.row < s.h-1 {
		s.row++
		return
	}
	s.history = append(s.history, strings.TrimRight(string(s.rows[0]), " "))
	s.rows = append(s.rows[1:], s.blank())
}

func (s *screen) put(r rune) {
	if s.col >= s.w {
		s.col = 0
		s.lineFeed()
	}
	s.rows[s.row][s.col] = r
	s.col++
}

// write replays p. A sequence cut off at the end is left for the next write by
// returning it.
func (s *screen) write(p string) (rest string, err error) {
	for i := 0; i < len(p); {
		switch c := p[i]; {
		case c == 0x1b:
			n, err := s.escape(p[i:])
			if err != nil {
				return "", err
			}
			if n == 0 {
				return p[i:], nil
			}
			i += n
		case c == '\r':
			s.col, i = 0, i+1
		case c == '\n':
			s.lineFeed()
			i++
		case c == '\t':
			s.col, i = min(s.w-1, (s.col/8+1)*8), i+1
		case c == '\b':
			s.col, i = max(0, s.col-1), i+1
		case c < 0x20 || c == 0x7f:
			return "", fmt.Errorf("unknown control byte %#x", c)
		default:
			r, n := utf8.DecodeRuneInString(p[i:])
			if r == utf8.RuneError && !utf8.FullRuneInString(p[i:]) {
				return p[i:], nil
			}
			s.put(r)
			i += n
		}
	}
	return "", nil
}

// escape applies the sequence at the start of p and returns its length, or 0
// when p does not hold all of it yet.
func (s *screen) escape(p string) (int, error) {
	if len(p) < 2 {
		return 0, nil
	}
	switch p[1] {
	case '=', '>': // keypad modes
		return 2, nil
	case 'M': // reverse line feed
		if s.row > 0 {
			s.row--
		} else {
			s.rows = append([][]rune{s.blank()}, s.rows[:s.h-1]...)
		}
		return 2, nil
	case ']': // operating system command: window title, colours
		if end := strings.IndexByte(p, 0x07); end >= 0 {
			return end + 1, nil
		}
		return 0, nil
	case '[':
	default:
		return 0, fmt.Errorf("unknown escape %q", p[:2])
	}
	end := 2
	for end < len(p) && (p[end] < 0x40 || p[end] > 0x7e) {
		end++
	}
	if end == len(p) {
		return 0, nil
	}
	seq, params, final := p[:end+1], p[2:end], p[end]
	// Modes, styles and keyboard protocol settings draw nothing.
	if final == 'm' || final == 'h' || final == 'l' || final == 'u' || final == 'q' ||
		(params != "" && strings.ContainsAny(params[:1], "?<=>")) || strings.Contains(params, "$") {
		return len(seq), nil
	}
	var nums []int
	for _, f := range strings.Split(params, ";") {
		n := 0
		if f != "" {
			v, err := strconv.Atoi(f)
			if err != nil {
				return 0, fmt.Errorf("unknown sequence %q", seq)
			}
			n = v
		}
		nums = append(nums, n)
	}
	n := max(1, nums[0])
	switch final {
	case 'A':
		s.row = max(0, s.row-n)
	case 'B':
		s.row = min(s.h-1, s.row+n)
	case 'C':
		s.col = min(s.w-1, s.col+n)
	case 'D':
		s.col = max(0, min(s.col, s.w-1)-n)
	case 'G':
		s.col = min(s.w, n) - 1
	case 'd':
		s.row = min(s.h, n) - 1
	case 'H':
		s.row, s.col = min(s.h, n)-1, 0
		if len(nums) > 1 {
			s.col = min(s.w, max(1, nums[1])) - 1
		}
	case 'J':
		switch nums[0] {
		case 0:
			s.erase(s.col, s.w)
			for y := s.row + 1; y < s.h; y++ {
				s.rows[y] = s.blank()
			}
		case 2:
			for y := range s.rows {
				s.rows[y] = s.blank()
			}
		case 3:
			s.history = nil
		default:
			return 0, fmt.Errorf("unknown erase %q", seq)
		}
	case 'K':
		switch nums[0] {
		case 0:
			s.erase(s.col, s.w)
		case 1:
			s.erase(0, s.col+1)
		case 2:
			s.erase(0, s.w)
		default:
			return 0, fmt.Errorf("unknown erase %q", seq)
		}
	case 'X':
		s.erase(s.col, s.col+n)
	case 'L':
		for range min(n, s.h-s.row) {
			copy(s.rows[s.row+1:], s.rows[s.row:])
			s.rows[s.row] = s.blank()
		}
	case 'M':
		for range min(n, s.h-s.row) {
			copy(s.rows[s.row:], s.rows[s.row+1:])
			s.rows[s.h-1] = s.blank()
		}
	default:
		return 0, fmt.Errorf("unknown sequence %q", seq)
	}
	return len(seq), nil
}

func (s *screen) erase(from, to int) {
	for x := max(0, from); x < min(to, s.w); x++ {
		s.rows[s.row][x] = ' '
	}
}

func TestScreenReplaysWhatATerminalWouldShow(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"overwrite in place", "one\r\ntwo\x1b[1A\rONE", "ONE\ntwo"},
		{"erase below", "a\r\nb\r\nc\x1b[2A\r\x1b[J", ""},
		{"scrolls into history", "1\r\n2\r\n3\r\n4", "1\n2\n3\n4"},
		{"clear keeps history", "1\r\n2\r\n3\r\n4\x1b[H\x1b[2J", "1"},
		{"a line feed keeps the column", "ab\ncd", "ab\n  cd"},
	} {
		s := newScreen(10, 3)
		if rest, err := s.write(c.in); err != nil || rest != "" {
			t.Fatalf("%s: rest %q, err %v", c.name, rest, err)
		}
		if got := s.text(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	if _, err := newScreen(10, 3).write("\x1b[5Z"); err == nil {
		t.Error("a sequence it does not know must fail, not be skipped")
	}
}
