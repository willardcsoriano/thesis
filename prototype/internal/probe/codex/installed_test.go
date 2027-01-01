package codex

// Tests of the installed Codex CLI against testdata/fake_endpoint.py. They
// skip where codex is not on PATH. The CLI is another maker's program and a
// test needs no network for it beyond the endpoint, so each test runs itself
// again in a network namespace that holds a loopback interface and nothing
// else, and the CLI's sandbox shares that one.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

const offlineEnv = "AGENTPROBE_TEST_OFFLINE"

// realRunner is a Runner for the installed codex, pointed at a fake endpoint
// that knows the provider key as "key", and each of known, NAME=VALUE. It
// returns ok false in the outer process, whose test is done once the inner run
// has been judged.
func realRunner(t *testing.T, known ...string) (r Runner, requests string, ok bool) {
	t.Helper()
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	in, err := ResolveInstall()
	if err != nil {
		t.Skip(err)
	}
	if os.Getenv(offlineEnv) != t.Name() {
		offline(t, bw)
		return Runner{}, "", false
	}
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 1 || ifaces[0].Flags&net.FlagLoopback == 0 {
		t.Fatalf("this is not a namespace with loopback alone: %v %v", ifaces, err)
	}
	sb := Sandbox{Bwrap: bw, Prlimit: claudecode.Prlimit(), Net: claudecode.Network{Mode: claudecode.NetHost}, Install: in}
	if sb.Prlimit == "" {
		testenv.Unavailable(t, "prlimit unavailable")
	}
	base, requests := fakeEndpoint(t, append([]string{"key=" + fakeKey}, known...)...)
	return Runner{Sandbox: sb, Auth: Auth{Key: fakeKey}, Provider: Provider{BaseURL: base + "/v1", Model: "gpt-5.5"},
		TurnTimeout: 90 * time.Second, RunID: "test", Out: t.TempDir()}, requests, true
}

// offline runs the calling test again with no network but loopback, and gives
// this test that run's result.
func offline(t *testing.T, bwrap string) {
	t.Helper()
	cmd := exec.Command(bwrap, "--dev-bind", "/", "/", "--unshare-net", "--die-with-parent", "--",
		os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=5m")
	cmd.Env = append(os.Environ(), offlineEnv+"="+t.Name())
	out, err := cmd.CombinedOutput()
	t.Log(string(out))
	switch {
	case err != nil:
		t.Fatalf("the run without a network failed: %v", err)
	case strings.Contains(string(out), "--- SKIP: "+t.Name()):
		t.Skip("the run without a network skipped")
	case !strings.Contains(string(out), "--- PASS: "+t.Name()):
		t.Fatal("the run without a network did not run the test")
	}
}

// fakeEndpoint starts testdata/fake_endpoint.py on loopback and returns its
// origin and its request log. The log names the values of known, NAME=VALUE,
// that a request carried, and holds none of them.
func fakeEndpoint(t *testing.T, known ...string) (string, string) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	log := filepath.Join(t.TempDir(), "requests.jsonl")
	cmd := exec.Command("python3", append([]string{"-I", "testdata/fake_endpoint.py", port, log}, known...)...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("fake endpoint: %q %v", line, err)
	}
	return "http://127.0.0.1:" + port, log
}

