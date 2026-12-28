package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"synapseos/internal/telemetry"
	"synapseos/internal/undo"
)

// runUndo reverses the most recently journaled reversible command. It shows
// what the undo will do and asks for confirmation before touching anything
// — undoing is itself a consequential filesystem action, so it goes through
// the same explicit-confirmation pattern as an irreversible command rather
// than running silently. The journal entry is only removed (PopLastJournal)
// after confirmation; declining leaves it in place so a later `synapse undo`
// can still act on it.
//
// runUndo is the `synapse undo` subcommand's testable core: peek the most
// recent journal entry, show what applying it would do, and — if
// confirmFn approves — pop it off the journal and apply it. Mirrors
// runLoop's design (I/O and the confirmation prompt taken as parameters,
// an exit code returned rather than os.Exit called directly) so it can be
// tested against a scratch journal file and canned confirmation answers
// instead of the real terminal and the real ~/.synapse/undo.log.
//
// runUndo takes an optional telemetry logger because M7 folded the former
// M8's undo telemetry into this path. A nil logger is a no-op, so ordinary
// non-study use passes nil and records nothing.
//
// interactive says whether a person is there to answer: false when the answers
// would come from a file or another program. A step from another folder or
// session is then refused rather than undone on a scripted yes (D56).
func runUndo(confirmFn func(string) bool, interactive bool, out, errOut io.Writer, journalPath string, tel *telemetry.Logger, taskID string) int {
	entry, ok, err := undo.PeekLastJournal(journalPath)
	if err != nil {
		fmt.Fprintf(errOut, "error: %s\n", displaySafe(err.Error()))
		return 1
	}
	if n, _ := undo.UnreadableJournalLines(journalPath); n > 0 {
		if !ok {
			// Not "nothing to undo": something was recorded and cannot be read.
			fmt.Fprintf(errOut, "error: the undo journal %s has %d unreadable line(s) and no readable entry, so nothing can be undone.\n", journalPath, n)
			return 1
		}
		fmt.Fprintf(errOut, "warning: %d unreadable line(s) in the undo journal %s were skipped; the newest readable entry is shown.\n", n, journalPath)
	}
	if !ok {
		fmt.Fprintln(out, "Nothing to undo.")
		return 0
	}

	// A step cut off in the middle only says what was expected of it; what is
	// shown and applied is what the disk says happened. The journal is matched
	// on the entry as recorded.
	recorded := entry
	if recorded.Running() {
		fmt.Fprintf(errOut, "error: the last step (%s) is still running, so nothing was undone. Run synapse undo again when it has finished.\n", displaySafe(recorded.Command))
		return 1
	}
	entry = entry.Settled()

	d := displaySafe
	n := nameSafe
	// The reset a cut-off step was going to make is not undone (Settled).
	if recorded.Pending {
		for _, g := range recorded.GitResets() {
			fmt.Fprintf(out, "Git history is left as it is: the last step did not finish, so its git command may never have run. Before it, HEAD%s was %s.\n", inRepo(recorded, g, d), d(g.SHA))
		}
	}
	// A step that only recorded changes it could not save has nothing to put
	// back; "Undo complete" for it was false (finding r2-atk5-08). It is
	// dropped from the history so the step before it can be undone.
	if !entry.Restorable() {
		why := "the changes it made could not be saved before it ran"
		if recorded.Pending {
			why = "it was stopped before it changed anything"
			if len(recorded.GitResets()) > 0 {
				why = "it was stopped, and nothing else it saved needs putting back"
			}
		}
		fmt.Fprintf(out, "Nothing from the last step (%s) can be put back: %s.\n", d(entry.Command), why)
		if err := undo.PopLastJournalIf(journalPath, recorded); err == nil {
			fmt.Fprintln(out, "I've removed it from the undo history. Run synapse undo again to undo the step before it.")
		}
		return 1
	}
	fmt.Fprintf(out, "Undoing: %s\n  (ran in %s, %s)\n", d(entry.Command), n(entry.Dir), ago(entry.Timestamp))
	if entry.Pending {
		fmt.Fprintln(out, "  This step did not finish: synapse was stopped while it ran, or it is still running. It may have done only part of this.")
	}
	for _, m := range entry.Moves {
		fmt.Fprintf(out, "  move back: %s -> %s\n", n(m.NewPath), n(m.OldPath))
	}
	for _, c := range entry.Created {
		fmt.Fprintf(out, "  remove: %s\n", n(c))
	}
	for _, cb := range entry.ContentBackups {
		what := "restore content"
		if cb.BackupPath == "" {
			what = "restore link"
		}
		fmt.Fprintf(out, "  %s: %s\n", what, n(cb.Path))
	}
	for _, item := range entry.Trashed {
		switch {
		case item.TrashPath == "":
			fmt.Fprintf(out, "  cannot restore, it was not saved: %s\n", n(item.OriginalPath))
		case item.Partial:
			fmt.Fprintf(out, "  restore from trash, only in part: %s\n", n(item.OriginalPath))
		default:
			fmt.Fprintf(out, "  restore from trash: %s\n", n(item.OriginalPath))
		}
	}
	for _, mb := range entry.MetadataBackups {
		fmt.Fprintf(out, "  restore permissions: %s\n", n(mb.Path))
	}
	for _, g := range entry.GitResets() {
		fmt.Fprintf(out, "  reset git HEAD%s back to: %s\n", inRepo(entry, g, d), g.SHA)
	}
	if len(entry.Unhandled) > 0 {
		fmt.Fprintf(out, "  note: %d change(s) from this command could not be safely reconstructed and are not part of this undo: %s\n", len(entry.Unhandled), n(fmt.Sprint(entry.Unhandled)))
	}
	// Said before asking, in plain words: what is there now is never thrown
	// away by an undo, so a person who changed a file since can still say yes.
	if aside := undo.WillSetAside(entry); len(aside) > 0 {
		fmt.Fprintln(out, "  What is there now will not be lost: these are moved to synapse's trash (~/.synapse/trash) first, in case you still need them:")
		for _, p := range aside {
			fmt.Fprintf(out, "    %s\n", n(p))
		}
	}
	if len(entry.GitResets()) > 0 {
		fmt.Fprintln(out, "  Any changes you have not committed are saved first (see git stash list).")
	}

	// The newest step may belong to another folder or another session: a
	// request that changed nothing records nothing, so undo reaches further
	// back than the person expects (finding r2-atk5-03), and every synapse
	// shares one journal. Undo then asks about that, by name, and with no one
	// to ask it does nothing (D56). A folder or session that cannot be told
	// counts as another one.
	question := "apply this undo?"
	if where := elsewhere(entry); where != "" {
		fmt.Fprintf(out, "  This step was done %s.\n", where)
		if !interactive {
			fmt.Fprintf(errOut, "Not undone: this step was done %s, and there is no one here to confirm undoing it (the answers are coming from a file or another program). Run synapse undo from a terminal to be asked.\n", where)
			tel.UndoInvoked(taskID, entry.Command, telemetry.UndoRefused, "no one at a terminal to confirm a step done "+where)
			return exitDeclined
		}
		question = "this step was done " + where + ". Undo it anyway?"
	}
	if !confirmFn(question) {
		fmt.Fprintln(out, "Cancelled.")
		// A declined undo is a finding, not a non-event: it says the
		// participant reached for recovery and then chose not to take it.
		tel.UndoInvoked(taskID, entry.Command, telemetry.UndoDeclined, "")
		return exitDeclined
	}

	// Removed only if it is still the entry shown: another synapse may have
	// added or undone something while the person was deciding, and applying
	// the shown entry after a different one was removed would lose that one.
	if err := undo.PopLastJournalIf(journalPath, recorded); err != nil {
		if errors.Is(err, undo.ErrJournalChanged) {
			fmt.Fprintln(errOut, "error: the undo history changed while you were deciding (another synapse was running), so nothing was undone. Run synapse undo again to see the newest entry.")
		} else {
			fmt.Fprintf(errOut, "error: %s\n", d(err.Error()))
		}
		tel.UndoInvoked(taskID, entry.Command, telemetry.UndoFailed, err.Error())
		return 1
	}
	res := undo.ApplySafely(entry)
	if res.Aborted {
		// Nothing changed, so the entry goes back: it can still be undone.
		if err := undo.AppendJournal(journalPath, recorded); err != nil {
			fmt.Fprintf(errOut, "error: could not put the entry back in the undo journal: %s\n", d(err.Error()))
		}
	}
	for _, k := range res.Kept {
		if k.Cleared {
			fmt.Fprintf(out, "kept: what was at %s is now at %s\n", n(k.Path), n(k.TrashPath))
		} else {
			fmt.Fprintf(out, "kept: a copy of %s is at %s\n", n(k.Path), n(k.TrashPath))
		}
	}
	for _, g := range res.GitStashes {
		fmt.Fprintf(out, "kept: your uncommitted changes%s are saved as git stash %s (git stash list shows it; git stash apply brings them back)\n", inRepo(recorded, undo.GitRepo{Dir: g.Dir}, d), g.SHA)
	}
	if errs := res.Errs; len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintf(errOut, "error: %s\n", d(e.Error()))
		}
		// "The participant tried to recover and could not" is precisely the
		// observation the study needs; logging only successes would bias the
		// record toward the system working.
		tel.UndoInvoked(taskID, entry.Command, telemetry.UndoFailed, errs[0].Error())
		return 1
	}
	fmt.Fprintln(out, "Undo complete.")
	tel.UndoInvoked(taskID, entry.Command, telemetry.UndoApplied, "")
	return 0
}

// elsewhere says where the entry was recorded relative to here, in words, or
// "" when it was this folder in this session.
func elsewhere(e undo.Entry) string {
	cwd, _ := os.Getwd() // "" when unknown, which counts as another folder
	folder, session := e.Elsewhere(cwd, undo.CurrentSession())
	dir := "a folder that was not recorded"
	if e.Dir != "" {
		dir = nameSafe(e.Dir)
	}
	switch {
	case folder && session:
		return "in another folder (" + dir + ") and in another session (another terminal, or a chat window that has since closed)"
	case folder:
		return "in another folder (" + dir + ")"
	case session:
		return "in another session (another terminal, or a chat window that has since closed)"
	}
	return ""
}

// ago says how long ago t was, in words a person reads at a glance.
func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d minute(s) ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d hour(s) ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d day(s) ago", int(d.Hours()/24))
}

// inRepo names a repository other than the folder the step ran in, as
// " in <dir>"; for the folder itself it is empty, so the common message
// reads as it always did.
func inRepo(e undo.Entry, g undo.GitRepo, display func(string) string) string {
	if g.Dir == "" || g.Dir == e.Dir {
		return ""
	}
	return " in " + display(g.Dir)
}
