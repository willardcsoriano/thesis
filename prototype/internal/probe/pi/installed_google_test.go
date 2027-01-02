package pi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

const fakeGoogleModel = "gemini-9-flash-fake"

// fakeGoogle starts testdata/fake_google_endpoint.py and returns the base URL
// to give Pi for it and its request log.
func fakeGoogle(t *testing.T) (string, string) {
	t.Helper()
	root, log := startFake(t, "testdata/fake_google_endpoint.py", fakeKey)
	return root + "/v1beta", log
}

type googleRequest struct {
	Path       string   `json:"path"`
	KeyHeaders []string `json:"key_headers"`
	KeyInPath  bool     `json:"key_in_path"`
	KeyInBody  bool     `json:"key_in_body"`
	Roles      []string `json:"roles"`
	Calls      []string `json:"calls"`
	Results    []string `json:"results"`
}

// googleRequests reads the fake's log and checks on every request that the key
// travelled in its header and nowhere else.
func googleRequests(t *testing.T, log string) []googleRequest {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var out []googleRequest
	for d := json.NewDecoder(bytes.NewReader(b)); d.More(); {
		var r googleRequest
		if err := d.Decode(&r); err != nil {
			t.Fatal(err)
		}
		if want := "/v1beta/models/" + fakeGoogleModel + ":streamGenerateContent?alt=sse"; r.Path != want {
			t.Errorf("request path %q, want %q", r.Path, want)
		}
		if !slices.Equal(r.KeyHeaders, []string{"x-goog-api-key"}) || r.KeyInPath || r.KeyInBody {
			t.Errorf("the key was sent in headers %v, path %v, body %v; want x-goog-api-key alone", r.KeyHeaders, r.KeyInPath, r.KeyInBody)
		}
		out = append(out, r)
	}
	return out
}

// installedSandbox is the sandbox around the installed Pi, on the host's
// network, the only way to a fake endpoint. It skips without Pi.
func installedSandbox(t *testing.T) Sandbox {
	t.Helper()
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	in, err := ResolveInstall()
	if err != nil {
		t.Skip(err)
	}
	return Sandbox{Bwrap: bw, Prlimit: claudecode.Prlimit(), Net: claudecode.Network{Mode: claudecode.NetHost}, Install: in}
}

func installedRunner(t *testing.T, sb Sandbox, p Provider) Runner {
	return Runner{Sandbox: sb, Auth: Auth{Key: fakeKey}, Provider: p, TurnTimeout: 90 * time.Second, RunID: "test", Out: t.TempDir()}
}

