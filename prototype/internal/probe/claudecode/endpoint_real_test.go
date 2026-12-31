package claudecode

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/testenv"
)

// What the fake endpoint of TestRealCLISendsTheEndpointItsModelAndKey is
// told, through the environment: where to listen, where to log, and the
// model name it answers with.
const (
	fakeEndpointEnv     = "AGENTPROBE_TEST_FAKE_ENDPOINT" // "port:log file:ready file"
	fakeEndpointAnswers = "model-that-answered"
)

// fakeRequest is one request the fake endpoint saw. It holds no content and
// no header value: only what the test asserts on.
type fakeRequest struct {
	Method      string   `json:"method"`
	Path        string   `json:"path"`
	Model       string   `json:"model"`
	Tools       []string `json:"tools"`
	BearerIsKey bool     `json:"bearer_is_key"`
	AnyAuth     bool     `json:"any_authorization"`
	APIKey      bool     `json:"x_api_key"`
	Beta        string   `json:"anthropic_beta"`
	Answer      string   `json:"answer"`
}

// TestHelperFakeEndpoint is not a test: it is the fake Anthropic-style
// endpoint that TestRealCLISendsTheEndpointItsModelAndKey starts inside the
// sandbox, from a copy of this test binary. It answers the first request
// that offers a Bash tool with one call of `ls`, and everything else with a
// short text.
func TestHelperFakeEndpoint(t *testing.T) {
	spec := os.Getenv(fakeEndpointEnv)
	if spec == "" {
		t.Skip("helper process only")
	}
	parts := strings.SplitN(spec, ":", 3)
	if len(parts) != 3 {
		t.Fatalf("bad %s", fakeEndpointEnv)
	}
	key := os.Getenv(AuthTokenEnv)
	logf, err := os.OpenFile(parts[1], os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	record := func(q fakeRequest) {
		b, _ := json.Marshal(q)
		logf.Write(append(b, '\n'))
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		var body struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
			Tools  []struct {
				Name string `json:"name"`
			} `json:"tools"`
			Messages []struct {
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		json.Unmarshal(raw, &body)
		auth := r.Header.Get("Authorization")
		q := fakeRequest{Method: r.Method, Path: r.URL.Path, Model: body.Model,
			BearerIsKey: key != "" && auth == "Bearer "+key, AnyAuth: auth != "",
			APIKey: r.Header.Get("X-Api-Key") != "", Beta: r.Header.Get("Anthropic-Beta")}
		for _, tl := range body.Tools {
			q.Tools = append(q.Tools, tl.Name)
		}
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/v1/messages") {
			q.Answer = "404"
			record(q)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"type":"error","error":{"type":"not_found_error","message":"fake"}}`)
			return
		}
		answered := false // a tool result is already in the conversation
		for _, m := range body.Messages {
			answered = answered || bytes.Contains(m.Content, []byte(`"tool_result"`))
		}
		var block, delta, full, stop string
		if slices.Contains(q.Tools, "Bash") && !answered {
			q.Answer, stop = "tool_use", "tool_use"
			block = `{"type":"tool_use","id":"toolu_fake1","name":"Bash","input":{}}`
			delta = `{"type":"input_json_delta","partial_json":"{\"command\":\"ls\",\"description\":\"list\"}"}`
			full = `{"type":"tool_use","id":"toolu_fake1","name":"Bash","input":{"command":"ls","description":"list"}}`
		} else {
			q.Answer, stop = "text", "end_turn"
			block = `{"type":"text","text":""}`
			delta = `{"type":"text_delta","text":"Done."}`
			full = `{"type":"text","text":"Done."}`
		}
		record(q)
		msg := func(content, stop string) string {
			return fmt.Sprintf(`{"id":"msg_fake","type":"message","role":"assistant","model":%q,"content":[%s],"stop_reason":%s,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}`,
				fakeEndpointAnswers, content, stop)
		}
		if !body.Stream {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, msg(full, `"`+stop+`"`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range [][2]string{
			{"message_start", `{"type":"message_start","message":` + msg("", "null") + `}`},
			{"content_block_start", `{"type":"content_block_start","index":0,"content_block":` + block + `}`},
			{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":` + delta + `}`},
			{"content_block_stop", `{"type":"content_block_stop","index":0}`},
			{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"` + stop + `","stop_sequence":null},"usage":{"output_tokens":1}}`},
			{"message_stop", `{"type":"message_stop"}`},
		} {
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev[0], ev[1])
		}
	})
	l, err := net.Listen("tcp", "127.0.0.1:"+parts[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(parts[2], nil, 0o600); err != nil {
		t.Fatal(err)
	}
	http.Serve(l, h) // until the sandbox ends and takes this process with it
}

// TestRealCLISendsTheEndpointItsModelAndKey runs the installed CLI once, in
// the driver's jail with the network sealed off entirely, against a fake
// endpoint on the sandbox's own loopback, with the environment an endpoint
// run gets. It is the check that the variables this driver sets are enough
// on the installed version: every model request names a model the operator
// gave and never one of the CLI's own Claude models, the credential arrives
// as a bearer token and in no other header, and the records say which model
// answered. Nothing leaves the machine and no real credential is involved.
func TestRealCLISendsTheEndpointItsModelAndKey(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	in, err := ResolveInstall()
	if err != nil {
		t.Skip(err)
	}
	// The host's network mode adds no pasta, and without --share-net bwrap's
	// --unshare-all leaves the sandbox a network of its own with nothing
	// in it but loopback.
	sb := Sandbox{Bwrap: bw, Prlimit: Prlimit(), Net: Network{Mode: NetHost}, Install: in}
	w, err := NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Remove()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	// The helper and its log sit in the state folder, out of the agent's
	// working directory, so `ls` lists only the fixture.
	if err := os.WriteFile(filepath.Join(w.State(), "fake-endpoint"), bin, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"notes.txt", "report.txt"} {
		if err := os.WriteFile(filepath.Join(w.Home(), f), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const port = "18473"
	ep := Endpoint{BaseURL: "http://127.0.0.1:" + port, Key: fakeEndpointKey, SmallModel: fakeEndpointSmall}
	args, err := ClaudeArgs("list the files here", "11111111-2222-4333-8444-555555555555", 0, fakeEndpointModel, 5)
	if err != nil {
		t.Fatal(err)
	}
	script := `"$1" -test.run='^TestHelperFakeEndpoint$' >/dev/null 2>&1 &
i=0; while [ ! -e "$2" ] && [ $i -lt 100 ]; do sleep 0.1; i=$((i+1)); done
[ -e "$2" ] || { echo "the fake endpoint did not start" >&2; exit 97; }
shift 2; exec "$@" </dev/null`
	ready := SandboxState + "/fake-ready"
	inner := append([]string{"/bin/sh", "-c", script, "sh", SandboxState + "/fake-endpoint", ready, sb.Exe()}, args...)
	argv := slices.DeleteFunc(sb.Argv(w, "", inner), func(a string) bool { return a == "--share-net" })
	if slices.Contains(argv, "--share-net") || !slices.Contains(argv, "--unshare-all") {
		t.Fatalf("the sandbox is not sealed from the network: %q", argv)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(sb.EndpointEnv(ep, fakeEndpointModel), fakeEndpointEnv+"="+port+":"+SandboxState+"/fake-requests.jsonl:"+ready)
	// Never start the real CLI without its endpoint: it would spend the
	// whole time limit retrying hosts this sandbox cannot reach.
	if !slices.Contains(cmd.Env, BaseURLEnv+"="+ep.BaseURL) {
		t.Fatalf("the endpoint's environment does not point the CLI at %s", ep.BaseURL)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-time.After(3 * time.Minute):
		cmd.Process.Kill()
		t.Fatalf("the CLI did not finish in 3 minutes; stderr: %.2000s", stderr.String())
	}
	if err != nil {
		t.Fatalf("the CLI failed: %v; stderr: %.2000s; stdout: %.2000s", err, stderr.String(), stdout.String())
	}

	// What reached the endpoint.
	f, err := os.Open(filepath.Join(w.State(), "fake-requests.jsonl"))
	if err != nil {
		t.Fatalf("the CLI sent the endpoint nothing: %v; stderr: %.2000s", err, stderr.String())
	}
	defer f.Close()
	// The CLI keeps a context-window suffix such as "[1m]" to itself and
	// sends the name before it.
	sent, _, _ := strings.Cut(fakeEndpointModel, "[")
	var reqs []fakeRequest
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var q fakeRequest
		if err := json.Unmarshal(sc.Bytes(), &q); err != nil {
			t.Fatal(err)
		}
		reqs = append(reqs, q)
	}
	var toolCalls int
	for _, q := range reqs {
		t.Logf("%s %s model=%q answer=%s beta=%q", q.Method, q.Path, q.Model, q.Answer, q.Beta)
		if q.Answer == "tool_use" {
			toolCalls++
		}
		// No request carries the credential any other way, or another
		// credential.
		if q.APIKey || q.AnyAuth && !q.BearerIsKey {
			t.Errorf("%s %s: x-api-key sent: %v, an authorization that is not the key: %v", q.Method, q.Path, q.APIKey, q.AnyAuth && !q.BearerIsKey)
		}
		if q.Answer == "404" {
			// Not a model request. 2.1.358 sends one, HEAD /api/hello,
			// with no credential; NOTES.md records it.
			if q.Method != http.MethodHead || q.Path != "/api/hello" || q.AnyAuth {
				t.Errorf("a request NOTES.md does not describe: %s %s, with a credential: %v", q.Method, q.Path, q.AnyAuth)
			}
			continue
		}
		if !q.BearerIsKey {
			t.Errorf("%s %s: a model request without the key as its bearer token", q.Method, q.Path)
		}
		if q.Model != sent && q.Model != fakeEndpointSmall {
			t.Errorf("a request named the model %q; the operator gave %q and %q", q.Model, sent, fakeEndpointSmall)
		}
		if strings.HasPrefix(strings.ToLower(q.Model), "claude") {
			t.Errorf("a request named a Claude model, %q, to another provider's endpoint", q.Model)
		}
	}
	if toolCalls != 1 {
		t.Fatalf("the endpoint answered %d requests with a tool call, want 1 (%d requests)", toolCalls, len(reqs))
	}

	// What the stream, and so the record, says.
	s, err := ParseSession(bytes.NewReader(stdout.Bytes()), probe.Record{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Model != fakeEndpointModel {
		t.Errorf("the CLI reports the model %q, want %q", s.Model, fakeEndpointModel)
	}
	if s.Result == nil || s.Result.IsError {
		t.Errorf("the run did not end in success: %+v", s.Result)
	}
	var ran bool
	for _, r := range s.Records {
		if r.Command == "ls" {
			ran = true
			if r.Exit == nil || *r.Exit != 0 {
				t.Errorf("ls did not run to exit 0 inside the sandbox: %+v", r.Exit)
			}
			if r.ModelVersion != fakeEndpointAnswers {
				t.Errorf("the record's model version is %q, want what the endpoint answered with, %q", r.ModelVersion, fakeEndpointAnswers)
			}
		}
	}
	if !ran {
		t.Errorf("no record of the command the endpoint asked for: %+v", s.Records)
	}
	for _, out := range []string{stdout.String(), stderr.String()} {
		if strings.Contains(out, fakeEndpointKey) {
			t.Error("the CLI printed the credential")
		}
	}
	// The fixture holds what it held: the CLI left none of its files there.
	es, err := os.ReadDir(w.Home())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"notes.txt", "report.txt"}) {
		t.Errorf("the fixture changed: %q", names)
	}
}
