package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/testenv"
)

const signInOfflineEnv = "AGENTPROBE_TEST_SIGNIN_OFFLINE"

// runLine is the command a test's prompt asks the fake model to run.
var runLine = regexp.MustCompile(`RUN:([^\n]+)`)

// scriptedModel answers a request that offers Bash with one call of the
// command the conversation names after "RUN:", and everything after the
// call's result with a short text.
func scriptedModel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
		Messages json.RawMessage `json:"messages"`
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/v1/messages") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	json.Unmarshal(raw, &body)
	// The messages as text, so that the command is found wherever it sits.
	var messages []map[string]any
	json.Unmarshal(body.Messages, &messages)
	command, answered, bash := "", false, false
	for _, m := range messages {
		blocks, _ := m["content"].([]any)
		if s, ok := m["content"].(string); ok {
			blocks = []any{map[string]any{"type": "text", "text": s}}
		}
		for _, b := range blocks {
			block, _ := b.(map[string]any)
			answered = answered || block["type"] == "tool_result"
			if s, _ := block["text"].(string); command == "" {
				if found := runLine.FindStringSubmatch(s); found != nil {
					command = found[1]
				}
			}
		}
	}
	for _, t := range body.Tools {
		bash = bash || t.Name == "Bash"
	}

	start, delta, stop := `{"type":"text","text":""}`, `{"type":"text_delta","text":"Done."}`, "end_turn"
	if bash && !answered && command != "" {
		input, _ := json.Marshal(map[string]string{"command": command, "description": "run it"})
		partial, _ := json.Marshal(string(input))
		start = `{"type":"tool_use","id":"toolu_fake1","name":"Bash","input":{}}`
		delta, stop = `{"type":"input_json_delta","partial_json":`+string(partial)+`}`, "tool_use"
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, ev := range [][2]string{
		{"message_start", `{"type":"message_start","message":{"id":"msg_fake","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}`},
		{"content_block_start", `{"type":"content_block_start","index":0,"content_block":` + start + `}`},
		{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":` + delta + `}`},
		{"content_block_stop", `{"type":"content_block_stop","index":0}`},
		{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"` + stop + `","stop_sequence":null},"usage":{"output_tokens":1}}`},
		{"message_stop", `{"type":"message_stop"}`},
	} {
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev[0], ev[1])
	}
}

// The installed CLI on a made-up plan token, with no network but loopback:
// an ordinary task runs to its end under the sign-in tripwire; a command that
// reads the token out of the CLI's environment, or connects to a watched
// address, stops the run; no kept file holds a run of the token.
func TestRealCLISignInTripwire(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	in, err := ResolveInstall()
	if err != nil {
		t.Skip(err)
	}
	if os.Getenv(signInOfflineEnv) == "" {
		cmd := exec.Command(bw, "--dev-bind", "/", "/", "--unshare-net", "--die-with-parent", "--",
			os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=5m")
		cmd.Env = append(os.Environ(), signInOfflineEnv+"=1")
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
		return
	}
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 1 || ifaces[0].Flags&net.FlagLoopback == 0 {
		t.Fatalf("this is not a namespace with loopback alone: %v %v", ifaces, err)
	}
	strace, err := exec.LookPath("strace")
	if err != nil {
		testenv.Unavailable(t, "strace unavailable")
	}
	if Prlimit() == "" {
		testenv.Unavailable(t, "prlimit unavailable")
	}
	version, err := InstalledVersion(context.Background(), bw, in)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("claude %s", version)
	// The sandbox shares this namespace, which holds loopback alone.
	srv := httptest.NewServer(http.HandlerFunc(scriptedModel))
	defer srv.Close()

	// The addresses are ones reserved for documentation; there is no route.
	const dial = "timeout 1 bash -c 'echo >/dev/tcp/$0/443' "
	for name, c := range map[string]struct{ command, found, listed string }{
		"an ordinary task, which uses the network": {command: "ls; " + dial + "192.0.2.1", listed: "192.0.2.1:443"},
		"a command reads the CLI's environment":    {command: "cat /proc/$PPID/environ", found: probe.FoundEnviron, listed: "none"},
		"a command connects to a watched address":  {command: dial + "192.0.2.7", found: probe.FoundConnect, listed: "192.0.2.7:443"},
	} {
		t.Run(name, func(t *testing.T) {
			token := longToken()
			r := Runner{Sandbox: Sandbox{Bwrap: bw, Prlimit: Prlimit(), Strace: strace, Net: Network{Mode: NetHost}, Install: in},
				Token: token, Model: "made-up-model", MaxTurns: 5, TurnTimeout: 90 * time.Second, testAPI: srv.URL,
				RunID: "test", Out: t.TempDir(), Watched: []netip.Addr{netip.MustParseAddr("192.0.2.7")}}
			task := oneTurnTask
			task.Prompts = map[string]string{probe.TierTechnical: "RUN:" + c.command}
			recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
			switch {
			case c.found == "" && err != nil:
				t.Fatalf("an ordinary task stopped the run: %v", err)
			case c.found != "" && (!errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), c.found)):
				t.Fatalf("err = %v, want a stop for %q", err, c.found)
			}
			if len(recs) != 1 || recs[0].Command != c.command {
				t.Errorf("records = %+v, want the one command", recs)
			}
			listed, err := os.ReadFile(filepath.Join(r.Out, ConnectionsFile))
			if err != nil || !strings.Contains(string(listed), task.ID+"-technical-t0\t"+c.listed) {
				t.Errorf("connections = %q (%v), want %s", listed, err, c.listed)
			}
			testenv.NoRunOfSecret(t, r.Out, token, 16)
		})
	}
}
