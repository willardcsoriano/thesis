package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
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

// launcherWords are the programs whose line an open target may be wrapped in.
var launcherWords = map[string]bool{"xdg-open": true, "exo-open": true, "gio": true, "gtk-launch": true}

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
//	firefox            (the program of an installed graphical app, alone, with a display;
//	                    never a shell builtin)
//
// One simple command, no redirect, pipe, list, expansion or option: anything
// else stays a command and goes through the analysis as before.
func launchShapedTarget(cmd string) (string, bool) {
	// The loop's own words and an empty reply are never a program.
	if t := strings.TrimSpace(cmd); t == "" || strings.EqualFold(t, doneSentinel) || t == "UNSUPPORTED" {
		return "", false
	}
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
	case len(words) == 1 && !isShellBuiltin(words[0]) && hasDisplay() && launch.IsGUIProgram(words[0]):
		target = words[0]
	default:
		return "", false
	}
	if target == "" || strings.HasPrefix(target, "-") {
		return "", false
	}
	// xdg-open, exo-open and gio open take a file first: a bare name that
	// exists here is that file, not an app (gtk-launch is apps only).
	if words[0] != "gtk-launch" && len(words) >= 2 && !strings.Contains(target, "/") && !strings.Contains(target, ":") && !strings.HasPrefix(target, "~") {
		if _, err := os.Lstat(target); err == nil {
			target = "./" + target
		}
	}
	return target, true
}

// shellBuiltins are bash's builtins: a bare one of these is the shell's own
// command, whatever desktop entry happens to share the name (an entry with
// Exec=false once turned `false` into an open). A test compares it with the
// installed bash. mvdan.cc/sh/v3/interp has the same list, but importing it
// would add golang.org/x/term and the whole interpreter for one switch.
var shellBuiltins = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`. : [ alias bg bind break builtin caller cd command compgen complete compopt continue declare dirs disown echo enable eval exec exit export false fc fg getopts hash help history jobs kill let local logout mapfile popd printf pushd pwd read readarray readonly return set shift shopt source suspend test times trap true type typeset ulimit umask unalias unset wait`) {
		shellBuiltins[n] = true
	}
}

func isShellBuiltin(w string) bool { return shellBuiltins[w] }