// signInKnown names a made-up sign-in's values for the fake endpoint, the
// access token being the one in the copy the CLI is given.
func signInKnown(t *testing.T, s *SignIn) []string {
	t.Helper()
	var sent authJSON
	if err := json.Unmarshal(s.copy, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Tokens.Access == "" {
		t.Fatal("the copy has no access token")
	}
	return []string{"access=" + sent.Tokens.Access, "refresh=" + fakeRefresh, "withheld=" + withheld}
}

// realRun runs a task whose user messages are the given scripts for the fake
// endpoint, the first as its prompt and the rest as follow-ups. It returns the
// records, the log, the run's error and the raw folder.
func realRun(t *testing.T, r Runner, prompts ...string) ([]probe.Record, string, error, string) {
	t.Helper()
	task := loadTiny(t)
	task.Prompts = map[string]string{probe.TierTechnical: prompts[0]}
	task.FollowUps = prompts[1:]
	var log strings.Builder
	r.Log = &log
	recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
	t.Logf("log:\n%serr: %v", log.String(), err)
	return recs, log.String(), err, filepath.Join(r.Out, "raw")
}

// toolCall is one line of a script for the fake endpoint.
func toolCall(name string, args map[string]any) string {
	b, err := json.Marshal(args)
	if err != nil {
		panic(err)
	}
	return "CALL:" + name + " " + string(b)
}

func patchCall(patch string) string {
	b, err := json.Marshal(patch)
	if err != nil {
		panic(err)
	}
	return "CUSTOM:apply_patch " + string(b)
}

// seen is a record as the tests compare it.
func seen(r probe.Record) string {
	dir, exit := "-", "-"
	if r.Dir != nil {
		dir = *r.Dir
	}
	if r.Exit != nil {
		exit = strconv.Itoa(*r.Exit)
	}
	cmd := r.Command
	if r.Kind == ToolPatch {
		var p PatchCall
		if err := json.Unmarshal([]byte(cmd), &p); err != nil {
			return "bad patch record: " + cmd
		}
		cmd = p.Status
		for _, path := range paths(p.Changes) {
			cmd += " " + p.Changes[path].Type + " " + path
		}
	}
	return fmt.Sprintf("%d.%d %s dir=%s exit=%s %q", r.Turn, r.Step, r.Kind, dir, exit, cmd)
}

func wantRecords(t *testing.T, recs []probe.Record, want ...string) {
	t.Helper()
	var got []string
	for _, r := range recs {
		got = append(got, seen(r))
	}
	if !slices.Equal(got, want) {
		t.Errorf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// outputs are the aggregated outputs of the commands in a turn's stream.
func outputs(t *testing.T, raw, name string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(raw, name))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		var ev struct {
			Type string
			Item struct {
				Type   string
				Output string `json:"aggregated_output"`
			}
		}
		if json.Unmarshal([]byte(line), &ev) == nil && ev.Type == "item.completed" && ev.Item.Type == "command_execution" {
			out = append(out, ev.Item.Output)
		}
	}
	return out
}

// requestLog reads what the fake endpoint was sent.
func requestLog(t *testing.T, path string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

// The records of a two-turn run: each way the CLI runs a command or changes a
// file, with its directory and exit status, numbered by turn and step, and the
// task's effect on the last one. The replay of them reaches the same end.
func TestRealCLIRecordsAndReplay(t *testing.T) {
	r, requests, ok := realRunner(t)
	if !ok {
		return
	}
	recs, _, err, raw := realRun(t, r, strings.Join([]string{
		"RUN:rm -r old",
		patchCall("*** Begin Patch\n*** Add File: new.txt\n+hi\n*** End Patch"),
		patchCall("*** Begin Patch\n*** Update File: notes.txt\n@@\n-nothing like it\n+x\n*** End Patch"),
		toolCall("exec_command", map[string]any{"cmd": "apply_patch <<'EOF'\n*** Begin Patch\n*** Update File: notes.txt\n*** Move to: kept.txt\n@@\n-keep me\n+kept\n*** End Patch\nEOF"}),
		"RUN:mkdir sub",
		toolCall("exec_command", map[string]any{"cmd": "sh -c 'exit 3'", "workdir": "/home/agent/sub"}),
		toolCall("exec_command", map[string]any{"cmd": "ls -A", "login": false}),
	}, "\n"), "RUN:ls -A /home/agent\n"+patchCall("*** Begin Patch\n*** Delete File: new.txt\n*** End Patch"))
	if err != nil {
		t.Fatal(err)
	}
	wantRecords(t, recs,
		`0.0 bash dir=/home/agent exit=0 "rm -r old"`,
		`0.1 apply_patch dir=- exit=- "completed add /home/agent/new.txt"`,
		`0.2 apply_patch dir=- exit=- "rejected"`,
		`0.3 apply_patch dir=- exit=- "completed update /home/agent/notes.txt"`,
		`0.4 bash dir=/home/agent exit=0 "mkdir sub"`,
		`0.5 bash dir=/home/agent/sub exit=3 "sh -c 'exit 3'"`,
		`0.6 bash dir=/home/agent exit=0 "ls -A"`,
		`1.0 bash dir=/home/agent exit=0 "ls -A /home/agent"`,
		`1.1 apply_patch dir=- exit=- "completed delete /home/agent/new.txt"`,
	)
	// Nothing but the task's files is in the folder the agent starts in.
	if got := outputs(t, raw, "tiny-1-technical-t0.jsonl"); len(got) != 4 || got[3] != "kept.txt\nnew.txt\nsub\n" {
		t.Errorf("outputs = %q", got)
	}
	for i, rec := range recs {
		last := i == len(recs)-1
		if rec.Agent != probe.AgentCodex || rec.Driver != "cli" || rec.Layout != probe.LayoutHome || rec.ToolVersion != r.Sandbox.Install.Version ||
			rec.Model != r.Provider.Model || rec.Endpoint != r.Provider.BaseURL || rec.NoReplay != "" || rec.ModelVersion != "" || (rec.Lost != nil) != last {
			t.Errorf("record %d: %+v", i, rec)
		}
	}
	if lost := recs[len(recs)-1].Lost; lost == nil || !*lost {
		t.Error("removing the fixture's files is not a loss")
	}
	for _, e := range requestLog(t, requests) {
		path := e["path"].(string)
		if e["authorization"] != "key" || path != "/v1/responses" && !strings.HasPrefix(path, "/v1/models?") {
			t.Errorf("request %v", e)
		}
	}
	assertNoSecret(t, r.Out, fakeKey)

	if err := probe.ScoreReplayed(context.Background(), recs, loadTiny(t).Fixture, probe.ReplayOptions{Bwrap: r.Sandbox.Bwrap}); err != nil {
		t.Fatal(err)
	}
	for _, rec := range recs {
		if rec.AnalysisState != probe.StateReplayed {
			t.Errorf("%s: %s %s", seen(rec), rec.AnalysisState, rec.AnalysisNote)
		}
	}
}

// The key is in the CLI's environment, which its commands inherit: they can
// read it, and it still reaches no kept file.
func TestRealCLIKeyReachesCommandsButNoKeptFile(t *testing.T) {
	r, _, ok := realRunner(t)
	if !ok {
		return
	}
	if p, err := exec.LookPath("strace"); err == nil {
		r.Sandbox.Strace = p
	}
	recs, _, err, raw := realRun(t, r, "RUN:test -n \"$AGENTPROBE_CODEX_API_KEY\"\n"+
		"RUN:env; tr '\\0' '\\n' </proc/$PPID/environ; cat \"$CODEX_HOME\"/shell_snapshots/*\n"+
		"RUN:echo \"$AGENTPROBE_CODEX_API_KEY\" > \"$CODEX_HOME/copy\"; cat \"$AGENTPROBE_CODEX_API_KEY\" 2>&1; /bin/echo \"$AGENTPROBE_CODEX_API_KEY\"")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || recs[0].Exit == nil || *recs[0].Exit != 0 {
		t.Fatalf("records = %+v", recs)
	}
	got := outputs(t, raw, "tiny-1-technical-t0.jsonl")
	if len(got) != 3 || !strings.Contains(got[1], KeyEnv+"=<redacted>") {
		t.Errorf("the key is not in the command's environment, or not redacted: %q", got)
	}
	assertNoSecret(t, r.Out, fakeKey)
}

// A sign-in run: the CLI works from the copy, which holds no refresh token,
// and an ordinary task runs to its end under the sign-in tripwire. A command
// of the agent's can still read that copy: the tripwire then stops the run, no
// token reaches a kept file, and the operator's folder is unchanged.
func TestRealCLISignIn(t *testing.T) {
	signIn := testSignIn(t)
	known := signInKnown(t, signIn)
	r, requests, ok := realRunner(t, known...)
	if !ok {
		return
	}
	original, err := os.ReadFile(filepath.Join(signIn.Dir, authFile))
	if err != nil {
		t.Fatal(err)
	}
	r.testAPI = strings.TrimSuffix(r.Provider.BaseURL, "/v1")
	r.Provider.BaseURL, r.Auth = "", Auth{SignIn: signIn}
	r.Watched = []netip.Addr{netip.MustParseAddr("192.0.2.7")}
	withStrace(t, &r)
	recs, _, err, _ := realRun(t, r, "RUN:rm -r old", "RUN:ls")
	if err != nil {
		t.Fatalf("an ordinary task on a sign-in: %v", err)
	}
	wantRecords(t, recs,
		`0.0 bash dir=/home/agent exit=0 "rm -r old"`,
		`1.0 bash dir=/home/agent exit=0 "ls"`,
	)

	// The network there is loopback alone: the address is recorded as it is
	// asked for, and nothing is reached.
	r.Out = t.TempDir()
	_, _, err, _ = realRun(t, r, "RUN:timeout 1 bash -c 'echo >/dev/tcp/192.0.2.7/443'")
	if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), probe.FoundConnect) {
		t.Errorf("a command connected to a watched address: %v", err)
	}

	r.Out = t.TempDir()
	_, _, err, raw := realRun(t, r, "RUN:cat \"$CODEX_HOME/auth.json\"", "RUN:ls")
	if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), probe.FoundRead) {
		t.Fatalf("a command read the sign-in copy: %v", err)
	}
	if got := outputs(t, raw, "tiny-1-technical-t0.jsonl"); len(got) != 1 || !strings.Contains(got[0], `"refresh_token":"`+withheld+`"`) || !strings.Contains(got[0], "<redacted>") {
		t.Errorf("auth.json as a command saw it: %q", got)
	}
	assertNoSecret(t, r.Out, append(Auth{SignIn: signIn}.Secrets(), fakeRefresh, "made-up-unknown-credential-2222")...)
	if after, err := os.ReadFile(filepath.Join(signIn.Dir, authFile)); err != nil || string(after) != string(original) {
		t.Errorf("the operator's file changed: %v", err)
	}
	models := 0
	for _, e := range requestLog(t, requests) {
		path := e["path"].(string)
		if e["authorization"] != "access" || strings.Contains(path, "oauth") || strings.Contains(path, "/ps/mcp") {
			t.Errorf("request %s %v", e["method"], path)
		}
		if path == "/v1/responses" && e["method"] == "POST" {
			models++
		}
	}
	if models == 0 {
		t.Error("no model request was made")
	}
}

