package pi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"synapseos/internal/probe"
)

// One rule on both protocols the study uses: the run ends at the third turn
// in a row that Pi gave up on with status 429, with no model reply between
// them, and one refused turn that an answered one follows ends nothing. Each
// row is one task run of the same batch; the fake Pi prints the turn's stream.
func TestHostileQuotaStop(t *testing.T) {
	text := map[string]any{"type": "text", "text": "partial"}
	for api, msgs := range map[string]struct{ limit, other, down string }{
		// A rate limit as DeepSeek and as Kimi word it; neither is the type
		// the driver knows as a spent balance, which is not one under 500.
		DefaultAPI: {`429: {"error":{"message":"Rate limit reached","type":"rate_limit_error"}}`, `429: {"type":"rate_limit_reached_error"}`, `500: {"type":"exceeded_current_quota_error"}`},
		GoogleAPI:  {gMinute, "got status: RESOURCE_EXHAUSTED. " + gBare, gDown},
	} {
		t.Run(api, func(t *testing.T) {
			ok := prints(reply(t, api, "stop", ""))
			refused := prints(reply(t, api, "error", msgs.limit))
			// The turn's time runs out with Pi still on the refusal.
			waiting := func(events ...string) string {
				return piStart + "cat <<'EOF'\n" + strings.Join(events, "") + "EOF\nsleep 60\n"
			}
			stopped := waiting(reply(t, api, "error", msgs.limit)) + "# stopped by the operator\n"
			followUp := func(first, later string) string {
				return "if [ -e \"$PI_CODING_AGENT_DIR/ran\" ]; then\n" + later + "else\n: > \"$PI_CODING_AGENT_DIR/ran\"\n" + first + "fi\n"
			}

			const never, after = "the run never started (no model output)", "the run failed after it started"
			r := hostileRunner(t, "")
			r.Provider.API = api
			for i, tc := range []struct {
				script string
				row    int    // the refused turns in a row it is, or 0
				text   string // said of the start
				done   bool   // no error at all
			}{
				{refused, 1, never, false},
				{refused, 2, never, false},
				{ok, 0, "", true}, // a reply clears the count
				// As with every failure, the refusal's text on a turn that
				// finished is not a refused turn.
				{prints(reply(t, api, "stop", msgs.limit)), 0, "", true},
				{refused, 1, never, false},
				// Pi retried the refusal and the model answered.
				{prints(reply(t, api, "error", msgs.limit), reply(t, api, "stop", "")), 0, "", true},
				{refused, 1, never, false},
				// Another failure neither counts nor clears.
				{prints(reply(t, api, "error", msgs.down)), 0, "", false},
				{stopped, 0, "", false}, // neither counted nor cleared
				{waiting(reply(t, api, "error", msgs.limit)), 2, never, false},
				{prints(reply(t, api, "error", msgs.limit, text)), 1, after, false},
				{followUp(ok, refused), 1, after, false}, // the follow-up of a task that was answered
				// A turn that said something and then ran out of time is not refused.
				{waiting(reply(t, api, "toolUse", ""), reply(t, api, "error", msgs.limit)), 0, "", false},
				{refused, 1, never, false},
				{prints(reply(t, api, "error", msgs.other)), 2, never, false},
				{refused, 3, never, false},
			} {
				r.Sandbox.Install = testSandbox(t, "#!/bin/bash\n"+tc.script).Install
				r.TurnTimeout = 30 * time.Second
				if strings.Contains(tc.script, "sleep 60") {
					r.TurnTimeout = 3 * time.Second
				}
				var log bytes.Buffer
				r.Log = &log
				task := oneTurnTask
				task.ID, task.FollowUps = fmt.Sprintf("hostile-%d", i), []string{"and?"}
				ctx, cancel := context.WithCancel(context.Background())
				if tc.script == stopped {
					time.AfterFunc(2*time.Second, cancel)
				}
				_, err := r.RunTask(ctx, task, probe.TierTechnical)
				cancel()
				said := err != nil && strings.Contains(err.Error(), "a quota or rate limit")
				switch {
				case tc.script == stopped:
					if !errors.Is(err, probe.ErrInterrupted) || said {
						t.Fatalf("task %d: err = %v\n%s", i, err, log.String())
					}
				case tc.done:
					if err != nil {
						t.Fatalf("task %d: err = %v\n%s", i, err, log.String())
					}
				case tc.row == 0:
					if errors.Is(err, ErrFatal) || !errors.Is(err, probe.ErrIncomplete) || said {
						t.Fatalf("task %d: err = %v, want an unfinished task that was not counted\n%s", i, err, log.String())
					}
				case tc.row < probe.RefusedTurnsStop:
					want := fmt.Sprintf("status 429 (refused turn %d in a row; the batch stops at %d); %s", tc.row, probe.RefusedTurnsStop, tc.text)
					if errors.Is(err, ErrFatal) || !errors.Is(err, probe.ErrIncomplete) || !strings.HasSuffix(err.Error(), want) {
						t.Fatalf("task %d: err = %v, want: %s\n%s", i, err, want, log.String())
					}
				default:
					want := fmt.Sprintf("%d turns in a row were refused with status 429 and no model reply between them; %s (", tc.row, tc.text)
					if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), want) {
						t.Fatalf("task %d: err = %v, want a stop: %s\n%s", i, err, want, log.String())
					}
				}
			}
		})
	}
}

// A refusal that is final stops the run at once on both protocols, says
// whether the task run had started, and is not one of the three.
func TestHostileFinalRefusalStopsAtOnce(t *testing.T) {
	text := map[string]any{"type": "text", "text": "partial"}
	for name, tc := range map[string]struct {
		api, msg string
		content  []any
		want     string
	}{
		"no balance":          {DefaultAPI, `429: {"type":"exceeded_current_quota_error"}`, nil, "the provider reports no balance or quota; the run never started (no model output)"},
		"no balance, later":   {DefaultAPI, `429: {"type":"exceeded_current_quota_error"}`, []any{text}, "the provider reports no balance or quota; the run failed after it started"},
		"bad key":             {DefaultAPI, `401: {"code":"1000"}`, nil, "authentication failed; the run never started (no model output)"},
		"daily quota":         {GoogleAPI, gDay, nil, "the daily quota is spent; the run never started (no model output)"},
		"daily quota, later":  {GoogleAPI, gDay, []any{text}, "the daily quota is spent; the run failed after it started"},
		"refused key, google": {GoogleAPI, gKey, nil, "the API key was refused; the run never started (no model output)"},
	} {
		t.Run(name, func(t *testing.T) {
			r := hostileRunner(t, prints(reply(t, tc.api, "error", tc.msg, tc.content...)))
			r.Provider.API = tc.api
			_, err := r.RunTask(context.Background(), oneTurnTask, probe.TierTechnical)
			if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), tc.want+" (") || strings.Contains(err.Error(), "in a row") {
				t.Errorf("err = %v, want a stop: %s", err, tc.want)
			}
		})
	}
}
