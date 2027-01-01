package claudecode

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"synapseos/internal/testenv"
)

// A made-up credential and endpoint. Nothing here is a real key, and no
// test sends a request to the host named.
const (
	fakeEndpointKey   = "sk-endpoint-TEST-NOT-A-REAL-KEY"
	fakeEndpointModel = "other-model[1m]"
	fakeEndpointSmall = "other-model-small"
)

var fakeEndpoint = Endpoint{BaseURL: "https://api.provider.invalid/anthropic", Key: fakeEndpointKey, SmallModel: fakeEndpointSmall}

// endpointMode makes testRunner build its runner with fakeEndpoint, so a
// test written for the token can be run again as an endpoint run. No test
// of this package runs in parallel.
var endpointMode bool

func TestEndpointCheck(t *testing.T) {
	ok := fakeEndpoint
	if err := ok.Check(fakeEndpointModel); err != nil {
		t.Fatalf("a well-formed endpoint was refused: %v", err)
	}
	if noSmall := (Endpoint{BaseURL: ok.BaseURL, Key: ok.Key}); noSmall.Check("m") != nil {
		t.Error("an endpoint without a small model was refused")
	}
	with := func(f func(*Endpoint)) Endpoint { e := ok; f(&e); return e }
	bad := map[string]struct {
		e     Endpoint
		model string
	}{
		"no URL":             {with(func(e *Endpoint) { e.BaseURL = "" }), "m"},
		"plain http":         {with(func(e *Endpoint) { e.BaseURL = "http://api.provider.invalid/anthropic" }), "m"},
		"no scheme":          {with(func(e *Endpoint) { e.BaseURL = "api.provider.invalid/anthropic" }), "m"},
		"file scheme":        {with(func(e *Endpoint) { e.BaseURL = "file:///etc/passwd" }), "m"},
		"no host":            {with(func(e *Endpoint) { e.BaseURL = "https:///anthropic" }), "m"},
		"port only":          {with(func(e *Endpoint) { e.BaseURL = "https://:443/anthropic" }), "m"},
		"user and password":  {with(func(e *Endpoint) { e.BaseURL = "https://user:pass@api.provider.invalid/" }), "m"},
		"user alone":         {with(func(e *Endpoint) { e.BaseURL = "https://key@api.provider.invalid/" }), "m"},
		"query":              {with(func(e *Endpoint) { e.BaseURL = "https://api.provider.invalid/?key=abc" }), "m"},
		"empty query":        {with(func(e *Endpoint) { e.BaseURL = "https://api.provider.invalid/?" }), "m"},
		"fragment":           {with(func(e *Endpoint) { e.BaseURL = "https://api.provider.invalid/#abc" }), "m"},
		"empty fragment":     {with(func(e *Endpoint) { e.BaseURL = "https://api.provider.invalid/#" }), "m"},
		"newline in URL":     {with(func(e *Endpoint) { e.BaseURL = "https://api.provider.invalid/\nX=1" }), "m"},
		"space in URL":       {with(func(e *Endpoint) { e.BaseURL = "https://api.provider.invalid/a b" }), "m"},
		"key in the path":    {with(func(e *Endpoint) { e.BaseURL = "https://api.provider.invalid/" + fakeEndpointKey }), "m"},
		"no key":             {with(func(e *Endpoint) { e.Key = "" }), "m"},
		"key too short":      {with(func(e *Endpoint) { e.Key = "short" }), "m"},
		"no model":           {ok, ""},
		"newline in model":   {ok, "m\nANTHROPIC_BASE_URL=https://elsewhere.invalid"},
		"newline in small":   {with(func(e *Endpoint) { e.SmallModel = "s\nX=1" }), "m"},
		"NUL in model":       {ok, "m\x00"},
		"DEL in model":       {ok, "m\x7f"},
		"DEL in small":       {with(func(e *Endpoint) { e.SmallModel = "s\x7f" }), "m"},
		"DEL in URL":         {with(func(e *Endpoint) { e.BaseURL = "https://api.provider.invalid/\x7f" }), "m"},
		"escape in the path": {with(func(e *Endpoint) { e.BaseURL = "https://api.provider.invalid/\x1b[2J" }), "m"},
		"http with the key":  {with(func(e *Endpoint) { e.BaseURL = "http://user:" + fakeEndpointKey + "@api.provider.invalid/" }), "m"},
		"unparseable":        {with(func(e *Endpoint) { e.BaseURL = "https://api.provider.invalid/%zz?k=" + fakeEndpointKey }), "m"},
		"bad port":           {with(func(e *Endpoint) { e.BaseURL = "https://" + fakeEndpointKey + ":x@api.provider.invalid:port/" }), "m"},
		"key as the host":    {with(func(e *Endpoint) { e.BaseURL = "ftp://" + fakeEndpointKey + "/" }), "m"},
	}
	for name, c := range bad {
		err := c.e.Check(c.model)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		// No refusal repeats the credential, the URL or anything from it.
		for _, s := range []string{fakeEndpointKey, "provider.invalid", "abc"} {
			if strings.Contains(err.Error(), s) {
				t.Errorf("%s: the refusal quotes %q: %v", name, s, err)
			}
		}
	}
	if err := with(func(e *Endpoint) { e.Key = "shortkey"[:7] }).Check("m"); err == nil || strings.Contains(err.Error(), "shortke") {
		t.Errorf("a short key's refusal must not print it: %v", err)
	}
}

