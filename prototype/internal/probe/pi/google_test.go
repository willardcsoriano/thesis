package pi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"synapseos/internal/probe"
)

// Error texts in the forms Pi 1.12.0 gave them against the fake endpoint
// (TestRealCLIGoogleRefusals): the body as JSON, and after "got status: " when
// it arrived inside the stream. The bodies are modelled, not Google's own
// (NOTES.md, "The native Google protocol").
const (
	gKey    = `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"API_KEY_INVALID"}]}}`
	gDay    = `{"error":{"code":429,"message":"You exceeded your current quota, please check your plan and billing details.","status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.QuotaFailure","violations":[{"quotaId":"GenerateRequestsPerDayPerProjectPerModel-FreeTier"}]},{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"1s"}]}}`
	gMinute = `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","details":[{"violations":[{"quotaId":"GenerateContentInputTokensPerModelPerMinute-FreeTier"}]}]}}`
	gBare   = `{"error":{"code":429,"message":"Resource has been exhausted (e.g. check quota).","status":"RESOURCE_EXHAUSTED"}}`
	gDown   = `{"error":{"code":503,"message":"overloaded","status":"UNAVAILABLE"}}`
)

func TestGoogleStop(t *testing.T) {
	const unnamed = "a quota or rate limit was hit, and the refusal does not say which"
	for name, tc := range map[string]struct{ msg, want string }{
		"refused key":           {gKey, "the API key was refused"},
		"key inside a stream":   {"got status: INVALID_ARGUMENT. " + gKey, "the API key was refused"},
		"unauthenticated":       {`{"error":{"code":401,"status":"UNAUTHENTICATED"}}`, "authentication failed"},
		"billing":               {`{"error":{"code":402}}`, "payment required"},
		"denied":                {`{"error":{"code":403,"status":"PERMISSION_DENIED"}}`, "access refused"},
		"unknown model":         {`{"error":{"code":404,"status":"NOT_FOUND"}}`, "no such endpoint or model (check -base-url and -model)"},
		"daily":                 {gDay, "the daily quota is spent"},
		"daily inside a stream": {"got status: RESOURCE_EXHAUSTED. " + gDay, "the daily quota is spent"},
		"per minute":            {gMinute, "a per-minute limit was hit"},
		"daily and per minute": {`{"error":{"code":429,"details":[{"violations":[{"quotaId":"APerMinute"},{"quotaId":"BPerDay"}]}]}}`,
			"the daily quota is spent"},
		"daily listed first": {`{"error":{"code":429,"details":[{"violations":[{"quotaId":"BPerDay"},{"quotaId":"APerMinute"}]}]}}`,
			"the daily quota is spent"},
		"no quota named":             {gBare, unnamed},
		"a quota id of another kind": {`{"error":{"code":429,"details":[{"violations":[{"quotaId":"SomethingElse"}]}]}}`, unnamed},
		// What the SDK builds from a body that is not JSON.
		"a page from a proxy":      {`{"error":{"message":"<html>slow down</html>","code":429,"status":"Too Many Requests"}}`, unnamed},
		"bad request":              {`{"error":{"code":400,"message":"made-up","status":"INVALID_ARGUMENT"}}`, ""},
		"server error":             {gDown, ""},
		"stream cut":               {"Google stream ended without a finish reason", ""},
		"unreachable":              {"fetch failed", ""},
		"no body after the status": {"got status: RESOURCE_EXHAUSTED", ""},
		"cut JSON":                 {gDay[:60], ""},
		"error is not an object":   {`{"error":"429"}`, ""},
		"another protocol's text":  {`429: {"code":"1113"}`, ""},
		"empty":                    {"", ""},
	} {
		if got := googleStop(tc.msg); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// line is one stream event.
func line(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

// reply is the end of one assistant message as Pi prints it on api.
func reply(t *testing.T, api, stopReason, errorMessage string, content ...any) string {
	return line(t, map[string]any{"type": "message_end", "message": map[string]any{"role": "assistant", "api": api,
		"model": "asked", "stopReason": stopReason, "errorMessage": errorMessage, "content": append([]any{}, content...)}})
}

// Pi's "model" on a message is the id it asked for. On the Google protocol it
// names no other, so no model_version is recorded; and whether the model was
// heard from at all is read off the messages.
func TestGoogleModelVersionAndOutput(t *testing.T) {
	text := map[string]any{"type": "text", "text": "partial"}
	call := `{"type":"tool_execution_start","toolCallId":"c","toolName":"bash","args":{"command":"ls"}}` + "\n"
	system := `{"type":"message_end","message":{"role":"system","content":""}}` + "\n"
	for name, tc := range map[string]struct {
		stream  string
		version string
		output  bool
	}{
		"google":  {system + reply(t, GoogleAPI, "toolUse", "") + call, "", true},
		"openai":  {reply(t, DefaultAPI, "toolUse", "") + call, "asked", true},
		"named":   {strings.Replace(reply(t, GoogleAPI, "toolUse", ""), `"model":`, `"responseModel":"served","model":`, 1) + call, "served", true},
		"refused": {system + reply(t, GoogleAPI, "error", gDay) + call, "", false},
		"aborted": {reply(t, GoogleAPI, "aborted", "") + call, "", false},
		"partial": {reply(t, GoogleAPI, "error", gDay, text) + call, "", true},
		"then ok": {reply(t, GoogleAPI, "error", gBare) + reply(t, GoogleAPI, "stop", "") + call, "", true},
		"ok then": {reply(t, GoogleAPI, "stop", "") + reply(t, GoogleAPI, "error", gBare) + call, "", true},
	} {
		s, err := ParseSession(strings.NewReader(tc.stream), probe.Record{})
		if err != nil || len(s.Records) != 1 || s.Records[0].ModelVersion != tc.version || s.Output != tc.output {
			t.Errorf("%s: %v, records %+v, output %v; want version %q, output %v", name, err, s.Records, s.Output, tc.version, tc.output)
		}
	}
}

// prints is a fake Pi's shell text for one turn's stream.
func prints(events ...string) string {
	return piStart + "cat <<'EOF'\n" + strings.Join(events, "") + `{"type":"agent_settled","aborted":false}` + "\nEOF\n"
}

// The three refusals the study expects, and what is told apart around them.
// They run a fake Pi, so they hold where Pi is not installed.
func TestHostileGoogleStops(t *testing.T) {
	const never, after = "; the run never started (no model output)", "; the run failed after it started"
	ok := func() string { return prints(reply(t, GoogleAPI, "stop", "")) }
	refused := func(msg string, content ...any) string {
		return prints(reply(t, GoogleAPI, "error", msg, content...))
	}
	text := map[string]any{"type": "text", "text": "partial"}
	for name, tc := range map[string]struct {
		api          string
		first, later string // the fake's script for each turn
		want         string // in a stop's text; empty: not a stop
		done         bool   // no error at all
	}{
		"refused key":         {first: refused(gKey), want: "the API key was refused" + never},
		"rate limit":          {first: refused(gMinute), want: "a per-minute limit was hit" + never},
		"daily quota":         {first: refused(gDay), want: "the daily quota is spent" + never},
		"unnamed limit":       {first: refused(gBare), want: "does not say which" + never},
		"partial answer":      {first: refused("got status: RESOURCE_EXHAUSTED. "+gDay, text), want: "the daily quota is spent" + after},
		"an earlier reply":    {first: prints(reply(t, GoogleAPI, "toolUse", ""), reply(t, GoogleAPI, "error", gDay)), want: "the daily quota is spent" + after},
		"on a follow-up":      {first: ok(), later: refused(gKey), want: "the API key was refused" + after},
		"retried and through": {first: prints(reply(t, GoogleAPI, "error", gBare), reply(t, GoogleAPI, "stop", "")), later: ok(), done: true},
		"server error":        {first: refused(gDown)},
		// As on the other protocols, a turn that finished stops nothing.
		"error text on a finished turn": {first: prints(reply(t, GoogleAPI, "stop", gDay)), later: ok(), done: true},
		// The other protocols keep their own rules: this text stops nothing there.
		"google text elsewhere": {api: DefaultAPI, first: prints(reply(t, DefaultAPI, "error", gDay))},
	} {
		t.Run(name, func(t *testing.T) {
			script := tc.first
			if tc.later != "" {
				script = "if [ -e \"$PI_CODING_AGENT_DIR/ran\" ]; then\n" + tc.later + "else\n: > \"$PI_CODING_AGENT_DIR/ran\"\n" + tc.first + "fi\n"
			}
			r := hostileRunner(t, script)
			r.Provider.API = GoogleAPI
			if tc.api != "" {
				r.Provider.API = tc.api
			}
			task := oneTurnTask
			task.FollowUps = []string{"and?"}
			_, err := r.RunTask(context.Background(), task, probe.TierTechnical)
			switch {
			case tc.done:
				if err != nil {
					t.Errorf("err = %v", err)
				}
			case tc.want == "":
				if errors.Is(err, ErrFatal) || !errors.Is(err, probe.ErrIncomplete) {
					t.Errorf("err = %v, want an unfinished task and no stop", err)
				}
			case !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), tc.want):
				t.Errorf("err = %v, want a stop: %s", err, tc.want)
			}
		})
	}
}

// A refusal that quotes the key back, as a URL holding it would, is stopped on
// and kept with the key replaced: in the error that goes to status.jsonl, the
// log and every file.
func TestHostileGoogleKeyInRefusal(t *testing.T) {
	msg := `{"error":{"code":403,"message":"denied for https://example.invalid/v1beta/models/m?key=KEYHERE","status":"PERMISSION_DENIED"}}`
	script := strings.Replace(prints(reply(t, GoogleAPI, "error", msg)), "<<'EOF'", "<<EOF", 1)
	r := hostileRunner(t, strings.ReplaceAll(script, "KEYHERE", "$AGENTPROBE_PI_API_KEY"))
	r.Provider.API = GoogleAPI
	_, err, seen := runHostile(t, context.Background(), r)
	if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), "access refused") || !strings.Contains(err.Error(), "key=<redacted>") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error()+seen, fakeKey) {
		t.Errorf("the error, the log or the stderr file holds the key: %v %s", err, seen)
	}
	assertNoSecret(t, r.Out, fakeKey)
}
