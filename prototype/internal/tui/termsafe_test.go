package tui

import (
	"regexp"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"synapseos/internal/loopevent"
	"synapseos/internal/termsafe"
)

// The TUI shows a command's control sequences instead of obeying them, in its
// output and in the command line itself (docs/cli.md). This had no test until
// the volkswagen audit noticed the claim was unexercised.
func TestTUIShowsControlSequencesInsteadOfObeyingThem(t *testing.T) {
	const hostile = "\x1b]0;owned\x07\x1b[2Jvisible"
	got := renderResult(stepRecord{ran: true, command: "printf x", stdout: hostile, stderr: hostile, exit: 0})
	if strings.Contains(got, "\x1b]0;owned") || strings.Contains(got, "\x1b[2J") || strings.Contains(got, "\x07") {
		t.Fatalf("raw control sequences reached the screen: %q", got)
	}
	if !strings.Contains(got, "^[]0;owned^G") || !strings.Contains(got, "visible") {
		t.Fatalf("the output is not shown as text: %q", got)
	}
}

// Every event's text is shown as text, in both views: a notice, note,
// problem or approval can quote the model's command or a file's name, and the
// status line shows the running command (ship review, 2026-10-27: only
// results, commands and replies were cleaned).
func TestEveryEventTextIsShownNotObeyed(t *testing.T) {
	const hostile = "\x1b]0;owned\x07\x1b[2J"
	for _, verbose := range []bool{false, true} {
		m, printed := newCaptured()
		m.running = true
		m.verbose = verbose
		m = step(t, m, command(1, "printf "+hostile))
		if v := m.View().Content; strings.Contains(v, "\x1b]0;owned") {
			t.Errorf("verbose=%v: the status line obeyed the command's control bytes: %q", verbose, v)
		}
		for _, ev := range []loopevent.Event{
			{Kind: loopevent.Approval, Step: 1, Command: "printf x", Text: "It deletes " + hostile},
			{Kind: loopevent.Note, Text: "Not run again: " + hostile},
			{Kind: loopevent.Notice, Text: "notice " + hostile},
			{Kind: loopevent.Problem, Text: "problem " + hostile, Detail: "detail " + hostile},
		} {
			m = step(t, m, eventMsg(ev))
		}
		out := joined(printed) + m.View().Content
		if strings.Contains(out, "\x1b]0;owned") || strings.Contains(out, "\x1b[2J") || strings.Contains(out, "\x07") {
			t.Errorf("verbose=%v: raw control sequences reached the screen: %q", verbose, out)
		}
		if n := strings.Count(out, "^[]0;owned^G"); n < 4 {
			t.Errorf("verbose=%v: only %d of the hostile texts are shown as text: %q", verbose, n, out)
		}
	}
}

// Bidirectional controls reorder what a terminal shows, so every text the TUI
// prints shows them: events in both views, output the task writes, the line
// still being written, and the confirm prompt.
func TestTUIShowsBidiControls(t *testing.T) {
	const bidi, shown = "a\u202eb", `a\u202eb`
	for _, verbose := range []bool{false, true} {
		m, printed := newCaptured()
		m.running = true
		m.verbose = verbose
		m = step(t, m, command(1, "printf "+bidi))
		for _, ev := range []loopevent.Event{
			{Kind: loopevent.Result, Step: 1, Command: "printf x", Stdout: bidi, Stderr: bidi},
			{Kind: loopevent.Approval, Step: 2, Command: "rm " + bidi, Text: "It deletes " + bidi},
			{Kind: loopevent.Note, Text: "note " + bidi},
			{Kind: loopevent.Notice, Text: "notice " + bidi},
			{Kind: loopevent.Problem, Text: "problem " + bidi, Detail: "detail " + bidi},
			{Kind: loopevent.Answer, Text: "answer " + bidi},
		} {
			m = step(t, m, eventMsg(ev))
		}
		m = step(t, m, outputMsg("written "+bidi+"\nunfinished "+bidi))
		if v := m.View().Content; strings.Contains(v, "\u202e") || !strings.Contains(v, "unfinished "+shown) {
			t.Errorf("verbose=%v: the unfinished line is not shown as text: %q", verbose, v)
		}
		m = step(t, m, confirmRequestMsg("Delete "+bidi+"?"))
		out := joined(printed) + m.View().Content
		if strings.Contains(out, "\u202e") {
			t.Errorf("verbose=%v: a raw bidi control reached the screen: %q", verbose, out)
		}
		for _, want := range []string{"written " + shown, "Delete " + shown} {
			if !strings.Contains(out, want) {
				t.Errorf("verbose=%v: %q is missing: %q", verbose, want, out)
			}
		}
	}
}