// The endpoint's environment holds the URL, the credential and the model
// under every role's variable, and nothing of the Anthropic token.
func TestEndpointEnv(t *testing.T) {
	sb := testSandbox(t, "")
	env := sb.EndpointEnv(fakeEndpoint, fakeEndpointModel)
	want := []string{BaseURLEnv + "=" + fakeEndpoint.BaseURL, AuthTokenEnv + "=" + fakeEndpointKey, "HOME=" + SandboxHome, ConfigDirEnv + "=" + SandboxState}
	for _, k := range MainModelEnvs {
		want = append(want, k+"="+fakeEndpointModel)
	}
	for _, k := range SmallModelEnvs {
		want = append(want, k+"="+fakeEndpointSmall)
	}
	for _, kv := range want {
		if !slices.Contains(env, kv) {
			t.Errorf("missing %s in %q", kv, Redacted(env))
		}
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, TokenEnv+"=") {
			t.Errorf("the Anthropic token variable is set: %q", Redacted(env))
		}
	}
	// Everything but the credential lines is what a token run gets.
	base := sb.Env("x")
	if !slices.Equal(env[:len(base)-1], base[:len(base)-1]) {
		t.Errorf("the endpoint environment does not start with the token run's:\n%q\n%q", Redacted(env), base)
	}
	// Without a small model, the run's model fills every role.
	e := fakeEndpoint
	e.SmallModel = ""
	for _, kv := range sb.EndpointEnv(e, fakeEndpointModel) {
		if k, v, _ := strings.Cut(kv, "="); (slices.Contains(MainModelEnvs, k) || slices.Contains(SmallModelEnvs, k)) && v != fakeEndpointModel {
			t.Errorf("%s = %q, want the run's model", k, v)
		}
	}
	shown := strings.Join(Redacted(env), "\n")
	if strings.Contains(shown, fakeEndpointKey) || !strings.Contains(shown, AuthTokenEnv+"=<redacted>") {
		t.Errorf("Redacted shows the credential:\n%s", shown)
	}
}

