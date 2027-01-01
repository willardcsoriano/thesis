package claudecode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"synapseos/internal/probe"
)

// checkSystem replaces the CLI's system prompt for a credential check, so the
// one request is as small as the CLI lets it be.
const checkSystem = "Reply with the single word ok."

// Check makes one small model request on the runner's credential, in the
// driver's own sandbox and with no tools, and returns nil when the model
// answered. A plan token has no status command that asks the provider
// (`claude auth status` reports a made-up token as signed in), so this is the
// only check there is.
//
// Its error is one of this package's own sentences, never the CLI's words,
// which can repeat what an endpoint sent. Nothing it writes is kept. A request
// that is refused may be tried a second time by the CLI.
func (r Runner) Check(ctx context.Context) error {
	if err := CheckFlagValue("model", r.Model); err != nil {
		return err
	}
	w, err := NewWorkdir()
	if err != nil {
		return errors.New("no working folder could be made")
	}
	defer w.Remove()
	out, err := os.MkdirTemp("", "agentprobe-check-")
	if err != nil {
		return errors.New("no working folder could be made")
	}
	defer os.RemoveAll(out)

	inner := []string{r.Sandbox.Exe(), "-p", "--output-format", "stream-json", "--verbose",
		"--tools", "", "--max-turns", "1", "--model", r.Model, "--no-session-persistence",
		"--system-prompt", checkSystem, "ok?"}
	env, secrets, _ := r.Env()
	if !r.Endpoint.Set() {
		// The check runs no command (--tools ""), so there is none to keep
		// the token from, and it goes in the environment.
		env = slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, TokenDescriptorEnv+"=") })
		env = append(env, TokenEnv+"="+r.Token)
	}
	env = append(env, "CLAUDE_CODE_MAX_RETRIES=0", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
	res, err := Exec(ctx, r.Sandbox.Argv(w, "", inner), env, filepath.Join(out, "check.jsonl"), r.TurnTimeout, secrets, Lifeline(r.Sandbox.Net, w))
	if err != nil {
		return errors.New("the CLI could not be started in the sandbox")
	}
	s, _ := ParseSession(bytes.NewReader(res.Stream), probe.Record{})
	switch {
	case res.Interrupted:
		return errors.New("interrupted")
	case res.TimedOut:
		return fmt.Errorf("no answer within %s", r.TurnTimeout)
	case s.Result == nil:
		return fmt.Errorf("the CLI ended without a result (exit %d)", res.Code)
	case !s.Result.IsError:
		return nil
	}
	// The status field, not the text: the CLI words a 429 with no number.
	if s.Result.Status != 0 {
		return errors.New(probe.StatusReason(s.Result.Status))
	}
	if authFailure(s.Result.Text) {
		return errors.New("the credential was refused")
	}
	return errors.New("the CLI reported that the request failed")
}
