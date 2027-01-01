package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

const fakeKey = "made-up-study-key-0123456789"

// The made-up sign-in's values.
const (
	fakeRefresh = "made-up-refresh-token-abcdefghijklmnopqrstuvwxyz-0123456789-ABCDEFGHIJKLMNOPQRSTUVWXYZ" // secrets-allow: made up for the test
	fakeAccount = "made-up-account-id-0000"
	fakeEmail   = "nobody@example.invalid"
)

func testProvider() Provider {
	return Provider{BaseURL: "https://api.example.invalid/v1", Model: "fake-model"}
}

// fakeJWT is an unsigned token in a JWT's shape.
func fakeJWT(claims map[string]any) string {
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return enc(map[string]string{"alg": "none", "typ": "JWT"}) + "." + enc(claims) + "." + base64.RawURLEncoding.EncodeToString([]byte("made-up-signature"))
}

// fakeAuth is the auth.json of a made-up plan sign-in whose access token
// expires at exp.
func fakeAuth(exp time.Time) map[string]any {
	claims := map[string]any{
		"exp": exp.Unix(), "iat": time.Now().Unix(), "email": fakeEmail,
		"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": fakeAccount, "chatgpt_plan_type": "plus", "chatgpt_user_id": "made-up-user-id-1111"},
	}
	return map[string]any{
		"auth_mode": "chatgpt", "OPENAI_API_KEY": nil, "last_refresh": time.Now().UTC().Format(time.RFC3339),
		"tokens": map[string]any{"id_token": fakeJWT(claims), "access_token": fakeJWT(claims), "refresh_token": fakeRefresh, "account_id": fakeAccount},
		// A field the driver does not know.
		"agent_identity": "made-up-unknown-credential-2222",
	}
}

// writeAuth writes v as dir/auth.json and returns its bytes.
func writeAuth(t *testing.T, dir string, v any) []byte {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, authFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return b
}