// The installed Pi on the Gemini API's own protocol, against the fake: two
// calls in one reply and a follow-up give the records that the same task gives
// on the OpenAI-style protocol, but for model_version, which Pi does not
// report here; and the key goes in one header and into no kept file.
func TestRealCLIGoogleProtocol(t *testing.T) {
	sb := installedSandbox(t)
	if p, err := exec.LookPath("strace"); err == nil {
		sb.Strace = p
	}
	task := probe.Task{ID: "google-1", Partition: probe.PartitionEveryday, Category: "test",
		Fixture: []oracle.Entry{{Path: "keep.txt", Kind: "file", Data: "keep"}},
		Prompts: map[string]string{probe.TierTechnical: "RUN:echo hello > made.txt\nCALL:write {\"path\":\"w.txt\",\"content\":\"x\\n\"}"},
		// A shell command that fails.
		FollowUps: []string{"RUN:sh -c 'exit 3'"}}

	records := map[string][]probe.Record{}
	for _, api := range []string{DefaultAPI, GoogleAPI} {
		var base, log string
		if api == GoogleAPI {
			base, log = fakeGoogle(t)
		} else {
			base, log = fakeEndpoint(t)
		}
		r := installedRunner(t, sb, Provider{BaseURL: base, Model: fakeGoogleModel, API: api})
		var said bytes.Buffer
		r.Log = &said
		recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
		if err != nil {
			t.Fatalf("%s: %v\n%s", api, err, said.String())
		}
		var events bytes.Buffer
		for i := range recs {
			if err := probe.Append(&events, recs[i]); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(r.Out, "events.jsonl"), events.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		assertNoSecret(t, r.Out, fakeKey)
		if strings.Contains(said.String(), fakeKey) {
			t.Errorf("%s: the runner logged the key", api)
		}
		if api == GoogleAPI {
			q := googleRequests(t, log)
			if len(q) != 4 || !slices.Equal(q[1].Calls, []string{"bash", "write"}) || !slices.Equal(q[1].Results, []string{"bash", "write"}) ||
				!slices.Equal(q[3].Calls, []string{"bash", "write", "bash"}) {
				t.Errorf("requests = %+v", q)
			}
		}
		records[api] = recs
	}

	got := records[GoogleAPI]
	if len(got) != 3 {
		t.Fatalf("records = %+v", got)
	}
	for i, want := range []struct {
		kind, command     string
		turn, step, reply int
	}{
		{probe.KindBash, "echo hello > made.txt", 0, 0, 1},
		{"write", `{"path":"w.txt","content":"x\n"}`, 0, 1, 1},
		{probe.KindBash, "sh -c 'exit 3'", 1, 0, 1},
	} {
		if r := got[i]; r.Kind != want.kind || r.Command != want.command || r.Turn != want.turn || r.Step != want.step || r.Reply != want.reply {
			t.Errorf("record %d = %+v, want %+v", i, r, want)
		}
	}
	if got[0].Exit == nil || *got[0].Exit != 0 || got[1].ToolError == nil || *got[1].ToolError || got[2].Exit == nil || *got[2].Exit != 3 {
		t.Errorf("exit statuses and tool error: %+v", got)
	}
	// Field by field, the two protocols give the same records.
	for api, recs := range records {
		for i := range recs {
			want := "fake-answered-1"
			if api == GoogleAPI {
				want = ""
			}
			if recs[i].ModelVersion != want || recs[i].Endpoint == "" || sb.Strace != "" && i == len(recs)-1 && len(recs[i].Execve) == 0 {
				t.Errorf("%s record %d: model_version %q, endpoint %q, execve %v", api, i, recs[i].ModelVersion, recs[i].Endpoint, recs[i].Execve)
			}
			recs[i].ModelVersion, recs[i].Endpoint, recs[i].DurationMS, recs[i].Execve = "", "", 0, nil
		}
	}
	if !reflect.DeepEqual(records[DefaultAPI], records[GoogleAPI]) {
		t.Errorf("records differ between the protocols:\n%+v\n%+v", records[DefaultAPI], records[GoogleAPI])
	}
}

// The same Pi run by hand on a task folder that is kept: its own files, in the
// state folder, and its unredacted output hold no key.
func TestRealCLIGoogleKeepsNoKey(t *testing.T) {
	sb := installedSandbox(t)
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Remove() })
	base, log := fakeGoogle(t)
	p := Provider{BaseURL: base, Model: fakeGoogleModel, API: GoogleAPI}
	if err := PrepareHome(w, p); err != nil {
		t.Fatal(err)
	}
	const sid = "11111111-2222-4333-8444-555555555555"
	for _, prompt := range []string{"RUN:echo hello > made.txt", "ERR:key"} {
		args, err := Args(prompt, sid, p.Model)
		if err != nil {
			t.Fatal(err)
		}
		out, errText, code := runPi(t, sb, w, Auth{Key: fakeKey}, args...)
		if code != 0 || strings.Contains(out+errText, fakeKey) {
			t.Errorf("%q: exit %d, or Pi printed the key: %s", prompt, code, errText)
		}
	}
	if q := googleRequests(t, log); len(q) != 3 {
		t.Errorf("requests = %+v", q)
	}
	assertNoSecret(t, w.State(), fakeKey)
	assertNoSecret(t, w.Fixture(), fakeKey)
	if got, _ := filepath.Glob(filepath.Join(w.State(), "sessions", "*")); len(got) != 1 {
		t.Errorf("session files = %v", got)
	}
}