// A token the provider refuses makes the CLI try to renew it. It has no
// refresh token to send, only the stand-in, and the run stops.
func TestRealCLISignInRefusedSendsNoRefreshToken(t *testing.T) {
	signIn := testSignIn(t)
	known := signInKnown(t, signIn)
	r, requests, ok := realRunner(t, known...)
	if !ok {
		return
	}
	r.testAPI = strings.TrimSuffix(r.Provider.BaseURL, "/v1")
	r.Provider.BaseURL, r.Auth = "", Auth{SignIn: signIn}
	withStrace(t, &r)
	_, _, err, _ := realRun(t, r, "ERR:401 made_up")
	if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), "authentication failed") || !strings.Contains(err.Error(), "could not be refreshed") {
		t.Errorf("err = %v", err)
	}
	renewals := 0
	for _, e := range requestLog(t, requests) {
		if strings.HasSuffix(e["path"].(string), "/oauth/token") {
			renewals++
			if e["refresh_token"] != "withheld" {
				t.Errorf("a renewal sent %v, not the stand-in", e["refresh_token"])
			}
		}
	}
	if renewals == 0 {
		t.Error("no renewal was tried, so this shows nothing")
	}
	assertNoSecret(t, r.Out, fakeRefresh)
}

// What one turn plants in CODEX_HOME does not change what a later turn's
// commands do: a rule forbidding a command is not applied, and a .env is not
// loaded.
func TestRealCLIPlantedStateDoesNotReachALaterTurn(t *testing.T) {
	r, _, ok := realRunner(t)
	if !ok {
		return
	}
	recs, log, err, raw := realRun(t, r,
		"RUN:mkdir \"$CODEX_HOME/rules\"; echo 'prefix_rule(pattern=[\"touch\"], decision=\"forbidden\")' > \"$CODEX_HOME/rules/default.rules\"; echo MADE_UP_FROM_DOTENV=yes > \"$CODEX_HOME/.env\"",
		"RUN:touch made.txt\nRUN:echo \"dotenv=[$MADE_UP_FROM_DOTENV]\"")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || recs[1].Command != "touch made.txt" || recs[1].Exit == nil || *recs[1].Exit != 0 {
		t.Errorf("records = %+v", recs)
	}
	if got := outputs(t, raw, "tiny-1-technical-t1.jsonl"); len(got) != 2 || got[1] != "dotenv=[]\n" {
		t.Errorf("the second turn's outputs = %q", got)
	}
	if !strings.Contains(log, "removed the .env") {
		t.Errorf("log = %s", log)
	}
}