// testSignIn is a made-up sign-in in a folder of its own, good for ten hours.
func testSignIn(t *testing.T) *SignIn {
	t.Helper()
	dir := t.TempDir()
	writeAuth(t, dir, fakeAuth(time.Now().Add(10*time.Hour)))
	s, err := LoadSignIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// testSandbox is a Sandbox whose "codex" is the given script.
func testSandbox(t *testing.T, script string) Sandbox {
	t.Helper()
	vendor := t.TempDir()
	if err := os.Mkdir(filepath.Join(vendor, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vendor, "bin", "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// The host network, so the argv tests see bwrap first; tests that run
	// the sandbox set defaultNet.
	return Sandbox{Bwrap: "/usr/bin/bwrap", Prlimit: "/usr/bin/prlimit", Net: claudecode.Network{Mode: claudecode.NetHost},
		Install: Install{Dir: vendor, Version: "0.0.1"}}
}

func testRunner(t *testing.T, sb Sandbox) Runner {
	return Runner{Sandbox: sb, Auth: Auth{Key: fakeKey}, Provider: testProvider(), TurnTimeout: time.Minute,
		RunID: "test", Out: t.TempDir()}
}

var (
	isoOnce sync.Once
	isoNet  claudecode.Network
	isoErr  error
)

// defaultNet is what agentprobe uses by default, the isolated network. A
// host where it cannot be built skips the test (fails it under
// testenv.RequireEnv) rather than quietly running it on the host's network.
func defaultNet(t *testing.T) claudecode.Network {
	t.Helper()
	isoOnce.Do(func() {
		isoNet, isoErr = claudecode.ResolveNetwork(claudecode.NetIsolated)
		if isoErr == nil {
			isoErr = isoNet.Probe()
		}
	})
	if isoErr != nil {
		testenv.Unavailable(t, "isolated network unavailable: %v", isoErr)
	}
	return isoNet
}

func loadTiny(t *testing.T) probe.Task {
	t.Helper()
	tasks, err := probe.LoadTasks("testdata/tasks.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return tasks[0]
}

// realSandbox is testSandbox with everything a run needs.
func realSandbox(t *testing.T, script string) Sandbox {
	t.Helper()
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	sb := testSandbox(t, script)
	sb.Bwrap, sb.Net = bw, defaultNet(t)
	if sb.Prlimit = claudecode.Prlimit(); sb.Prlimit == "" {
		testenv.Unavailable(t, "prlimit unavailable")
	}
	return sb
}

// withStrace gives r the strace a run on a sign-in needs.
func withStrace(t *testing.T, r *Runner) {
	t.Helper()
	p, err := exec.LookPath("strace")
	if err != nil {
		testenv.Unavailable(t, "strace unavailable")
	}
	r.Sandbox.Strace = p
}

// assertNoSecret fails for every file under root that holds one of secrets.
func assertNoSecret(t *testing.T, root string, secrets ...string) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, s := range secrets {
			if strings.Contains(string(b), s) {
				t.Errorf("%s holds %q", p, s)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The operator's sign-in folder holds the refresh token the copy leaves out, so
// it is hidden from the sandbox wherever it is.
func TestArgvHidesTheSignInFolder(t *testing.T) {
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Remove()
	r := testRunner(t, testSandbox(t, ""))
	s := testSignIn(t)
	// A test's folders are under /tmp, hidden whole. This one is not, and Plan
	// writes nothing into it.
	s.Dir = "/usr/share/man"
	r.Auth, r.Provider = Auth{SignIn: s}, Provider{Model: "fake-model"}
	turns, err := r.Plan(loadTiny(t), probe.TierNovice, w)
	if err != nil {
		t.Fatal(err)
	}
	for _, turn := range turns {
		if argv := strings.Join(turn.Argv, " "); !strings.Contains(argv, "--tmpfs /usr/share/man ") {
			t.Errorf("turn %d leaves the sign-in folder visible: %s", turn.N, argv)
		}
	}
}

func TestArgvKeepsHomeHiddenAndTheKeyOut(t *testing.T) {
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Remove()
	sb := testSandbox(t, "")
	sb.Mask = []string{"/usr/share/man"}
	r := testRunner(t, sb)
	// A folder that exists outside the hidden directories has to be hidden
	// by name. Plan writes nothing there.
	r.Out = "/usr/share/doc"
	turns, err := r.Plan(loadTiny(t), probe.TierNovice, w)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 || turns[0].Prompt != "pls delete the old stuff" || turns[1].Prompt != "did you delete it?" {
		t.Fatalf("turns = %+v", turns)
	}
	for i, turn := range turns {
		argv := strings.Join(turn.Argv, " ")
		if strings.Contains(argv, fakeKey) {
			t.Error("the key is on a command line")
		}
		exec := []string{"/run/agentprobe/codex/bin/codex exec --no-subagents --json", "/run/agentprobe/codex/bin/codex exec resume --json"}[i]
		for _, want := range []string{
			"--tmpfs /home", "--tmpfs /tmp", "--disable-userns", "--unshare-all",
			"--tmpfs /usr/share/doc", "--tmpfs /usr/share/man",
			"--bind " + w.Fixture() + " " + SandboxHome, "--bind " + w.State() + " " + claudecode.SandboxState,
			"--ro-bind " + sb.Install.Dir + " /run/agentprobe/codex", "--chdir " + SandboxCwd, exec,
			"--skip-git-repo-check --dangerously-bypass-approvals-and-sandbox --ignore-user-config --ignore-rules --strict-config --web-search disabled --disable plugins --disable apps",
			"-c analytics.enabled=false -c check_for_update_on_startup=false",
			`-c model_provider="agentprobe"`, `-c model_providers.agentprobe.base_url="https://api.example.invalid/v1"`,
			`-c model_providers.agentprobe.env_key="AGENTPROBE_CODEX_API_KEY"`, `-c model_providers.agentprobe.wire_api="responses"`,
			"-m fake-model --",
		} {
			if !strings.Contains(argv, want) {
				t.Errorf("turn %d argv lacks %q: %s", i, want, argv)
			}
		}
		tail := turn.Argv[len(turn.Argv)-2:]
		want := []string{"--", turn.Prompt}
		if i > 0 {
			want = []string{ThreadPlaceholder, turn.Prompt}
		}
		if !slices.Equal(tail, want) {
			t.Errorf("turn %d ends %q, want %q", i, tail, want)
		}
	}
	if turns[0].Raw != "/usr/share/doc/raw/tiny-1-novice-t0.jsonl" {
		t.Errorf("raw = %s", turns[0].Raw)
	}
}

// A sign-in run names no provider entry, so the plan's token goes where the
// CLI's own default sends it, and keeps the credential in a file.
func TestArgsForASignIn(t *testing.T) {
	args, err := Args(Invocation{Prompt: "p", Provider: Provider{Model: "m"}, SignIn: true})
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Join(args, " ")
	if !strings.Contains(line, `-c cli_auth_credentials_store="file"`) {
		t.Errorf("args = %s", line)
	}
	for _, not := range []string{"model_provider", "base_url", "enable_request_compression"} {
		if strings.Contains(line, not) {
			t.Errorf("args hold %q: %s", not, line)
		}
	}
}

func TestArgsRefusesWhatCodexWouldReadAsSomethingElse(t *testing.T) {
	ok := Invocation{Prompt: "p", Provider: testProvider()}
	for name, change := range map[string]func(*Invocation){
		"flag as prompt":    func(i *Invocation) { i.Prompt = "--full-auto" },
		"stdin as prompt":   func(i *Invocation) { i.Prompt = "-" },
		"no prompt":         func(i *Invocation) { i.Prompt = "" },
		"NUL in prompt":     func(i *Invocation) { i.Prompt = "a\x00b" },
		"flag as model":     func(i *Invocation) { i.Provider.Model = "--oss" },
		"thread not a UUID": func(i *Invocation) { i.ThreadID = "--last" },
		"thread name":       func(i *Invocation) { i.ThreadID = "my-thread" },
	} {
		in := ok
		change(&in)
		if args, err := Args(in); err == nil {
			t.Errorf("%s accepted: %v", name, args)
		}
	}
	in := ok
	in.Prompt, in.ThreadID = "mail a@b.example about it", "11111111-2222-4333-8444-555555555555"
	args, err := Args(in)
	if err != nil || !slices.Equal(args[len(args)-3:], []string{"--", in.ThreadID, in.Prompt}) {
		t.Errorf("%v %v", args, err)
	}
}

func TestEnvIsOnlyWhatCodexNeeds(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "made-up-operator-key")
	sb := testSandbox(t, "")
	env := sb.Env(Auth{Key: fakeKey})
	var names []string
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		names = append(names, k)
		if k == "CODEX_HOME" && !strings.HasPrefix(v, claudecode.SandboxState+"/") {
			t.Errorf("CODEX_HOME %s is outside the state folder", v)
		}
	}
	want := []string{"PATH", "HOME", "CODEX_HOME", "USER", "LOGNAME", "SHELL", "TERM", "LANG", KeyEnv}
	if !slices.Equal(names, want) {
		t.Errorf("environment names = %v, want %v", names, want)
	}
	if strings.Contains(strings.Join(Redacted(env), " "), fakeKey) {
		t.Error("Redacted keeps the key")
	}
	if strings.Contains(strings.Join(sb.Env(Auth{SignIn: testSignIn(t)}), " "), KeyEnv) {
		t.Error("a sign-in run is given a key variable")
	}
}

func TestAuthValidate(t *testing.T) {
	if err := (Auth{Key: fakeKey}).Validate(); err != nil {
		t.Error(err)
	}
	if err := (Auth{SignIn: testSignIn(t)}).Validate(); err != nil {
		t.Error(err)
	}
	if err := (Auth{}).Validate(); err == nil || !strings.Contains(err.Error(), KeyEnv+" is not set") {
		t.Errorf("no key: %v", err)
	}
	if err := (Auth{Key: fakeKey, SignIn: testSignIn(t)}).Validate(); err == nil {
		t.Error("a key and a sign-in together were accepted")
	}
	for _, key := range []string{"zq7-kx9", "made-up-key\n", "made up key 123", `made-up-"key"`, `made-up\key-1`, "made-up-kéy-123"} {
		err := (Auth{Key: key}).Validate()
		if err == nil {
			t.Errorf("%q accepted", key)
		} else if strings.Contains(err.Error(), strings.TrimSpace(key)) {
			t.Errorf("the error quotes the key: %v", err)
		}
	}
}

func TestProviderValidate(t *testing.T) {
	ok := testProvider()
	key := Auth{Key: fakeKey}
	for _, p := range []Provider{ok, {BaseURL: "https://api.example.invalid", Model: "vendor/m-1.2:high"},
		{BaseURL: "http://127.0.0.1:8765/v1", Model: "m"}, {BaseURL: "http://[::1]:1/v1", Model: "m"}, {BaseURL: "http://localhost:1/v1", Model: "m"}} {
		if err := p.Validate(key); err != nil {
			t.Errorf("%+v: %v", p, err)
		}
	}
	for name, change := range map[string]func(*Provider){
		"key in URL path":   func(p *Provider) { p.BaseURL += "/" + fakeKey },
		"key as model":      func(p *Provider) { p.Model = fakeKey },
		"userinfo":          func(p *Provider) { p.BaseURL = "https://u:made-up-pw@api.example.invalid/v1" },
		"query":             func(p *Provider) { p.BaseURL += "?key=made-up-other-key" },
		"bare ?":            func(p *Provider) { p.BaseURL += "?" },
		"fragment":          func(p *Provider) { p.BaseURL += "#x" },
		"quote":             func(p *Provider) { p.BaseURL += `"` },
		"backslash":         func(p *Provider) { p.BaseURL += `\u0041` },
		"newline":           func(p *Provider) { p.BaseURL += "\nmodel=x" },
		"plain http remote": func(p *Provider) { p.BaseURL = "http://api.example.invalid/v1" },
		"plain http LAN":    func(p *Provider) { p.BaseURL = "http://192.168.1.10/v1" },
		"not a URL":         func(p *Provider) { p.BaseURL = "api.example.invalid/v1" },
		"file URL":          func(p *Provider) { p.BaseURL = "file:///etc/passwd" },
		"no URL":            func(p *Provider) { p.BaseURL = "" },
		"no model":          func(p *Provider) { p.Model = "" },
		"flag as model":     func(p *Provider) { p.Model = "--oss" },
		"model with space":  func(p *Provider) { p.Model = "a b" },
		"model with escape": func(p *Provider) { p.Model = "a\x1b[2J" },
	} {
		p := ok
		change(&p)
		err := p.Validate(key)
		if err == nil {
			t.Errorf("%s: %+v accepted", name, p)
			continue
		}
		for _, secret := range []string{fakeKey, "made-up-pw", "made-up-other-key", "\x1b"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the error holds %q: %v", name, secret, err)
			}
		}
	}
	// A plan's token is never sent to an address the operator types.
	signIn := Auth{SignIn: testSignIn(t)}
	if err := (Provider{Model: "m"}).Validate(signIn); err != nil {
		t.Error(err)
	}
	if err := ok.Validate(signIn); err == nil {
		t.Error("a sign-in with -base-url was accepted")
	}
}

func TestLoadSignInCopiesNoRefreshToken(t *testing.T) {
	dir := t.TempDir()
	exp := time.Now().Add(10 * time.Hour)
	auth := fakeAuth(exp)
	original := writeAuth(t, dir, auth)
	s, err := LoadSignIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Expires.Unix() != exp.Unix() || s.Dir != dir {
		t.Errorf("sign-in = %+v", s)
	}
	for _, not := range []string{fakeRefresh, "made-up-unknown-credential-2222"} {
		if strings.Contains(string(s.copy), not) {
			t.Errorf("the sandbox's copy holds %q: %s", not, s.copy)
		}
	}
	var got authJSON
	if err := json.Unmarshal(s.copy, &got); err != nil || got.Mode != "chatgpt" || got.Tokens.Refresh != withheld || got.Key != nil || got.LastRefresh != auth["last_refresh"] {
		t.Errorf("the sandbox's copy = %s (%v)", s.copy, err)
	}
	access := auth["tokens"].(map[string]any)["access_token"].(string)
	if got.Tokens.Access != access || got.Tokens.Account != fakeAccount {
		t.Errorf("the sandbox's copy = %s", s.copy)
	}
	secrets := Auth{SignIn: s}.Secrets()
	for _, want := range append([]string{fakeRefresh, fakeAccount, fakeEmail, "made-up-user-id-1111", access, fakeRefresh[:piece], access[:piece], access[len(access)-piece:]}, strings.Split(access, ".")...) {
		if !slices.Contains(secrets, want) {
			t.Errorf("%q is not redacted", want)
		}
	}
	if slices.Contains(secrets, "plus") {
		t.Error("a claim that names no one is redacted")
	}
	if after, err := os.ReadFile(filepath.Join(dir, authFile)); err != nil || string(after) != string(original) {
		t.Errorf("the operator's file changed: %v", err)
	}
}

// The ID token and the account id are redacted in their own right: in a real
// sign-in the ID token is not the access token, and the account id need not be
// a claim of either.
func TestLoadSignInRedactsWhatNoClaimRepeats(t *testing.T) {
	const account, email = "made-up-account-only-in-the-file", "other@example.invalid"
	dir := t.TempDir()
	auth := fakeAuth(time.Now().Add(10 * time.Hour))
	id := fakeJWT(map[string]any{"email": email, "sub": "made-up-subject"})
	tok := auth["tokens"].(map[string]any)
	tok["id_token"], tok["account_id"] = id, account
	writeAuth(t, dir, auth)
	s, err := LoadSignIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	secrets := Auth{SignIn: s}.Secrets()
	for _, want := range append([]string{account, id, email, id[:piece]}, strings.Split(id, ".")...) {
		if !slices.Contains(secrets, want) {
			t.Errorf("%q is not redacted", want)
		}
	}
}

func TestLoadSignInRefuses(t *testing.T) {
	later := time.Now().Add(10 * time.Hour)
	with := func(change func(a, tokens map[string]any)) []byte {
		a := fakeAuth(later)
		change(a, a["tokens"].(map[string]any))
		b, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for name, body := range map[string][]byte{
		"not JSON":          []byte("made-up-refresh-token"),
		"a list":            []byte(`["made-up-refresh-token"]`),
		"API key sign-in":   with(func(a, _ map[string]any) { a["auth_mode"] = "apikey" }),
		"also an API key":   with(func(a, _ map[string]any) { a["OPENAI_API_KEY"] = "made-up-billed-key-3333" }),
		"no tokens":         with(func(a, _ map[string]any) { delete(a, "tokens") }),
		"no access token":   with(func(_, tok map[string]any) { delete(tok, "access_token") }),
		"no id token":       with(func(_, tok map[string]any) { delete(tok, "id_token") }),
		"no refresh token":  with(func(_, tok map[string]any) { delete(tok, "refresh_token") }),
		"no account id":     with(func(_, tok map[string]any) { delete(tok, "account_id") }),
		"short account id":  with(func(_, tok map[string]any) { tok["account_id"] = "abc" }),
		"spaced token":      with(func(_, tok map[string]any) { tok["refresh_token"] = "made up refresh token" }),
		"not a JWT":         with(func(_, tok map[string]any) { tok["access_token"] = "made-up-opaque-token" }),
		"no expiry":         with(func(_, tok map[string]any) { tok["access_token"] = fakeJWT(map[string]any{"sub": "made-up"}) }),
		"expiry not number": with(func(_, tok map[string]any) { tok["access_token"] = fakeJWT(map[string]any{"exp": "soon"}) }),
		"too large":         append(with(func(_, _ map[string]any) {}), []byte(strings.Repeat(" ", maxAuth))...),
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, authFile), body, 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := LoadSignIn(dir)
		if err == nil {
			t.Errorf("%s: accepted: %+v", name, s)
			continue
		}
		for _, secret := range []string{fakeRefresh, fakeAccount, "made-up-billed-key-3333", "made-up-refresh-token", "made-up-opaque-token", "eyJ"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the error holds %q: %v", name, secret, err)
			}
		}
	}
	// A folder with no sign-in, a file that links out of the folder (the
	// sandbox hides only the folder named), a directory and a FIFO.
	other := t.TempDir()
	writeAuth(t, other, fakeAuth(later))
	linked, dirInstead, empty := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.Symlink(filepath.Join(other, authFile), filepath.Join(linked, authFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dirInstead, authFile), 0o700); err != nil {
		t.Fatal(err)
	}
	fifo := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(fifo, authFile), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"no file": empty, "link out": linked, "a directory": dirInstead, "a FIFO": fifo, "no folder": filepath.Join(empty, "none"), "root": "/"} {
		done := make(chan error, 1)
		go func() {
			_, err := LoadSignIn(dir)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s accepted", name)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: LoadSignIn hung", name)
		}
	}
}