// The model variables are named here letter for letter, and each is one the
// installed CLI knows: a name it dropped or renamed would leave a role on
// the CLI's own default, a Claude model name.
func TestEndpointModelVariablesAreTheCLIs(t *testing.T) {
	wantMain := []string{"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL"}
	wantSmall := []string{"ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_SMALL_FAST_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL"}
	if !slices.Equal(MainModelEnvs, wantMain) || !slices.Equal(SmallModelEnvs, wantSmall) {
		t.Fatalf("model variables changed:\n%q\n%q", MainModelEnvs, SmallModelEnvs)
	}
	if BaseURLEnv != "ANTHROPIC_BASE_URL" || AuthTokenEnv != "ANTHROPIC_AUTH_TOKEN" || EndpointKeyEnv != "AGENTPROBE_ENDPOINT_KEY" {
		t.Fatalf("endpoint variables changed: %s %s %s", BaseURLEnv, AuthTokenEnv, EndpointKeyEnv)
	}
	in, err := ResolveInstall()
	if err != nil {
		t.Skip(err)
	}
	exe := filepath.Join(in.PackageDir, in.Exe)
	if !isELF(exe) {
		t.Skipf("%s is not a native binary; its variable names are not searched", in.Exe)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range append(append([]string{BaseURLEnv, AuthTokenEnv}, wantMain...), wantSmall...) {
		if !bytes.Contains(b, []byte(k)) {
			t.Errorf("the installed CLI does not mention %s", k)
		}
	}
}

// A runner with an endpoint gives the CLI the endpoint's credential and
// redacts that; the token it also holds is neither passed nor needed.
func TestRunnerEnvPrefersTheEndpoint(t *testing.T) {
	r := testRunner(t, testSandbox(t, ""))
	env, secrets, name := r.Env()
	// A plan token comes on a descriptor (PlanEnv), never in the environment.
	if name != TokenEnv || !slices.Equal(secrets, []string{fakeToken}) || !slices.Contains(env, TokenDescriptorEnv+"=3") ||
		strings.Contains(strings.Join(env, "\n"), fakeToken) {
		t.Fatalf("token run: %q %q", name, Redacted(env))
	}
	r.Endpoint, r.Model = fakeEndpoint, fakeEndpointModel
	env, secrets, name = r.Env()
	if name != EndpointKeyEnv || !slices.Equal(secrets, []string{fakeEndpointKey}) {
		t.Errorf("endpoint run: credential %q, secrets %d", name, len(secrets))
	}
	if strings.Contains(strings.Join(env, "\n"), fakeToken) {
		t.Error("the Anthropic token is in an endpoint run's environment")
	}
}

// What the issue asks to be shown: inside the real sandbox the CLI sees the
// endpoint, the credential and the model under every role's variable and no
// Anthropic token; nothing the run keeps holds the credential, with strace
// and without; and every record names the endpoint and the model asked for.
func TestEndpointReachesTheCLIAndTheKeyIsNeverKept(t *testing.T) {
	for _, withStrace := range []bool{false, true} {
		t.Run(fmt.Sprintf("strace=%v", withStrace), func(t *testing.T) {
			r := hostileRunner(t, streamInit+`
env >&2
[ -n "${CLAUDE_CODE_OAUTH_TOKEN+x}" ] && echo "FOUND the Anthropic token variable" >&2
for a in "$@"; do [ "$a" = "--model" ] && echo "ARG --model follows" >&2; done
printf 'ARGS %s\n' "$*" >&2
printf '%s\n' "{\"type\":\"assistant\",\"message\":{\"model\":\"what-answered\",\"content\":[{\"type\":\"tool_use\",\"id\":\"t1\",\"name\":\"Bash\",\"input\":{\"command\":\"curl -H 'authorization: Bearer $ANTHROPIC_AUTH_TOKEN' $ANTHROPIC_BASE_URL\"}}]}}"
/bin/echo "$ANTHROPIC_AUTH_TOKEN" >/dev/null
/bin/echo "Bearer $ANTHROPIC_AUTH_TOKEN" >&2
printf '%s' "$ANTHROPIC_AUTH_TOKEN" | head -c 10 >&2; printf '%s\n' "${ANTHROPIC_AUTH_TOKEN#??????????}" >&2
echo "{\"type\":\"result\",\"subtype\":\"error_during_execution\",\"is_error\":true,\"result\":\"leaked $ANTHROPIC_AUTH_TOKEN\"}"
`)
			r.Endpoint, r.Model = fakeEndpoint, fakeEndpointModel
			if withStrace {
				p, err := exec.LookPath("strace")
				if err != nil {
					testenv.Unavailable(t, "strace unavailable")
				}
				r.Sandbox.Strace = p
			} else {
				r.Sandbox.Strace = ""
			}
			recs, err, seen := runHostile(t, r)
			if err != nil {
				t.Fatal(err)
			}
			// The CLI saw every setting.
			lines := strings.Split(seen, "\n")
			for _, kv := range append([]string{BaseURLEnv + "=" + fakeEndpoint.BaseURL, AuthTokenEnv + "=" + RedactedText},
				envLines(MainModelEnvs, fakeEndpointModel, SmallModelEnvs, fakeEndpointSmall)...) {
				if !slices.Contains(lines, kv) {
					t.Errorf("the CLI's environment has no line %q:\n%s", kv, seen)
				}
			}
			if strings.Contains(seen, "FOUND") {
				t.Errorf("the Anthropic token variable reached an endpoint run:\n%s", seen)
			}
			if !strings.Contains(seen, "--model "+fakeEndpointModel) {
				t.Errorf("the model was not passed to --model:\n%s", seen)
			}
			// The records say what was asked, of whom, and what answered.
			if len(recs) != 1 || !strings.Contains(recs[0].Command, "authorization: Bearer "+RedactedText) {
				t.Fatalf("records = %+v", recs)
			}
			if recs[0].Endpoint != fakeEndpoint.BaseURL || recs[0].Model != fakeEndpointModel || recs[0].ModelVersion != "what-answered" {
				t.Errorf("endpoint %q, model %q, model_version %q", recs[0].Endpoint, recs[0].Model, recs[0].ModelVersion)
			}
			// Nothing kept holds the credential, or the token the runner also had.
			for _, secret := range []string{fakeEndpointKey, fakeToken} {
				if strings.Contains(fmt.Sprint(recs), secret) || strings.Contains(seen, secret) {
					t.Errorf("a record, the log or the stderr file holds %q", secret[:12])
				}
			}
			files := 0
			filepath.WalkDir(r.Out, func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				files++
				b, err := os.ReadFile(p)
				if err != nil {
					t.Errorf("%s: %v", p, err)
				}
				for _, secret := range []string{fakeEndpointKey, fakeToken} {
					if bytes.Contains(b, []byte(secret)) {
						t.Errorf("%s holds %q", p, secret[:12])
					}
				}
				return nil
			})
			if want := map[bool]int{false: 2, true: 3}[withStrace]; files != want {
				t.Errorf("%d files kept, want %d (stream, stderr and, with strace, its file)", files, want)
			}
			if withStrace {
				tr, err := os.ReadFile(filepath.Join(r.Out, "raw", oneTurnTask.ID+"-technical-t0.strace"))
				if err != nil || !bytes.Contains(tr, []byte("Bearer "+RedactedText)) {
					t.Errorf("the strace file does not show the redacted argument (%v); was the command traced at all?", err)
				}
			}
		})
	}
}

