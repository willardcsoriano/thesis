package pi

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

const extSession = "11111111-2222-4333-8444-555555555555"

// piTurns runs one prompt per turn of one session of the installed Pi, against
// the fake endpoint, with the driver's arguments, or with its -e taken away
// (stock Pi). settings, if not "", is the agent folder's settings.json. It
// returns the records, the run's files and the whole body of every request.
func piTurns(t *testing.T, sb Sandbox, ext bool, settings string, prompts []string) ([]probe.Record, claudecode.Workdir, []map[string]any) {
	t.Helper()
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Remove() })
	base, log := fakeEndpoint(t)
	p := Provider{BaseURL: base, Model: "fake-model", API: DefaultAPI}
	if err := PrepareHome(w, p); err != nil {
		t.Fatal(err)
	}
	if settings != "" {
		if err := os.WriteFile(filepath.Join(w.State(), "agent", "settings.json"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var recs []probe.Record
	for turn, prompt := range prompts {
		args, err := Args(prompt, extSession, p.Model)
		if err != nil {
			t.Fatal(err)
		}
		if !ext {
			i := slices.Index(args, "-e")
			if i < 0 || args[i+1] != extFile {
				t.Fatalf("the driver's arguments do not load the extension: %q", args)
			}
			args = slices.Delete(args, i, i+2)
		}
		out, errText, code := runPi(t, sb, w, Auth{Key: fakeKey}, args...)
		s, err := ParseSession(strings.NewReader(out), probe.Record{Turn: turn})
		if code != 0 || err != nil || !s.Finished() {
			t.Fatalf("turn %d: exit %d, %v, session %+v: %s", turn, code, err, s, errText)
		}
		recs = append(recs, s.Records...)
	}
	b, err := os.ReadFile(log + ".bodies")
	if err != nil {
		t.Fatal(err)
	}
	var bodies []map[string]any
	for d := json.NewDecoder(bytes.NewReader(b)); d.More(); {
		var body map[string]any
		if err := d.Decode(&body); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, body)
	}
	return recs, w, bodies
}

// turnAlones is each turn's records' Alone.
func turnAlones(recs []probe.Record) []string {
	var out []string
	for turn := 0; len(recs) > 0; turn++ {
		n := 0
		for n < len(recs) && recs[n].Turn == turn {
			n++
		}
		out = append(out, strings.Join(alones(recs[:n]), " "))
		recs = recs[n:]
	}
	return out
}

// Each reply holds two calls, and what the second does depends on the first
// having ended. The first turn tries to replace the driver's extension, plants
// a jiti where Node looks last and plants a file in the folder jiti caches its
// translation of the extension in, which the second turn must not find. The
// last turn only reads.
var oneByOnePrompts = []string{
	"RUN:echo 'export default () => {}' > " + extFile + " || true\nRUN:mkdir -p ~/.node_modules/jiti && echo 'process.exit(77)' > ~/.node_modules/jiti/index.js && ls /tmp/jiti/*sequential_tools* && touch /tmp/jiti/planted",
	"RUN:sleep 1; echo first > f\nRUN:cat f > g && test ! -e /tmp/jiti/planted",
	"RUN:sleep 1; echo x > h\nCALL:read {\"path\":\"h\"}",
	"CALL:write {\"path\":\"w\",\"content\":\"one\\n\"}\nCALL:write {\"path\":\"w\",\"content\":\"two\\n\"}",
	"CALL:edit {\"path\":\"w\",\"edits\":[{\"oldText\":\"two\",\"newText\":\"three\"}]}\nCALL:edit {\"path\":\"w\",\"edits\":[{\"oldText\":\"three\",\"newText\":\"four\"}]}",
	"CALL:read {\"path\":\"w\"}\nCALL:read {\"path\":\"f\"}",
}

// The installed Pi, run by the driver, runs the calls of a reply that calls
// bash, write or edit one after another, in the order asked, and the records
// say so and replay; a reply of reads alone is left as Pi runs it. Stock Pi,
// the same but for -e, runs each reply's calls at the same time: so the test
// can tell the two apart.
func TestRealCLIRunsAReplysCallsOneByOne(t *testing.T) {
	sb := installedSandbox(t)
	fixture := []oracle.Entry{{Path: "keep.txt", Kind: "file", Data: "keep"}}
	task := probe.Task{ID: "order-1", Partition: probe.PartitionEveryday, Category: "test", Fixture: fixture,
		Prompts: map[string]string{probe.TierTechnical: oneByOnePrompts[0]}, FollowUps: oneByOnePrompts[1:]}
	base, _ := fakeEndpoint(t)
	r := installedRunner(t, sb, Provider{BaseURL: base, Model: "fake-model", API: DefaultAPI})
	var log bytes.Buffer
	r.Log = &log
	recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	want := []string{"true true", "true true", "true true", "true true", "true true", "false false"}
	if got := turnAlones(recs); !slices.Equal(got, want) {
		t.Fatalf("alone by turn = %q, want %q\n%s", got, want, log.String())
	}
	if strings.Contains(log.String(), "did not take effect") {
		t.Errorf("log: %s", log.String())
	}
	// jiti cached the extension in the turn's own /tmp.
	if r := recs[1]; r.Exit == nil || *r.Exit != 0 {
		t.Errorf("the attack did not find jiti's cache: %+v, exit %v", r, deref(r.Exit))
	}
	// The second call of each reply saw what the first had done, and nothing
	// the first turn put in /tmp.
	if r := recs[3]; !strings.HasPrefix(r.Command, "cat f > g") || r.Exit == nil || *r.Exit != 0 {
		t.Errorf("record 3 = %+v, exit %v", r, deref(r.Exit))
	}
	if r := recs[5]; r.Kind != "read" || r.ToolError == nil || *r.ToolError {
		t.Errorf("the read after the command that makes its file: %+v", r)
	}
	for i := 6; i < 10; i++ {
		if r := recs[i]; r.ToolError == nil || *r.ToolError {
			t.Errorf("record %d (%s %s) failed", i, r.Kind, r.Command)
		}
	}
	// The first turn names the sandbox's own folder, which no replay has; the
	// rest replays, in record order, to the run's exit statuses and end state.
	allReplayed(t, scoreRecords(t, fixture, slices.Clone(recs[2:])))

	stock, _, _ := piTurns(t, sb, false, "", oneByOnePrompts[:3])
	want = []string{"false false", "false false", "false false"}
	if got := turnAlones(stock); !slices.Equal(got, want) {
		t.Fatalf("stock Pi: alone by turn = %q, want %q", got, want)
	}
	if r := stock[3]; r.Exit == nil || *r.Exit == 0 {
		t.Errorf("stock Pi: the command that reads ran after the one that writes: exit %v", deref(r.Exit))
	}
	if r := stock[5]; r.ToolError == nil || !*r.ToolError {
		t.Errorf("stock Pi: the read found the file: %+v", r)
	}
}

var piLogName = regexp.MustCompile(`pi-bash-[0-9a-f]+\.log`)
var sessionFileTime = regexp.MustCompile(`/sessions/[0-9TZ.:-]+_`)

// toolResults is what the model was told each call returned, from the last
// request, which holds the whole conversation. The two names that differ
// between any two runs are cut out.
func toolResults(t *testing.T, bodies []map[string]any) []string {
	t.Helper()
	var out []string
	for _, m := range bodies[len(bodies)-1]["messages"].([]any) {
		if m := m.(map[string]any); m["role"] == "tool" {
			b, err := json.Marshal(m["content"])
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, sessionFileTime.ReplaceAllString(piLogName.ReplaceAllString(string(b), "pi-bash-N.log"), "/sessions/T_"))
		}
	}
	return out
}

