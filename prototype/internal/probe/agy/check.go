package agy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// checkPrompt is the whole of a credential check's request beyond what the
// CLI itself adds to every one.
const checkPrompt = "Reply with the single word ok. Run no command."

// Check makes one small model turn on the runner's credential, in the driver's
// own sandbox, and returns nil when the turn finished. A turn is the check,
// not `agy models`, because only a turn takes the path a run takes, with its
// model.
//
// Its error is one of this package's own sentences, never the CLI's words,
// which can repeat what an endpoint sent. Nothing it writes is kept.
func (r Runner) Check(ctx context.Context) error {
	noFolder := errors.New("no working folder could be made")
	if s := r.Auth.SignIn; s != nil {
		if err := s.Fresh(time.Now(), r.TurnTimeout); err != nil {
			return err
		}
	}
	w, err := claudecode.NewWorkdir()
	if err != nil {
		return noFolder
	}
	defer w.Remove()
	if r.Out, err = os.MkdirTemp("", "agentprobe-check-"); err != nil {
		return noFolder
	}
	defer os.RemoveAll(r.Out)
	if os.Mkdir(filepath.Join(r.Out, "raw"), 0o700) != nil || PrepareHome(w, r.Auth) != nil {
		return noFolder
	}
	turn, err := r.turn("credential", "check", w, 0, checkPrompt, "")
	if err != nil {
		return err
	}
	res, err := claudecode.Exec(ctx, turn.Argv, r.Sandbox.Env(r.Auth, r.Provider), turn.Raw, r.TurnTimeout, r.Auth.Secrets(), turn.Lifeline)
	if err != nil {
		return errors.New("the CLI could not be started in the sandbox")
	}
	s, _ := ParseStream(bytes.NewReader(Sanitize(res.Stream)))
	stderr := trimExt(turn.Raw) + ".stderr"
	code, reported := errorStatus(stderr)
	switch {
	case res.Interrupted:
		return errors.New("interrupted")
	case res.TimedOut:
		return fmt.Errorf("no answer within %s", r.TurnTimeout)
	case s.Finished && (s.Status == "SUCCESS" || recoveredTurn(s, res.Code, reported, false)):
		return nil
	}
	switch {
	case code == 429:
		return errors.New("the usage limit is reached; wait for it to reset")
	case code != 0:
		return errors.New(probe.StatusReason(code))
	case !s.Started && signedOut(stderr):
		return errors.New("the sign-in was not accepted")
	case s.Status == "ERROR":
		return errors.New("the CLI reported that the request failed")
	}
	return fmt.Errorf("the CLI ended without finishing the turn (exit %d)", res.Code)
}

// signedOut reports whether the CLI asked to be signed in, as 1.4.0 does when
// it does not take the token it has.
func signedOut(stderrPath string) bool {
	b, err := os.ReadFile(stderrPath)
	return err == nil && strings.Contains(string(b), "Authentication required")
}