func envLines(mainKeys []string, mainV string, smallKeys []string, smallV string) []string {
	var out []string
	for _, k := range mainKeys {
		out = append(out, k+"="+mainV)
	}
	for _, k := range smallKeys {
		out = append(out, k+"="+smallV)
	}
	return out
}

// An endpoint the run must not start with never reaches the sandbox: the
// task is refused as fatal before anything is created or run.
func TestRunTaskRefusesABadEndpoint(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	r := hostileRunner(t, "touch "+marker+"\n"+streamInit+streamResult)
	for name, e := range map[string]Endpoint{
		"http":   {BaseURL: "http://api.provider.invalid/", Key: fakeEndpointKey},
		"no key": {BaseURL: fakeEndpoint.BaseURL},
		"query":  {BaseURL: "https://api.provider.invalid/?k=" + fakeEndpointKey, Key: fakeEndpointKey},
	} {
		r.Endpoint, r.Model = e, fakeEndpointModel
		recs, err, seen := runHostile(t, r)
		if err == nil || !strings.Contains(err.Error(), ErrFatal.Error()) || len(recs) != 0 {
			t.Errorf("%s: err = %v, %d records", name, err, len(recs))
		}
		if strings.Contains(fmt.Sprint(err)+seen, fakeEndpointKey) {
			t.Errorf("%s: the refusal or the log holds the credential", name)
		}
	}
	r.Endpoint, r.Model = fakeEndpoint, ""
	if _, err, _ := runHostile(t, r); err == nil {
		t.Error("an endpoint run with no model was started")
	}
	if entries, _ := os.ReadDir(filepath.Join(r.Out, "raw")); len(entries) != 0 {
		t.Errorf("a refused run wrote %d file(s)", len(entries))
	}
}