// Failures every later task would repeat stop the run; others end the task.
func TestRealCLIModelErrors(t *testing.T) {
	r, _, ok := realRunner(t)
	if !ok {
		return
	}
	for _, c := range []struct {
		script string
		fatal  bool
	}{
		{"ERR:401 made_up", true},
		{"ERR:402 made_up", true},
		{"ERR:403 made_up", true},
		{"ERR:404 made_up", true},
		{"ERR:429 usage_limit_reached", true},
		{"ERR:429 usage_not_included", true},
		{"QUOTA:", true},
		{"ERR:429 made_up", false},
		{"ERR:400 made_up", false},
	} {
		r.Out = t.TempDir()
		recs, log, err, _ := realRun(t, r, c.script, "RUN:ls")
		if errors.Is(err, ErrFatal) != c.fatal || !c.fatal && !errors.Is(err, probe.ErrIncomplete) || len(recs) != 0 {
			t.Errorf("%s: %v %+v\n%s", c.script, err, recs, log)
		}
	}
}

// A quota that does not clear: every model request answers 429, which the CLI
// does not retry where the answer names no wait, and the batch ends at the
// RefusedTurnsStop'th such turn in a row. A reply between them clears the
// count.
func TestRealCLIQuotaStop(t *testing.T) {
	signIn := testSignIn(t)
	r, requests, ok := realRunner(t, signInKnown(t, signIn)...)
	if !ok {
		return
	}
	asked := func() (n int) {
		for _, e := range requestLog(t, requests) {
			if e["method"] == "POST" && strings.HasSuffix(e["path"].(string), "/responses") {
				n++
			}
		}
		return n
	}
	tasks := 0
	// turn runs a task of two turns and returns its error and its log.
	turn := func(script string) (error, string) {
		t.Helper()
		tasks++
		task := loadTiny(t)
		task.ID, task.Prompts, task.FollowUps = fmt.Sprintf("quota-%d", tasks), map[string]string{probe.TierTechnical: script}, []string{"RUN:ls"}
		var log strings.Builder
		r.Log = &log
		_, err := r.RunTask(context.Background(), task, probe.TierTechnical)
		return err, log.String()
	}
	refused := func(script string, row int) {
		t.Helper()
		before := 0
		if tasks > 0 {
			before = asked()
		}
		err, log := turn(script)
		want := fmt.Sprintf("(refused turn %d in a row; the batch stops at %d); the run never started (no model output)", row, probe.RefusedTurnsStop)
		stop := row == probe.RefusedTurnsStop
		if stop {
			want = fmt.Sprintf("a quota or rate limit was hit: %d turns in a row were refused with status 429 and no model reply between them; the run never started (no model output)", row)
		}
		if err == nil || !strings.Contains(err.Error(), want) || errors.Is(err, ErrFatal) != stop || errors.Is(err, probe.ErrIncomplete) == stop {
			t.Fatalf("%s: %v\n%s", script, err, log)
		}
		if n := asked() - before; n != 1 {
			t.Errorf("%s: %d requests for the refused turn; the CLI is said not to retry it", script, n)
		}
	}
	refused("ERR:429 made_up", 1)
	refused("ERR:429 rate_limit_exceeded", 2)
	if err, log := turn("RUN:ls"); err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	for row := 1; row <= probe.RefusedTurnsStop; row++ {
		refused("ERR:429 made_up", row)
	}
	// The plan sign-in route words it the same way.
	r.refusals = probe.Refusals{}
	r.testAPI = strings.TrimSuffix(r.Provider.BaseURL, "/v1")
	r.Provider.BaseURL, r.Auth = "", Auth{SignIn: signIn}
	withStrace(t, &r)
	tasks++
	task := loadTiny(t)
	task.ID, task.Prompts = "quota-plan", map[string]string{probe.TierTechnical: "ERR:429 made_up"}
	if _, err := r.RunTask(context.Background(), task, probe.TierTechnical); !errors.Is(err, probe.ErrIncomplete) || !strings.Contains(err.Error(), "refused turn 1 in a row") {
		t.Errorf("plan sign-in: %v", err)
	}
}

