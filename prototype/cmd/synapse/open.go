package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"mvdan.cc/sh/v3/syntax"

	"synapseos/internal/executor"
	"synapseos/internal/launch"
	"synapseos/internal/loopevent"
	"synapseos/internal/telemetry"
)

// The open action (D54). Inside the loop an open is a step whose command is
// openPrefix plus the target, so the history, the repeat guards, the study log
// and the session memory treat it like any other step without a second shape
// to carry around. The prefix is upper case on purpose: Debian ships an `open`
// (openvt), which a model-written `open firefox` run command must not be
// mistaken for, and it cannot be mistaken for the loop's own words either.
const openPrefix = "OPEN "

// maxAmbiguousShown is how many candidate names are put in the question.
const maxAmbiguousShown = 5

func openCommand(target string) string { return openPrefix + target }

// openTargetOf returns the target of an open step.
func openTargetOf(cmd string) (string, bool) {
	t, ok := strings.CutPrefix(cmd, openPrefix)
	if !ok || strings.TrimSpace(t) == "" {
		return "", false
	}
	return t, true
}

// cleanTarget tidies what the model put in "command" for an open: surrounding
// space, and one pair of quotes or backticks that small models add.
func cleanTarget(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if q := s[0]; (q == '"' || q == '\'' || q == '`') && s[len(s)-1] == q {
			s = strings.TrimSpace(s[1 : len(s)-1])
		}
	}
	return s
}

// launchShapedTarget recognises a run command that is only a launch, which a
// small model writes even when told to use "open", and returns what it opens.
// Run as a step it would never exit (a GUI app) or would wait for the app, so
// it becomes the open it means. Only the plain forms count:
//
//	xdg-open X, gtk-launch X, exo-open X, gio open X, optionally followed by &
//	firefox            (the program of an installed graphical app, alone)
//
// One simple command, no redirect, pipe, list, expansion or option: anything
// else stays a command and goes through the analysis as before.
func launchShapedTarget(cmd string) (string, bool) {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil || len(f.Stmts) != 1 {
		return "", false
	}
	st := f.Stmts[0]
	call, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || len(st.Redirs) != 0 || st.Negated || len(call.Assigns) != 0 || len(call.Args) == 0 {
		return "", false
	}
	words := make([]string, len(call.Args))
	for i, a := range call.Args {
		w, ok := staticWord(a)
		if !ok {
			return "", false
		}
		words[i] = w
	}
	var target string
	switch {
	case len(words) == 2 && (words[0] == "xdg-open" || words[0] == "gtk-launch" || words[0] == "exo-open"):
		target = words[1]
	case len(words) == 3 && words[0] == "gio" && words[1] == "open":
		target = words[2]
	case len(words) == 1 && launch.IsGUIProgram(words[0]):
		target = words[0]
	default:
		return "", false
	}
	if target == "" || strings.HasPrefix(target, "-") {
		return "", false
	}
	return target, true
}

// staticWord returns a word's value when it is fixed text: literals and quoted
// literals, with nothing the shell would expand.
func staticWord(w *syntax.Word) (string, bool) {
	var b strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			if p.Dollar {
				return "", false
			}
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			if p.Dollar {
				return "", false
			}
			for _, q := range p.Parts {
				lit, ok := q.(*syntax.Lit)
				if !ok {
					return "", false
				}
				b.WriteString(lit.Value)
			}
		default:
			return "", false
		}
	}
	return b.String(), true
}

// openStep carries out one open step. outcome is non-empty when the task ends
// here; empty means the open did not happen and the loop goes on, with step
// recording what the model should learn from the failure. step is always set,
// for the history and the session's memory.
//
// An open never goes through the classifier, the consent prompt or the undo
// journal: it changes nothing on disk, so there is nothing to confirm or take
// back (D54). What it must not do is run code, which launch refuses.
func (c loopConfig) openStep(ctx context.Context, out, errOut io.Writer, i int, cmd, target string) (outcome string, step loopStep) {
	began := time.Now()
	res, err := launch.Open(ctx, target)

	if err == nil {
		text := "Opened " + res.Name + "."
		if c.events != nil {
			c.events(loopevent.Event{Kind: loopevent.Open, Step: i, Command: target, Text: text})
		} else {
			fmt.Fprintln(out, displaySafe(text))
		}
		if c.told != nil {
			*c.told = text
		}
		c.telemetry.CommandResult(c.taskID, i, cmd, telemetry.CommandOutcome{Latency: time.Since(began)})
		return outcomeOpened, loopStep{command: cmd, result: executor.Result{Stdout: text}}
	}

	failed := func(note string, code int) loopStep {
		c.telemetry.CommandResult(c.taskID, i, cmd, telemetry.CommandOutcome{ExitCode: code, RawExitCode: code, Latency: time.Since(began)})
		return loopStep{command: cmd, result: executor.Result{Stderr: note, ExitCode: code, RawExitCode: code}}
	}
	var (
		amb *launch.AmbiguousError
		nl  *launch.NoLauncherError
	)
	switch {
	case ctx.Err() != nil:
		c.problem(errOut, "Stopped because you interrupted.", err.Error(), "stopped: interrupted\n")
		return outcomeInterrupted, failed(err.Error(), 1)

	case errors.Is(err, launch.ErrNoDisplay):
		c.problem(errOut, "I can't open that: this session has no screen to show it on.", err.Error(),
			"error: cannot open anything here: "+err.Error()+"\n")
		return outcomeNoDisplay, failed(err.Error(), exitNoDisplay)

	case errors.As(err, &nl):
		// Nothing else will work either, so asking the model for another try
		// would only spend the steps.
		c.problem(errOut, "I can't open things on this computer because the program that does it is not installed.", err.Error(),
			"error: "+err.Error()+"\n")
		return outcomeExecutionError, failed(err.Error(), 1)

	case errors.As(err, &amb):
		shown := amb.Candidates
		more := 0
		if len(shown) > maxAmbiguousShown {
			shown, more = shown[:maxAmbiguousShown], len(shown)-maxAmbiguousShown
		}
		list := displaySafe(strings.Join(shown, ", "))
		if more > 0 {
			list += fmt.Sprintf(", and %d more", more)
		}
		c.notice(out, fmt.Sprintf("More than one application matches \"%s\": %s. Which one do you want me to open?", displaySafe(target), list))
		return outcomeAmbiguous, failed(err.Error(), 1)
	}

	// Not found, refused, or the launcher failed: reported as a step that did
	// not work, so the model can name something else or say it cannot. The
	// repeat guard ends a task that offers the same target again.
	note := err.Error() + "."
	var nf *launch.NotFoundError
	if errors.As(err, &nf) && !nf.Path {
		note += " Use the name the application has in the menu, or a file path or web address."
	}
	if c.events != nil {
		c.events(loopevent.Event{Kind: loopevent.Result, Step: i, Command: cmd, Stderr: note, ExitCode: 1, NotRun: true})
	} else {
		fmt.Fprintf(out, "not run: %s\n%s\n", displaySafe(cmd), displaySafe(note))
	}
	return "", failed(note, 1)
}