func TestTUIInputBoxShowsPastedBidiControls(t *testing.T) {
	m, _ := newCaptured()
	m = step(t, m, tea.PasteMsg{Content: "rm a\u202eb"})
	v := m.View().Content
	if strings.Contains(v, "\u202e") || !strings.Contains(ansiSeq.ReplaceAllString(v, ""), `rm a\u202eb`) {
		t.Errorf("the pasted control is not shown as text: %q", v)
	}
	if got := m.input.Value(); got != "rm a\u202eb" {
		t.Errorf("the task was changed: %q", got)
	}
}

// Escaping a control makes the task longer than the input box scrolled for, so
// the box must scroll again: with the cursor anywhere, it shows a full box of
// the escaped text, never a task that seems to end early.
func TestInputBoxScrollsForTheEscapedText(t *testing.T) {
	const width = 16
	for _, raw := range []string{
		"rm a\u202ebyyyyyyyy",
		"rm " + strings.Repeat("\u202e", 8) + "tail",
	} {
		shown := []rune(termsafe.Display(raw))
		for pos := 0; pos <= len([]rune(raw)); pos++ {
			in := textinput.New()
			in.Prompt = ""
			in.SetWidth(width)
			in.SetValue(raw)
			in.SetCursor(pos)
			row := ansiSeq.ReplaceAllString(inputView(in), "")
			text := strings.TrimRight(row, " ")
			if n := len([]rune(text)); n < width || n > width+1 || !strings.Contains(string(shown), text) {
				t.Errorf("%q cursor %d: the row is %q", raw, pos, row)
			}
			// A cursor inside the first box's worth leaves the start in view.
			at := len([]rune(termsafe.Display(string([]rune(raw)[:pos]))))
			if at < width && !strings.HasPrefix(string(shown), text) {
				t.Errorf("%q cursor %d: the start scrolled away: %q", raw, pos, row)
			}
			if in.Value() != raw || in.Position() != pos {
				t.Errorf("%q cursor %d: the box itself changed", raw, pos)
			}
		}
	}
}

// The character under the cursor is drawn, wherever the cursor is: scrolled to
// from the start, the box once stopped just short of it and drew a blank.
func TestInputBoxDrawsTheCharacterUnderTheCursor(t *testing.T) {
	reversed := regexp.MustCompile("\x1b\\[(?:[0-9;]*;)?7(?:;[0-9;]*)?m(.)")
	for _, raw := range []string{
		"rm a\u202ebyyyyyyyy",
		"rm " + strings.Repeat("\u202e", 8) + "tail",
	} {
		shown := []rune(termsafe.Display(raw) + " ")
		for _, width := range []int{1, 5, 16, 40} {
			for pos := 0; pos <= len([]rune(raw)); pos++ {
				in := textinput.New()
				in.Prompt = ""
				in.SetWidth(width)
				in.Focus()
				in.SetValue(raw)
				in.SetCursor(pos)
				row := inputView(in)
				want := shown[len([]rune(termsafe.Display(string([]rune(raw)[:pos]))))]
				if got := reversed.FindStringSubmatch(row); got == nil || got[1] != string(want) {
					t.Errorf("%q width %d cursor %d: want %q under the cursor in %q", raw, width, pos, want, row)
				}
			}
		}
	}
}

// A file name with a line break stays on one line in the approval the TUI
// draws, and in every other event text, so its second half cannot pass for the
// program's words (#357). The approval text arrives from the loop with the name
// already escaped by termsafe.Name (cmd/synapse's tests run the real binary
// and check that); this pins that the TUI draws it as one line, in both views.
func TestEveryEventTextKeepsAFileNameOnOneLine(t *testing.T) {
	name := termsafe.Name("a\nFORGED: nothing here is lost.\r\tb")
	for _, verbose := range []bool{false, true} {
		m, printed := newCaptured()
		m.running = true
		m.verbose = verbose
		for _, ev := range []loopevent.Event{
			{Kind: loopevent.Approval, Step: 1, Command: "rm -- x", Text: "It deletes " + name + "."},
			{Kind: loopevent.Notice, Text: "This opens " + name + " by running it."},
		} {
			m = step(t, m, eventMsg(ev))
		}
		out := joined(printed) + m.View().Content
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, "FORGED") && !strings.Contains(line, `\n`) {
				t.Errorf("verbose=%v: a name's text starts a line of its own: %q\n%s", verbose, line, out)
			}
		}
		if n := strings.Count(out, `a\nFORGED: nothing here is lost.\r\tb`); n < 1 {
			t.Errorf("verbose=%v: the escaped name is not drawn: %q", verbose, out)
		}
	}
}