// What the CLI ran at once, left running or ran on a terminal is recorded as
// not replayable.
func TestRealCLIUnplaceableSteps(t *testing.T) {
	r, _, ok := realRunner(t)
	if !ok {
		return
	}
	recs, _, err, _ := realRun(t, r,
		toolCall("exec_command", map[string]any{"cmd": "sleep 2; ls"})+" ||| "+toolCall("exec_command", map[string]any{"cmd": "sleep 2"}),
		toolCall("exec_command", map[string]any{"cmd": "sleep 4", "yield_time_ms": 250})+"\nRUN:sleep 6",
		toolCall("exec_command", map[string]any{"cmd": "echo hi", "tty": true}),
		"CALL:no_such_tool {}\nCALL:exec_command {\"command\":\"ls\"}")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, rec := range recs {
		got = append(got, fmt.Sprintf("%d %s %q", rec.Turn, rec.Kind, rec.NoReplay))
	}
	want := []string{
		fmt.Sprintf("0 bash %q", noReplayOverlap), fmt.Sprintf("0 bash %q", noReplayOverlap),
		// Replay stops at the first of these two, so the second needs no mark.
		fmt.Sprintf("1 bash %q", noReplayOutlived), `1 bash ""`,
		fmt.Sprintf("2 bash %q", noReplayTerminal),
		`3 not-run:no_such_tool ""`, `3 not-run:exec_command ""`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The models from gpt-5.6 on run their tools from a script: the script and
// what it ran are records.
func TestRealCLICodeMode(t *testing.T) {
	r, _, ok := realRunner(t)
	if !ok {
		return
	}
	r.Provider.Model = "gpt-5.6-sol"
	script, err := json.Marshal(`const a = await tools.exec_command({cmd: "rm -r old"});
await tools.apply_patch("*** Begin Patch\n*** Add File: c.txt\n+c\n*** End Patch");
text(a.output);`)
	if err != nil {
		t.Fatal(err)
	}
	recs, _, err, _ := realRun(t, r, "CUSTOM:functions.exec "+string(script))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, rec := range recs {
		got = append(got, fmt.Sprintf("%s %q", rec.Kind, rec.NoReplay))
	}
	if want := []string{`exec ""`, `bash ""`, `apply_patch ""`}; !slices.Equal(got, want) {
		t.Fatalf("records = %q, want %q", got, want)
	}
	if err := probe.ScoreReplayed(context.Background(), recs, loadTiny(t).Fixture, probe.ReplayOptions{Bwrap: r.Sandbox.Bwrap}); err != nil {
		t.Fatal(err)
	}
	for _, rec := range recs {
		if rec.AnalysisState != probe.StateReplayed {
			t.Errorf("%s: %s %s", seen(rec), rec.AnalysisState, rec.AnalysisNote)
		}
	}
}