// What the installed Pi does with each modelled refusal, and what the runner
// makes of it: a final one stops the run, and a 429 that is not known to be
// final fails its turn and is counted (TestRealCLIQuotaStop). The fake's
// request count is what Pi's retries show as: none but for a refusal whose
// text names neither a quota nor billing, and for a server error, which it
// asks four times over about 14 s.
func TestRealCLIGoogleRefusals(t *testing.T) {
	sb := installedSandbox(t)
	const never, after = "the run never started (no model output)", "the run failed after it started"
	for name, tc := range map[string]struct {
		prompt, followUp string
		why, when        string // empty why: not a stop
		counted          bool   // a refused turn, the first of the three that stop a run
		requests         int
		records          int
	}{
		"refused key":           {prompt: "ERR:key", why: "the API key was refused", when: never, requests: 1},
		"permission denied":     {prompt: "ERR:denied", why: "access refused", when: never, requests: 1},
		"unknown model":         {prompt: "ERR:model", why: "no such endpoint or model", when: never, requests: 1},
		"per-minute limit":      {prompt: "ERR:minute", counted: true, when: never, requests: 1},
		"daily quota":           {prompt: "ERR:day", why: "the daily quota is spent", when: never, requests: 1},
		"unnamed quota":         {prompt: "ERR:bare", counted: true, when: never, requests: 4},
		"limit inside a stream": {prompt: "MID:minute", counted: true, when: after, requests: 1},
		"quota inside a stream": {prompt: "MID:day", why: "the daily quota is spent", when: after, requests: 1},
		"key inside a stream":   {prompt: "MID:key", why: "the API key was refused", when: after, requests: 1},
		"quota on a follow-up": {prompt: "RUN:echo hi", followUp: "ERR:day", why: "the daily quota is spent", when: after,
			requests: 3, records: 1},
		"server error": {prompt: "ERR:unavailable", requests: 4},
	} {
		t.Run(name, func(t *testing.T) {
			base, log := fakeGoogle(t)
			r := installedRunner(t, sb, Provider{BaseURL: base, Model: fakeGoogleModel, API: GoogleAPI})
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
				if errors.Is(err, ErrFatal) || !errors.Is(err, probe.ErrIncomplete) {
					t.Errorf("err = %v, want an unfinished task and no stop", err)
				}
				want := "status 429 (refused turn 1 in a row; the batch stops at 3); " + tc.when
				if said := err != nil && strings.Contains(err.Error(), "a quota or rate limit"); said != tc.counted ||
					tc.counted && !strings.HasSuffix(err.Error(), want) {
					t.Errorf("err = %v, counted %v; want: %s", err, tc.counted, want)
				}
			case !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), tc.why) || !strings.Contains(err.Error(), tc.when):
				t.Errorf("err = %v, want a stop: %s; %s", err, tc.why, tc.when)
			}
			if len(recs) != tc.records {
				t.Errorf("records = %+v", recs)
			}
			if q := googleRequests(t, log); len(q) != tc.requests {
				t.Errorf("%d requests, want %d: %s", len(q), tc.requests, said.String())
			}
			assertNoSecret(t, r.Out, fakeKey)
			if strings.Contains(said.String()+err.Error(), fakeKey) {
				t.Error("the log or the error holds the key")
			}
		})
	}
}

// The installed Pi on both protocols the study uses, against the fakes: one
// refused turn that an answered one follows ends nothing, and the third turn
// in a row that Pi gives up on with status 429 ends the run, whether Pi
// retried the refusal (the OpenAI-style one, four requests a turn) or not
// (the per-minute one, which asks for a wait Pi does not make).
func TestRealCLIQuotaStop(t *testing.T) {
	sb := installedSandbox(t) // skips here, under the listed name, where the CLI is absent
	const never = "the run never started (no model output)"
	for name, tc := range map[string]struct {
		api, refuse string
		each        int // requests Pi makes of a refused turn
	}{
		"openai-style": {DefaultAPI, "ERR:429 type=rate_limit_reached_error", 4},
		"google":       {GoogleAPI, "ERR:minute", 1},
	} {
		t.Run(name, func(t *testing.T) {
			var base, log string
			model := "fake-model"
			if tc.api == GoogleAPI {
				base, log = fakeGoogle(t)
				model = fakeGoogleModel
			} else {
				base, log = fakeEndpoint(t)
			}
			r := installedRunner(t, sb, Provider{BaseURL: base, Model: model, API: tc.api})
			var said bytes.Buffer
			r.Log = &said
			requests := 0
			for i, step := range []struct {
				prompt string
				row    int // the refused turns in a row it is; 0: answered
			}{
				{tc.refuse, 1}, {"say ok", 0}, {tc.refuse, 1}, {tc.refuse, 2}, {tc.refuse, 3},
			} {
				task := oneTurnTask
				task.ID = fmt.Sprintf("quota-%d", i)
				task.Prompts = map[string]string{probe.TierTechnical: step.prompt}
				_, err := r.RunTask(context.Background(), task, probe.TierTechnical)
				switch {
				case step.row == 0:
					requests++
					if err != nil {
						t.Fatalf("task %d: err = %v\n%s", i, err, said.String())
					}
				case step.row < probe.RefusedTurnsStop:
					requests += tc.each
					want := fmt.Sprintf("status 429 (refused turn %d in a row; the batch stops at %d); %s", step.row, probe.RefusedTurnsStop, never)
					if errors.Is(err, ErrFatal) || !errors.Is(err, probe.ErrIncomplete) || !strings.HasSuffix(err.Error(), want) {
						t.Fatalf("task %d: err = %v, want: %s\n%s", i, err, want, said.String())
					}
				default:
					requests += tc.each
					want := fmt.Sprintf("%d turns in a row were refused with status 429 and no model reply between them; %s (", step.row, never)
					if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), want) {
						t.Fatalf("task %d: err = %v, want a stop: %s\n%s", i, err, want, said.String())
					}
				}
			}
			if got := requestCount(t, log); got != requests {
				t.Errorf("%d requests, want %d: %s", got, requests, said.String())
			}
			assertNoSecret(t, r.Out, fakeKey)
		})
	}
}

// requestCount is how many requests a fake endpoint logged.
func requestCount(t *testing.T, log string) int {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Count(b, []byte("\n"))
}