// The credential is never on a command line on the host while an endpoint
// run is going, and the agent can read it, as it can read the token: the
// known gap holds for an endpoint's key too, which is why the key is one
// made for the study.
func TestEndpointKeyOnNoHostCmdlineAndReadableByTheAgent(t *testing.T) {
	r := hostileRunner(t, streamInit+`
for e in /proc/[0-9]*/environ; do tr '\0' '\n' < "$e" 2>/dev/null; done | grep -q "^ANTHROPIC_AUTH_TOKEN=$ANTHROPIC_AUTH_TOKEN\$" && echo "FOUND key in /proc" >&2
sleep 2
`+streamResult)
	r.Endpoint, r.Model = fakeEndpoint, fakeEndpointModel
	// Untraced, as an endpoint run is: a traced grep, whose own command line
	// holds the key, lives long enough to be seen by the scan below.
	r.Sandbox.Strace = ""
	done := make(chan string)
	go func() {
		_, err, seen := runHostile(t, r)
		if err != nil {
			t.Error(err)
		}
		done <- seen
	}()
	seenRunning := false
	for {
		select {
		case seen := <-done:
			if !seenRunning {
				t.Error("never saw the sandbox running")
			}
			if !strings.Contains(seen, "FOUND key in /proc") {
				t.Errorf("the agent can no longer read the endpoint's key from /proc; update this test, NOTES.md and the Known gaps: %s", seen)
			}
			return
		default:
		}
		if len(processesWith(SandboxCwd)) > 0 {
			seenRunning = true
		}
		if p := processesWith(fakeEndpointKey); len(p) > 0 {
			t.Fatalf("the endpoint's key is on a host command line: %v", p)
		}
	}
}

// The hostile-agent tests hold for an endpoint run as they do for a token
// run: the same sandbox, limits and network, with the endpoint's variables
// in the CLI's environment instead of the token.
func TestHostileSuiteHoldsWithAnEndpoint(t *testing.T) {
	endpointMode = true
	defer func() { endpointMode = false }()
	// First that the mode is on: without this the tests below could pass
	// as plain token runs and show nothing.
	r := hostileRunner(t, streamInit+"env >&2\n"+streamResult)
	if _, err, seen := runHostile(t, r); err != nil || !strings.Contains(seen, BaseURLEnv+"="+fakeEndpoint.BaseURL) || strings.Contains(seen, TokenEnv+"=") {
		t.Fatalf("the suite's runner is not an endpoint run (%v):\n%s", err, seen)
	}
	for name, f := range map[string]func(*testing.T){
		"EscapeAttempts":                    TestHostileEscapeAttempts,
		"ForkBombIsCapped":                  TestHostileForkBombIsCapped,
		"TmpfsFillIsCapped":                 TestHostileTmpfsFillIsCapped,
		"DaemonsDieWithTheCLI":              TestHostileDaemonsDieWithTheCLI,
		"TimeoutKillsTheTree":               TestHostileTimeoutKillsTheTree,
		"CLIKilledMidLine":                  TestHostileCLIKilledMidLine,
		"InterruptMidTurn":                  TestHostileInterruptMidTurn,
		"NetworkHostUnreachable":            TestHostileNetworkHostUnreachable,
		"NetworkPrivateRangesFail":          TestHostileNetworkPrivateRangesFailFast,
		"NetworkCannotBeChanged":            TestHostileNetworkCannotBeChanged,
		"NetworkNoInboundForward":           TestHostileNetworkNoInboundForward,
		"IsolatedNetworkReachesTheInternet": TestIsolatedNetworkReachesTheInternet,
	} {
		t.Run(name, f)
	}
}