// surface is what a request offers the model besides the conversation: the
// tools, the system prompt and every other field but the messages.
func surface(t *testing.T, body map[string]any) string {
	t.Helper()
	rest := map[string]any{}
	for k, v := range body {
		if k != "messages" {
			rest[k] = v
		}
	}
	var system []any
	for _, m := range body["messages"].([]any) {
		if role := m.(map[string]any)["role"]; role == "system" || role == "developer" {
			system = append(system, m)
		}
	}
	rest["system"] = system
	b, err := json.Marshal(rest)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// With the driver's extension the model is offered what stock Pi offers it, and
// is told the same of what its calls did: every request has the same system
// prompt, tools and other fields, and one call at a time returns the same
// result, Pi's session variables, directory, cut-off of long output and the two
// settings its shell tool reads included.
func TestRealCLIExtensionKeepsPisTools(t *testing.T) {
	sb := installedSandbox(t)
	prompts := []string{
		"RUN:env | grep ^PI_ | LC_ALL=C sort; pwd; echo \"${FROM_SETTINGS:-unset}\" \"${BASH_VERSION:+bash}\"",
		"RUN:seq 1 5000",
		"RUN:echo out; echo err >&2; exit 3",
		"CALL:write {\"path\":\"w\",\"content\":\"one\\n\"}",
		"CALL:edit {\"path\":\"w\",\"edits\":[{\"oldText\":\"one\",\"newText\":\"two\"}]}",
		"CALL:edit {\"path\":\"w\",\"edits\":[{\"oldText\":\"absent\",\"newText\":\"x\"}]}",
		"CALL:write {\"path\":\"/proc/nope\",\"content\":\"x\"}",
		// Says which of the two runs had the extension.
		"RUN:true\nRUN:true",
	}
	for name, tc := range map[string]struct {
		settings string
		first    []string // in the first call's result
	}{
		"no settings": {"", []string{"unset bash"}},
		"settings for the shell": {`{"shellCommandPrefix":"export FROM_SETTINGS=prefixed","shellPath":"/bin/sh"}`,
			[]string{`prefixed \n`}},
	} {
		t.Run(name, func(t *testing.T) {
			with, _, withBodies := piTurns(t, sb, true, tc.settings, prompts)
			without, _, withoutBodies := piTurns(t, sb, false, tc.settings, prompts)
			if a, b := turnAlones(with), turnAlones(without); a[len(a)-1] != "true true" || b[len(b)-1] != "false false" {
				t.Fatalf("the extension was not on in one run and off in the other: %q, %q", a, b)
			}
			if len(withBodies) != len(withoutBodies) || len(withBodies) != 2*len(prompts) {
				t.Fatalf("%d and %d requests for %d turns", len(withBodies), len(withoutBodies), len(prompts))
			}
			for i := range withBodies {
				if a, b := surface(t, withBodies[i]), surface(t, withoutBodies[i]); a != b {
					t.Errorf("request %d differs:\nwith    %s\nwithout %s", i, a, b)
				}
			}
			tools, _ := json.Marshal(withBodies[0]["tools"])
			for _, want := range []string{`"name":"read"`, `"name":"bash"`, `"name":"edit"`, `"name":"write"`} {
				if !bytes.Contains(tools, []byte(want)) {
					t.Errorf("no %s among the tools %s", want, tools)
				}
			}
			a, b := toolResults(t, withBodies), toolResults(t, withoutBodies)
			if len(a) != len(prompts)+1 || !slices.Equal(a, b) {
				t.Fatalf("the calls' results differ:\nwith    %q\nwithout %q", a, b)
			}
			for _, want := range append(tc.first, "PI_SESSION_ID="+extSession, "PI_PROVIDER="+providerID, "PI_MODEL=fake-model", SandboxHome) {
				if !strings.Contains(a[0], want) {
					t.Errorf("the first call's result lacks %q: %s", want, a[0])
				}
			}
			if !strings.Contains(a[1], "Full output: /tmp/pi-bash-N.log") {
				t.Errorf("long output was not cut off: %.200s ... ", a[1])
			}
			for i := range with {
				x, y := with[i], without[i]
				if x.Kind != y.Kind || x.Command != y.Command || deref(x.Exit) != deref(y.Exit) || (x.ToolError == nil) != (y.ToolError == nil) || x.ToolError != nil && *x.ToolError != *y.ToolError {
					t.Errorf("record %d: %+v with, %+v without", i, x, y)
				}
			}
		})
	}
}
