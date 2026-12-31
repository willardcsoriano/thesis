package codex

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// checkPrompt is the whole of a credential check's request beyond what the
// CLI itself adds to every one.
const checkPrompt = "Reply with the single word ok. Run no command."

// The CLI's words for a request it gave up on, seen on 0.180.0 with a plan
// sign-in: a 429 names its status only here, and a 5xx names none.
var (
	gaveUp       = regexp.MustCompile(`last status: (\d{3}) `)
	highDemand   = "currently experiencing high demand"
	usageReached = "hit your usage limit" // in the CLI's binary; not seen from a provider
)

// Check makes one small model turn on the runner's credential, in the
// driver's own sandbox, and returns nil when the turn finished. A plan
// sign-in has no status command that asks the provider (`codex login status`
// reports a made-up key as signed in), so this is the only check there is.
// An accepted check is one model request. A failing one is tried again by the
// CLI, up to 30 times for a 5xx on 0.180.0, and the built-in provider a
// sign-in uses cannot be told otherwise; no model answers those.
//
// Its error is one of this package's own sentences, never the CLI's words,
// which can repeat what an endpoint sent. Nothing it writes is kept.
func (r Runner) Check(ctx context.Context) error {
	noFolder := errors.New("no working folder could be made")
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
	env := r.Sandbox.Env(r.Auth)
	if s := r.Auth.SignIn; s != nil {
		if err := s.Fresh(time.Now(), r.TurnTimeout); err != nil {
			return err
		}
		if r.testAPI != "" {
			env = append(env, "CODEX_REFRESH_TOKEN_URL_OVERRIDE="+r.testAPI+"/oauth/token")
		}
	}
	res, err := claudecode.Exec(ctx, turn.Argv, env, turn.Raw, r.TurnTimeout, r.Auth.Secrets(), turn.Lifeline)
	if err != nil {
		return errors.New("the CLI could not be started in the sandbox")
	}
	s, _ := ParseStream(bytes.NewReader(res.Stream))
	switch {
	case res.Interrupted:
		return errors.New("interrupted")
	case res.TimedOut:
		return fmt.Errorf("no answer within %s", r.TurnTimeout)
	case s.Failed:
		for _, re := range []*regexp.Regexp{status, gaveUp} {
			if m := re.FindStringSubmatch(s.Error); m != nil {
				code, _ := strconv.Atoi(m[1])
				return errors.New(probe.StatusReason(code))
			}
		}
		switch {
		case strings.Contains(s.Error, highDemand):
			return errors.New("the provider failed; try again later")
		case strings.Contains(s.Error, usageReached):
			return errors.New("the plan's usage limit is reached; wait for it to reset")
		}
		if why := fatalError(s.Error); why != "" {
			return errors.New(why)
		}
		return errors.New("the CLI reported that the request failed")
	case !s.Finished():
		return fmt.Errorf("the CLI ended without finishing the turn (exit %d)", res.Code)
	}
	return nil
}