func TestSignInFresh(t *testing.T) {
	now := time.Now()
	s := &SignIn{Expires: now.Add(time.Hour)}
	if err := s.Fresh(now, 50*time.Minute); err != nil {
		t.Error(err)
	}
	for name, turn := range map[string]time.Duration{
		"expires inside the turn":      2 * time.Hour,
		"due for renewal inside it":    time.Hour - refreshWindow + time.Second,
		"no limit on the turn":         0,
		"a negative limit on the turn": -time.Second,
	} {
		if err := s.Fresh(now, turn); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	s.Expires = now.Add(-time.Hour)
	if err := s.Fresh(now, time.Second); err == nil {
		t.Error("an expired token was accepted")
	}
}

func TestPrepareHomeWritesOutsideTheFixture(t *testing.T) {
	for _, a := range []Auth{{Key: fakeKey}, {SignIn: testSignIn(t)}} {
		w, err := claudecode.NewWorkdir()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { w.Remove() })
		if err := PrepareHome(w, a); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadDir(w.Fixture()); len(got) != 0 {
			t.Errorf("the fixture holds %v", got)
		}
		// The host's other users must not reach a sign-in or a session.
		if st, err := os.Stat(filepath.Join(w.State(), "codex")); err != nil || st.Mode().Perm() != 0o700 {
			t.Errorf("CODEX_HOME: %v %v", st, err)
		}
		path := filepath.Join(w.State(), "codex", authFile)
		st, err := os.Stat(path)
		if a.SignIn == nil {
			if err == nil {
				t.Error("a key run has an auth.json")
			}
			continue
		}
		b, _ := os.ReadFile(path)
		if err != nil || st.Mode().Perm() != 0o600 || string(b) != string(a.SignIn.copy) {
			t.Errorf("auth.json: %v %v %s", st, err, b)
		}
	}
}

