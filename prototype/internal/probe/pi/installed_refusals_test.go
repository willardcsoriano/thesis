package pi

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"synapseos/internal/probe"
)

// The installed Pi on the OpenAI-style protocol, against the fake endpoint
// answering in the envelope Kimi's API documents (an error type and no code;
// platform.kimi.ai/docs/api/errors, read 2027-01-02): a spent balance stops
// the run at the turn it ends, after Pi's own retries of the 429; a rate
// limit and an overloaded server are refused turns, counted; and a key the
// platform does not know, one made in the provider's other region among them,
// stops the run at its one request.
func TestRealCLIOpenAIRefusals(t *testing.T) {
	sb := installedSandbox(t) // skips here, under the listed name, where the CLI is absent
	const never, after = "the run never started (no model output)", "the run failed after it started"
	const spent = "the provider reports no balance or quota"
	for name, tc := range map[string]struct {
		prompt, followUp string
		why, when        string // empty why: not a stop
		requests         int
		records          int
	}{
		"spent balance":        {prompt: "ERR:429 type=exceeded_current_quota_error", why: spent, when: never, requests: 4},
		"rate limit":           {prompt: "ERR:429 type=rate_limit_reached_error", when: never, requests: 4},
		"overloaded":           {prompt: "ERR:429 type=engine_overloaded_error", when: never, requests: 4},
		"another region's key": {prompt: "ERR:401 type=invalid_authentication_error", why: "authentication failed", when: never, requests: 1},
		"spent on a follow-up": {prompt: "RUN:echo hi", followUp: "ERR:429 type=exceeded_current_quota_error", why: spent, when: after,
			requests: 6, records: 1},
	} {
		t.Run(name, func(t *testing.T) {
			base, log := fakeEndpoint(t)
			r := installedRunner(t, sb, Provider{BaseURL: base, Model: "fake-model", API: DefaultAPI})
			var said bytes.Buffer
			r.Log = &said
			task := oneTurnTask
			task.Prompts = map[string]string{probe.TierTechnical: tc.prompt}
			if tc.followUp != "" {
				task.FollowUps = []string{tc.followUp}
			}
			recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
			switch {
			case tc.why == "":
				want := "status 429 (refused turn 1 in a row; the batch stops at 3); " + tc.when
				if errors.Is(err, ErrFatal) || !errors.Is(err, probe.ErrIncomplete) || !strings.HasSuffix(err.Error(), want) {
					t.Errorf("err = %v, want a counted refusal and no stop: %s\n%s", err, want, said.String())
				}
			case !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), tc.why+"; "+tc.when+" (") || strings.Contains(err.Error(), "in a row"):
				t.Errorf("err = %v, want a stop: %s; %s\n%s", err, tc.why, tc.when, said.String())
			}
			if len(recs) != tc.records {
				t.Errorf("records = %+v", recs)
			}
			if got := requestCount(t, log); got != tc.requests {
				t.Errorf("%d requests, want %d: %s", got, tc.requests, said.String())
			}
			assertNoSecret(t, r.Out, fakeKey)
			if err != nil && strings.Contains(said.String()+err.Error(), fakeKey) {
				t.Error("the log or the error holds the key")
			}
		})
	}
}
