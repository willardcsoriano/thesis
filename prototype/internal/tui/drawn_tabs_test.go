package tui

import (
	"context"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"synapseos/internal/loopevent"
)

// The renderer drops a tab while drawing, so a string that still holds one says
// nothing about what is on screen: these read what the program wrote out.
func TestDrawnCommandKeepsItsTabsApart(t *testing.T) {
	run := func(_ context.Context, _ string, _ func(string) bool, out, _ io.Writer) int {
		out.(loopevent.Emitter).Emit(loopevent.Event{Kind: loopevent.Approval,
			Command: "rm -r /tmp/a\t/home/x\ncat <<-E\n\tbody\nE", Text: "asks-first"})
		io.WriteString(out, "plain\toutput\n")
		io.WriteString(out, "half\tline")
		return 0
	}
	// Neat mode keeps the exchange in the live view instead of printing it.
	for name, before := range map[string][]keyStep{"scrollback": nil, "live view": {{send: "neat\r", want: "Neat mode on"}}} {
		t.Run(name, func(t *testing.T) {
			steps := append(before, keyStep{send: "go\r", want: "line"}, keyStep{send: "\x03"})
			_, out := renderProgram(t, run, steps)
			for _, want := range []string{`/tmp/a +/home/x`, ` {6,}body`, `plain +output`, `half +line`} {
				if !regexp.MustCompile(want).MatchString(columns(out)) {
					t.Errorf("drawn output lacks %q:\n%q", want, out)
				}
			}
			if strings.Contains(out, "\t") {
				t.Errorf("a tab reached the terminal:\n%q", out)
			}
		})
	}
}

// columns is plain, but a cursor moved right still counts: the renderer draws a
// run of blanks that way.
func columns(s string) string {
	return plain(cursorRight.ReplaceAllStringFunc(s, func(m string) string {
		n, err := strconv.Atoi(m[2 : len(m)-1])
		if err != nil {
			n = 1
		}
		return strings.Repeat(" ", n)
	}))
}

var cursorRight = regexp.MustCompile(`\x1b\[[0-9]*C`)

// A tab measures as nothing until it is expanded, so wrapping must see spaces.
func TestWrapLineMeasuresATabAsColumns(t *testing.T) {
	for _, l := range wrapLine("aaaa\tbbbb\tcccc\tdddd", 16) {
		if strings.Contains(l, "\t") || lipgloss.Width(l) > 16 {
			t.Errorf("piece keeps a tab or runs past the width: %q", l)
		}
	}
}

// What the view draws outside wrapLine: the question and the running command.
func TestViewHoldsNoTab(t *testing.T) {
	m := NewModel(staticRunner())
	m.pendingConfirm = "run a\tb?"
	if got := m.View().Content; strings.Contains(got, "\t") {
		t.Errorf("the question keeps a tab: %q", got)
	}
	m.pendingConfirm, m.running, m.width, m.status = "", true, 26, "a\t\t\t\t\t\tb"
	for _, l := range strings.Split(ansiSeq.ReplaceAllString(m.View().Content, ""), "\n") {
		if strings.HasPrefix(l, "  $ ") && lipgloss.Width(l) > 26 {
			t.Errorf("the status line runs past the width: %q", l)
		}
	}
}