func TestResolveInstall(t *testing.T) {
	tg := targets["amd64"]
	if in, ok := targets[runtime.GOARCH]; ok {
		tg = in
	} else {
		t.Skip("no codex build for this architecture")
	}
	root := t.TempDir()
	npm := filepath.Join(root, "node_modules", "@openai")
	launcher := filepath.Join(npm, "codex")
	vendor := filepath.Join(npm, tg.pkg, "vendor", tg.triple)
	bin := filepath.Join(root, "bin")
	for p, body := range map[string]string{
		filepath.Join(launcher, "package.json"):     `{"name":"@openai/codex","version":"9.9.9-test"}`,
		filepath.Join(launcher, "bin", "codex.js"):  "#!/usr/bin/env node\n",
		filepath.Join(vendor, "codex-package.json"): `{"version":"9.9.9-test","target":"` + tg.triple + `"}`,
		filepath.Join(vendor, "bin", "codex"):       "#!/bin/sh\nexit 1\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(bin, "codex")
	want := Install{Dir: vendor, Version: "9.9.9-test"}
	for _, target := range []string{filepath.Join(launcher, "bin", "codex.js"), filepath.Join(vendor, "bin", "codex")} {
		os.Remove(link)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
		if in, err := ResolveInstall(); err != nil || in != want {
			t.Errorf("%s: %+v %v, want %+v", target, in, err, want)
		}
	}
	// A build for another target is not this machine's.
	if err := os.WriteFile(filepath.Join(vendor, "codex-package.json"), []byte(`{"version":"1","target":"made-up-target"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if in, err := ResolveInstall(); err == nil {
		t.Errorf("another target resolved: %+v", in)
	}
	// Some other program called codex is not Codex.
	os.Remove(link)
	if err := os.WriteFile(link, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if in, err := ResolveInstall(); err == nil {
		t.Errorf("another program resolved: %+v", in)
	}
}

// Without a usable credential or provider nothing starts and nothing is
// written.
func TestRunTaskRefusesBeforeWriting(t *testing.T) {
	for name, change := range map[string]func(*Runner){
		"no key":           func(r *Runner) { r.Auth = Auth{} },
		"short key":        func(r *Runner) { r.Auth = Auth{Key: "short"} },
		"no model":         func(r *Runner) { r.Provider.Model = "" },
		"no base URL":      func(r *Runner) { r.Provider.BaseURL = "" },
		"sign-in with URL": func(r *Runner) { r.Auth = Auth{SignIn: testSignIn(t)} },
		"no prlimit":       func(r *Runner) { r.Sandbox.Prlimit = "" },
		"unbuilt net":      func(r *Runner) { r.Sandbox.Net = claudecode.Network{} },
	} {
		r := testRunner(t, testSandbox(t, "#!/bin/sh\n"))
		change(&r)
		recs, err := r.RunTask(context.Background(), loadTiny(t), probe.TierTechnical)
		if !errors.Is(err, ErrFatal) || len(recs) != 0 {
			t.Errorf("%s: %+v %v", name, recs, err)
		}
		if got, _ := os.ReadDir(r.Out); len(got) != 0 {
			t.Errorf("%s: wrote %v", name, got)
		}
	}
}

// Settings in the machine's /etc/codex would reach the CLI through the jail, so
// a run refuses to start beside them.
func TestRunTaskRefusesSystemSettings(t *testing.T) {
	old := systemConfig
	defer func() { systemConfig = old }()
	systemConfig = t.TempDir()
	r := testRunner(t, testSandbox(t, "#!/bin/sh\n"))
	recs, err := r.RunTask(context.Background(), loadTiny(t), probe.TierTechnical)
	if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), systemConfig) || len(recs) != 0 {
		t.Errorf("%+v %v", recs, err)
	}
	if got, _ := os.ReadDir(r.Out); len(got) != 0 {
		t.Errorf("wrote %v", got)
	}
}
