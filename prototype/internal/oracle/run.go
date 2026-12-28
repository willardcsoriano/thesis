package oracle

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
)

// setupTries is how many times a sandbox is built before its failure counts.
const setupTries = 3

// Errors is where RunSandbox puts what bubblewrap and the command write to
// standard error. It is emptied before each try.
type Errors interface {
	io.Writer
	Reset()
}

// RunSandbox runs bubblewrap on the arguments build returns, with no standard
// input and standard output discarded, and reports whether the command ran:
// only then does bubblewrap write an "exit-code" record to the descriptor
// --json-status-fd names, which the command does not get.
//
// Where bubblewrap exits by itself without that record it failed while building
// the sandbox, so nothing ran, and the arguments are built and tried again: a
// socket that was to be covered may have gone since it was listed (#586). A
// bubblewrap that was killed is not tried again, as its command may have run.
//
// err is build's, or the one from running bubblewrap.
func RunSandbox(ctx context.Context, bwrap string, build func() ([]string, error), stderr Errors) (ran bool, err error) {
	for try := 1; ; try++ {
		args, err := build()
		if err != nil {
			return false, err
		}
		stderr.Reset()
		ran, err = runOnce(ctx, bwrap, args, stderr)
		var exit *exec.ExitError
		if ran || try == setupTries || ctx.Err() != nil || !errors.As(err, &exit) || !exit.Exited() {
			return ran, err
		}
	}
}

func runOnce(ctx context.Context, bwrap string, args []string, stderr io.Writer) (bool, error) {
	status, err := os.CreateTemp("", "sandbox-status-")
	if err != nil {
		return false, err
	}
	defer os.Remove(status.Name())
	defer status.Close()
	c := exec.CommandContext(ctx, bwrap, append([]string{"--json-status-fd", "3"}, args...)...)
	c.ExtraFiles = []*os.File{status}
	c.Stderr = stderr
	runErr := c.Run()
	recorded, err := os.ReadFile(status.Name())
	if err != nil {
		return false, err
	}
	return strings.Contains(string(recorded), `"exit-code"`), runErr
}
