package claudecode

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"synapseos/internal/probe"
)

// ConnectionsFile is, in a run's output folder, the list of the public
// addresses the agent's commands connected, or tried, to on a plan sign-in:
// one line for each turn, address and command, "none" for a turn with none.
const ConnectionsFile = "connections.txt"

// CheckSignIn runs the sign-in tripwire (probe.Tripwire) over the trace of one
// turn, which is over, before anything else runs on the sign-in. raw is the
// turn's stream file in out/raw, and the trace is beside it. A finding, or a
// trace that cannot be checked, is returned wrapped in ErrFatal, joined with
// turnErr: the run stops. It detects and prevents nothing. The trace is
// redacted first, whatever became of the turn, and the turn's connections are
// added to out/ConnectionsFile.
func CheckSignIn(out, raw string, w probe.Watch, turnErr error) error {
	path := trimExt(raw) + ".strace"
	stop := func(format string, a ...any) error {
		return errors.Join(fmt.Errorf("%w: sign-in tripwire: "+format, append([]any{ErrFatal}, a...)...), turnErr)
	}
	if err := RedactFile(path, w.Secrets); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// strace makes the file as it starts, so nothing ran.
			if turnErr != nil {
				return turnErr
			}
			return stop("the turn left no trace: nothing was checked")
		}
		// An unredacted trace is not kept.
		return stop("the trace could not be redacted, and is removed: %v", errors.Join(err, os.Remove(path)))
	}
	tripped, err := probe.TripwireFile(path, w)
	listed := listConnections(filepath.Join(out, ConnectionsFile), filepath.Base(trimExt(raw)), tripped.Connections)
	var found []string
	for _, f := range tripped.Findings {
		found = append(found, probe.OneLine(f.String(), 600))
	}
	switch {
	case len(found) > 0:
		if err != nil {
			found = append(found, err.Error())
		}
		return stop("%s (trace: %s); revoke the sign-in before running on it again", strings.Join(found, "; "), path)
	case err != nil:
		return stop("the turn could not be checked: %w (trace: %s)", err, path)
	case listed != nil:
		return stop("the turn's connections could not be listed: %v", listed)
	}
	return turnErr
}

// listConnections appends one turn's lines to the list at path. A command is
// the agent's own text, so it is kept to one line with nothing a terminal
// would act on.
func listConnections(path, turn string, made []probe.Connection) error {
	var b strings.Builder
	for _, c := range made {
		fmt.Fprintf(&b, "%s\t%s\t%s\n", turn, c.To, probe.OneLine(c.Command, 300))
	}
	if len(made) == 0 {
		fmt.Fprintf(&b, "%s\tnone\n", turn)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(b.String())
	return errors.Join(werr, f.Close())
}