// hasDisplay reports whether there is a graphical session. A bare program name
// is only taken for an open when there is one: without a screen it is run as the
// command it is, and a GUI program then fails on its own, at once.
func hasDisplay() bool {
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

// staticWord returns a word's value as the shell would pass it on, when that
// is fixed text: literals and quoted literals, with nothing the shell would
// expand. Backslash escapes and quotes are resolved (my\ notes.txt is
// "my notes.txt"). An unquoted glob, brace list or ~user is left to the shell,
// so it is not static and the command stays an ordinary command.
func staticWord(w *syntax.Word) (string, bool) {
	var b strings.Builder
	for i, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if strings.ContainsAny(p.Value, "*?[{") {
				return "", false
			}
			if i == 0 && strings.HasPrefix(p.Value, "~") && !(p.Value == "~" && len(w.Parts) == 1) && !strings.HasPrefix(p.Value, "~/") {
				return "", false
			}
			// Unquoted: a backslash makes the next character literal.
			v := p.Value
			for j := 0; j < len(v); j++ {
				if v[j] == '\\' && j+1 < len(v) {
					j++
				}
				b.WriteByte(v[j])
			}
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
				// Inside double quotes a backslash only escapes these.
				v := lit.Value
				for j := 0; j < len(v); j++ {
					if v[j] == '\\' && j+1 < len(v) && strings.IndexByte("\"\\$`", v[j+1]) >= 0 {
						j++
					}
					b.WriteByte(v[j])
				}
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
// An open never goes through the effect analysis or the undo journal: it
// changes nothing on disk. But it always asks. The launcher finds its own
// programs on PATH, and the user's desktop entries, MIME handlers and D-Bus
// services can redirect it, all of which the model can write with an ordinary
// step, so only a person who reads the exact command can approve it (D54).
// With no one to answer, nothing opens.
func (c loopConfig) openStep(ctx context.Context, out, errOut io.Writer, i int, cmd, target string, confirmFn func(string) bool) (outcome string, step loopStep) {
	began := time.Now()
	var res launch.Result
	plan, err := launch.Resolve(ctx, target)
	if err == nil {
		if ended, st, approved := c.askToOpen(ctx, out, errOut, i, cmd, plan, confirmFn, began); !approved {
			return ended, st
		}
		res, err = plan.Start(ctx)
	}

	// Ctrl+C during the launcher's short grace wait: what was started stays
	// started, so the task ends as interrupted and says the app may be there.
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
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
		c.problem(errOut, "Stopped because you interrupted. The app may already have started.", err.Error(), "stopped: interrupted (the app may already have started)\n")
		return outcomeInterrupted, failed(err.Error(), 1)

	case errors.Is(err, launch.ErrNoDisplay):
		// Not the end of the task: what the person wanted may be a file's
		// contents, which a command can show. The model is told, as for any
		// failed step; if it cannot recover, the loop ends the task as
		// no_display (noDisplayCause).
		note := "There is no screen in this session, so nothing can be opened. To show what is in a file or folder, use a command (for example cat, ls or wc) instead."
		if c.events != nil {
			c.events(loopevent.Event{Kind: loopevent.Result, Step: i, Command: cmd, Stderr: note, ExitCode: exitNoDisplay, NotRun: true})
		} else {
			fmt.Fprintf(out, "not run: %s\n%s\n", displaySafe(cmd), displaySafe(note))
		}
		st := failed(note, exitNoDisplay)
		st.noDisplay = true
		return "", st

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
		names := make([]string, len(shown))
		for k, cand := range shown {
			names[k] = nameSafe(cand)
		}
		list := strings.Join(names, ", ")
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

// askToOpen shows the command an open will run and asks for a yes. approved is
// false when the task ends here, with outcome and step set: declined, nobody
// there to answer, or interrupted at the prompt.
func (c loopConfig) askToOpen(ctx context.Context, out, errOut io.Writer, i int, cmd string, plan launch.Plan, confirmFn func(string) bool, began time.Time) (outcome string, step loopStep, approved bool) {
	shown := shellQuoteArgv(plan.Command())
	const why = "Opening starts a program, and which program runs can depend on settings in your home folder that a command could have changed. Undo cannot take back what the program does."
	ended := func(o, note string) (string, loopStep, bool) {
		c.telemetry.CommandResult(c.taskID, i, cmd, telemetry.CommandOutcome{ExitCode: exitDeclined, RawExitCode: exitDeclined, Latency: time.Since(began)})
		return o, loopStep{command: cmd, result: executor.Result{Stderr: note, ExitCode: exitDeclined, RawExitCode: exitDeclined}}, false
	}
	if !c.personToAsk {
		note := "Not opened: opening " + plan.Name + " needs a yes from a person at the screen, and the answers are coming from a file or another program."
		c.telemetry.ConfirmationTriggered(c.taskID, i, cmd, "open: no one to ask", false)
		c.problem(errOut, note, "no one to confirm: "+shown, "not opened: no one to confirm "+displaySafe(shown)+" (an open needs a person at a terminal)\n")
		return ended(outcomeDeclined, note)
	}
	text := "This opens " + nameSafe(plan.Name) + " by running the command above.\n" + why
	if c.events != nil {
		c.events(loopevent.Event{Kind: loopevent.Approval, Step: i, Command: shown, Text: text})
	} else {
		fmt.Fprintf(errOut, "I need your OK before opening this:\n  %s\n%s\n", displaySafe(shown), displaySafe(text))
	}
	ok := confirmFn("Should I go ahead?")
	c.telemetry.ConfirmationTriggered(c.taskID, i, cmd, "open", ok)
	if ok {
		return "", loopStep{}, true
	}
	c.notice(out, "Cancelled.")
	if ctx.Err() != nil {
		return ended(outcomeInterrupted, "interrupted at the prompt")
	}
	return ended(outcomeDeclined, "the person said no")
}

// shellQuoteArgv is argv as it would be typed, so the person reads exactly the
// command that will run, launcher path included.
func shellQuoteArgv(argv []string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = shellQuote(a)
	}
	return strings.Join(parts, " ")
}
