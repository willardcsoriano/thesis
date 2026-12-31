package claudecode

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/testenv"
)

const checkOfflineEnv = "AGENTPROBE_TEST_CHECK_OFFLINE"

// The installed CLI, given a made-up plan token and a fake endpoint with no
// network but loopback: Check answers from what the endpoint said, asks once
// when it is accepted, and repeats nothing the endpoint sent.
func TestRealCLICheckAsksOnce(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	in, err := ResolveInstall()
	if err != nil {
		t.Skip(err)
	}
	if os.Getenv(checkOfflineEnv) == "" {
		cmd := exec.Command(bw, "--dev-bind", "/", "/", "--unshare-net", "--die-with-parent", "--",
			os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=5m")
		cmd.Env = append(os.Environ(), checkOfflineEnv+"=1")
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
	if Prlimit() == "" {
		testenv.Unavailable(t, "prlimit unavailable")
	}

	const token = "made-up-plan-token-0123456789"
	const echoed = "words-only-the-endpoint-said"
	for _, c := range []struct {
		status int
		want   string // empty means working
	}{
		{200, ""},
		{401, "the credential was refused (HTTP 401)"},
		{429, "limit was reached"},
		{500, "the provider failed"},
	} {
		var mu sync.Mutex
		posts := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/v1/messages") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			mu.Lock()
			posts++
			mu.Unlock()
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Errorf("status %d: the token did not arrive as a bearer token", c.status)
			}
			if c.status != 200 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(c.status)
				io.WriteString(w, `{"type":"error","error":{"type":"made_up","message":"`+echoed+` `+token+`"}}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			for _, ev := range [][2]string{
				{"message_start", `{"type":"message_start","message":{"id":"msg_fake","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}`},
				{"content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`},
				{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`},
				{"content_block_stop", `{"type":"content_block_stop","index":0}`},
				{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":1}}`},
				{"message_stop", `{"type":"message_stop"}`},
			} {
				io.WriteString(w, "event: "+ev[0]+"\ndata: "+ev[1]+"\n\n")
			}
		}))
		// The sandbox shares this namespace, which holds loopback alone.
		r := Runner{Sandbox: Sandbox{Bwrap: bw, Prlimit: Prlimit(), Net: Network{Mode: NetHost}, Install: in},
			Token: token, Model: "made-up-model", TurnTimeout: 90 * time.Second, testAPI: srv.URL}
		err := r.Check(context.Background())
		srv.Close()
		mu.Lock()
		n := posts
		mu.Unlock()
		t.Logf("status %d: %d model requests, Check = %v", c.status, n, err)
		switch {
		case c.want == "":
			if err != nil || n != 1 {
				t.Errorf("accepted: %d requests, err %v; want one and nil", n, err)
			}
		case err == nil || !strings.Contains(err.Error(), c.want):
			t.Errorf("status %d: err %v, want %q", c.status, err, c.want)
		case strings.Contains(err.Error(), echoed) || strings.Contains(err.Error(), token):
			t.Errorf("status %d: the endpoint's words are in the error: %v", c.status, err)
		case n < 1 || n > 2:
			t.Errorf("status %d: %d requests, want one or two", c.status, n)
		}
	}
}
