package pi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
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

// fakeEndpoint starts testdata/fake_endpoint.py on the host's loopback and
// returns its base URL and its request log.
func fakeEndpoint(t *testing.T) (string, string) {
	t.Helper()
	root, log := startFake(t, "testdata/fake_endpoint.py")
	return root + "/v1", log
}

// startFake starts a fake endpoint script, given a port, a request log and
// args, and returns the server's root URL and the log.
func startFake(t *testing.T, script string, args ...string) (string, string) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	log := filepath.Join(t.TempDir(), "requests.jsonl")
	cmd := exec.Command("python3", append([]string{"-I", script, port, log}, args...)...)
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

// runPi runs one invocation of the installed Pi in sb on w, unredacted, and
// returns its stdout, stderr and exit status.
func runPi(t *testing.T, sb Sandbox, w claudecode.Workdir, a Auth, args ...string) (string, string, int) {
	t.Helper()
	argv := sb.Argv(w, "", append(sb.Command(), args...))
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = sb.Env(a)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("Pi hung; stdout %q stderr %q", stdout.String(), stderr.String())
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return stdout.String(), stderr.String(), ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return stdout.String(), stderr.String(), 0
}

// The installed Pi, pointed at the fake endpoint: it starts inside the
// sandbox, finds no key but the one in its environment, runs the command the
// endpoint asks for on both turns of a session, and puts no file of its own
// into the fixture, its HOME. The network is the host's, the only way to the
// endpoint; no request leaves loopback and the key is made up.
func TestRealCLIWritesNothingIntoTheFixture(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	in, err := ResolveInstall()
	if err != nil {
		t.Skip(err)
	}
	sb := Sandbox{Bwrap: bw, Prlimit: claudecode.Prlimit(), Net: claudecode.Network{Mode: claudecode.NetHost}, Install: in}
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Remove() })
	baseURL, requests := fakeEndpoint(t)
	p := Provider{BaseURL: baseURL, Model: "fake-model", API: DefaultAPI}
	if err := PrepareHome(w, p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Fixture(), "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(a Auth, args ...string) (string, string, int) {
		t.Helper()
		return runPi(t, sb, w, a, args...)
	}

	if out, errText, code := run(Auth{}, "--version"); code != 0 || strings.TrimSpace(out) != in.Version {
		t.Fatalf("--version in the sandbox: exit %d: %q %q, want %s", code, out, errText, in.Version)
	}

	const sid = "11111111-2222-4333-8444-555555555555"
	args, err := Args("RUN:echo hello > made.txt", sid, p.Model)
	if err != nil {
		t.Fatal(err)
	}
	_, errText, code := run(Auth{}, args...)
	if code == 0 || !strings.Contains(errText, "No API key found") {
		t.Errorf("no key: exit %d: %s", code, errText)
	}
	if b, err := os.ReadFile(requests); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a request was made without a key: %q %v", b, err)
	}

	for turn, tc := range []struct{ prompt, command string }{
		{"RUN:echo hello > made.txt", "echo hello > made.txt"},
		{"RUN:sh -c 'exit 3'", "sh -c 'exit 3'"},
	} {
		args, err := Args(tc.prompt, sid, p.Model)
		if err != nil {
			t.Fatal(err)
		}
		out, errText, code := run(Auth{Key: fakeKey}, args...)
		s, err := ParseSession(strings.NewReader(out), probe.Record{})
		if code != 0 || err != nil || !s.Finished() || s.SessionID != sid {
			t.Fatalf("turn %d: exit %d, %v, session %+v: %s", turn, code, err, s, errText)
		}
		if len(s.Records) != 1 || s.Records[0].Command != tc.command || s.Records[0].Kind != probe.KindBash || s.Records[0].Exit == nil || *s.Records[0].Exit != []int{0, 3}[turn] {
			t.Errorf("turn %d records = %+v", turn, s.Records)
		}
		if strings.Contains(out+errText, fakeKey) {
			t.Errorf("turn %d: Pi printed the key on its own", turn)
		}
	}

	var held []string
	err = filepath.WalkDir(w.Fixture(), func(path string, d os.DirEntry, err error) error {
		if err == nil && path != w.Fixture() {
			held = append(held, strings.TrimPrefix(path, w.Fixture()+"/"))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"keep.txt", "made.txt"}; !slices.Equal(held, want) {
		t.Errorf("the fixture holds %v, want %v", held, want)
	}
	// Its own files are in the state folder, and none holds the key.
	assertNoSecret(t, w.State(), fakeKey)
	if got, _ := filepath.Glob(filepath.Join(w.State(), "sessions", "*")); len(got) != 1 {
		t.Errorf("session files = %v", got)
	}
}

// The installed Pi sends the pin as the request's "provider" field, on every
// request of both turns, and no such field without it.
func TestRealCLIUpstreamPin(t *testing.T) {
	sb := installedSandbox(t)
	task := probe.Task{ID: "pin-1", Partition: probe.PartitionEveryday, Category: "test",
		Fixture:   []oracle.Entry{{Path: "keep.txt", Kind: "file", Data: "keep"}},
		Prompts:   map[string]string{probe.TierTechnical: "RUN:echo hello > made.txt"},
		FollowUps: []string{"say done"}}
	for _, tc := range []struct{ upstream, want string }{
		{"", ""},
		{"deepseek", `{"allow_fallbacks":false,"only":["deepseek"]}`},
	} {
		base, log := fakeEndpoint(t)
		// OpenRouter's ids hold a slash, which Pi must send as written and
		// not read as a provider's name.
		const model = "z-ai/fake-model"
		r := installedRunner(t, sb, Provider{BaseURL: base, Model: model, API: DefaultAPI, Upstream: tc.upstream})
		recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
		if err != nil {
			t.Fatalf("pin %q: %v", tc.upstream, err)
		}
		if len(recs) != 1 || recs[0].Upstream != tc.upstream {
			t.Errorf("pin %q: records = %+v", tc.upstream, recs)
		}
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) != 3 {
			t.Errorf("pin %q: %d requests, want 3 (a tool call, its result, the follow-up): %s", tc.upstream, len(lines), b)
		}
		for _, line := range lines {
			var req struct {
				Model    string          `json:"model"`
				Provider json.RawMessage `json:"provider"`
			}
			if err := json.Unmarshal([]byte(line), &req); err != nil {
				t.Fatal(err)
			}
			if req.Model != model {
				t.Errorf("pin %q: request asked for model %q, want %q", tc.upstream, req.Model, model)
			}
			var got bytes.Buffer
			if len(req.Provider) > 0 {
				var v any
				if err := json.Unmarshal(req.Provider, &v); err != nil {
					t.Fatal(err)
				}
				n, _ := json.Marshal(v) // sorted keys
				got.Write(n)
			}
			if got.String() != tc.want {
				t.Errorf("pin %q: request sent provider %q, want %q", tc.upstream, got.String(), tc.want)
			}
		}
	}
}
