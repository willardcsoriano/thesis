package codex

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// TestedVersion is the Codex CLI release every fact in this package was
// checked on (NOTES.md). Another version runs, with a warning.
const TestedVersion = "0.180.0"

// KeyEnv is the operator's variable holding the provider key in key mode. The
// CLI reads it from its own environment under the same name (the provider
// entry's env_key), so the key is in no argument and no file.
const KeyEnv = "AGENTPROBE_CODEX_API_KEY"

// SandboxHome is HOME inside the sandbox and holds the task's fixture, and the
// CLI starts there (claudecode.SandboxHome). CODEX_HOME, with everything the
// CLI writes of its own (sessions, databases, shell snapshots, a sign-in),
// is in the state folder, outside HOME.
const (
	SandboxHome = claudecode.SandboxHome
	SandboxCwd  = claudecode.SandboxHome
	codexHome   = claudecode.SandboxState + "/codex"
)

// The host's copy of the CLI's vendor folder, mounted read-only: the native
// binary with its helpers and its own ripgrep. The npm launcher is a node
// script that only starts this binary, so no node is needed inside.
const (
	toolRoot    = "/run/agentprobe"
	toolDir     = toolRoot + "/codex"
	sandboxUser = "agent"
)

// providerID names the one provider entry the driver defines in key mode.
const providerID = "agentprobe"

// NPMPackage is the Codex CLI's npm package.
const NPMPackage = "@openai/codex"

const authFile = "auth.json"

// withheld replaces the sign-in's refresh token in the sandbox's copy.
const withheld = "agentprobe-withheld"

// refreshWindow is how close to its expiry an access token may be before the
// CLI asks for a new one. The sandbox cannot get one (withheld), so a turn
// starts only when the token outlives the turn's time limit by this much.
// Codex's source names five minutes (codex-rs/login/src/auth/manager.rs on
// its main branch, read 2026-12-31; not checked in the 0.180.0 binary).
const refreshWindow = 5 * time.Minute

// Install is where the host's Codex lives.
type Install struct {
	Dir     string // vendor/<target> folder, mounted read-only at toolDir
	Version string // from its codex-package.json
}

// targets maps GOARCH to the vendor folder's name and the npm platform
// package that ships it (bin/codex.js of @openai/codex).
var targets = map[string]struct{ triple, pkg string }{
	"amd64": {"x86_64-unknown-linux-musl", "codex-linux-x64"},
	"arm64": {"aarch64-unknown-linux-musl", "codex-linux-arm64"},
}

// ResolveInstall finds codex on PATH: the npm launcher, whose platform
// package holds the native binary, or a native binary already in its vendor
// folder.
func ResolveInstall() (Install, error) {
	p, err := exec.LookPath("codex")
	if err != nil {
		return Install{}, fmt.Errorf("codex is not on PATH: %w", err)
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return Install{}, err
	}
	t, ok := targets[runtime.GOARCH]
	if !ok {
		return Install{}, fmt.Errorf("no codex build for %s is known", runtime.GOARCH)
	}
	if filepath.Base(filepath.Dir(real)) == "bin" {
		if in, ok := vendorDir(filepath.Dir(filepath.Dir(real)), t.triple); ok {
			return in, nil
		}
	}
	for dir := filepath.Dir(real); ; {
		if npmName(dir) == NPMPackage {
			// Where node would find the platform package from the launcher's.
			for _, c := range []string{filepath.Join(dir, "node_modules", "@openai", t.pkg), filepath.Join(filepath.Dir(dir), t.pkg), dir} {
				if in, ok := vendorDir(filepath.Join(c, "vendor", t.triple), t.triple); ok {
					return in, nil
				}
			}
			return Install{}, fmt.Errorf("%s has no native binary for %s: install its optional dependency @openai/%s", dir, t.triple, t.pkg)
		}
		up := filepath.Dir(dir)
		if up == dir {
			return Install{}, fmt.Errorf("%s is neither a native codex in its vendor folder nor inside an %s package", real, NPMPackage)
		}
		dir = up
	}
}

func npmName(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return ""
	}
	return pkg.Name
}

func vendorDir(dir, triple string) (Install, bool) {
	b, err := os.ReadFile(filepath.Join(dir, "codex-package.json"))
	if err != nil {
		return Install{}, false
	}
	var meta struct {
		Version string `json:"version"`
		Target  string `json:"target"`
	}
	if json.Unmarshal(b, &meta) != nil || meta.Version == "" || meta.Target != triple {
		return Install{}, false
	}
	if fi, err := os.Stat(filepath.Join(dir, "bin", "codex")); err != nil || !fi.Mode().IsRegular() {
		return Install{}, false
	}
	return Install{Dir: dir, Version: meta.Version}, true
}

// Auth is the one credential a run has: the provider's API key, or a plan
// sign-in.
type Auth struct {
	Key    string
	SignIn *SignIn
}

// minKey is the shortest value claudecode's Redactor replaces.
const minKey = 8

// redactable refuses a value the run could not keep out of its files: none,
// one too short to be redacted, or one with a character that JSON or strace
// would write escaped. The error names what, never the value.
func redactable(what, v string) error {
	if v == "" {
		return fmt.Errorf("%s is not set", what)
	}
	if len(v) < minKey {
		return fmt.Errorf("%s is shorter than %d bytes, too short to redact", what, minKey)
	}
	if strings.IndexFunc(v, func(r rune) bool { return r <= ' ' || r > '~' || r == '"' || r == '\\' }) >= 0 {
		return fmt.Errorf("%s holds a space, quote, backslash or non-ASCII byte, which would defeat redaction (a pasted newline?)", what)
	}
	return nil
}

// Validate refuses a run with no credential, with both, or with one that
// could not be redacted.
func (a Auth) Validate() error {
	switch {
	case a.SignIn != nil && a.Key != "":
		return errors.New("both a provider key and a sign-in were given; a run has one")
	case a.SignIn != nil:
		return nil // LoadSignIn checked it
	}
	return redactable(KeyEnv, a.Key)
}

// Secrets are the values the run must never write to disk.
func (a Auth) Secrets() []string {
	if a.SignIn != nil {
		return a.SignIn.secrets
	}
	if a.Key == "" {
		return nil
	}
	return []string{a.Key}
}

// SignIn is a plan sign-in as a run gets it: the tokens of the operator's
// auth.json without the refresh token.
type SignIn struct {
	Dir     string    // the operator's folder, symlinks resolved; hidden from the sandbox
	Expires time.Time // the access token's own expiry claim
	copy    []byte    // what the sandbox's auth.json holds
	secrets []string
}

// Fresh refuses a sign-in whose access token would be due for renewal before
// a turn of the given length ends.
func (s *SignIn) Fresh(now time.Time, turn time.Duration) error {
	if left := s.Expires.Sub(now); turn <= 0 || left < turn+refreshWindow {
		return fmt.Errorf("the sign-in's access token expires %s, too soon for a turn of up to %s plus %s; the sandbox cannot renew it: run codex on this machine against that folder, or sign in again (NOTES.md, \"Signing in\")",
			s.Expires.UTC().Format(time.RFC3339), turn, refreshWindow)
	}
	return nil
}

// maxAuth is the largest auth.json read.
const maxAuth = 64 << 10

// LoadSignIn reads auth.json in the CODEX_HOME folder the operator signed in
// to. Nothing else in the folder is read. Errors never quote its contents.
func LoadSignIn(dir string) (*SignIn, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return nil, fmt.Errorf("the sign-in folder: %w", err)
	}
	if abs == "/" {
		return nil, errors.New("the sign-in folder cannot be /: it is hidden from the sandbox")
	}
	path := filepath.Join(abs, authFile)
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, fmt.Errorf("no sign-in in %s: %w", dir, err)
	}
	if filepath.Dir(real) != abs {
		return nil, fmt.Errorf("%s is a link out of the folder; name the folder that holds the file, so that it can be hidden from the sandbox", path)
	}
	fi, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxAuth {
		return nil, fmt.Errorf("%s is not a credential file of at most %d bytes", path, maxAuth)
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return nil, err
	}
	s, err := parseSignIn(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	s.Dir = abs
	return s, nil
}

type tokens struct {
	ID      string `json:"id_token"`
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Account string `json:"account_id"`
}

type authJSON struct {
	Mode        string  `json:"auth_mode"`
	Key         *string `json:"OPENAI_API_KEY"`
	Tokens      *tokens `json:"tokens"`
	LastRefresh string  `json:"last_refresh"`
}

// parseSignIn builds the sandbox's copy from the fields named here only: a
// field this driver does not know might hold another secret, so it does not
// enter the sandbox.
func parseSignIn(b []byte) (*SignIn, error) {
	var a authJSON
	if json.Unmarshal(b, &a) != nil {
		return nil, errors.New("not a JSON object")
	}
	if a.Mode != "chatgpt" {
		return nil, errors.New(`auth_mode is not "chatgpt": this is not a plan sign-in (a provider key goes in ` + KeyEnv + ")")
	}
	if a.Key != nil && *a.Key != "" {
		return nil, errors.New("the file also holds an API key, which is billed by use; sign in to a folder of its own")
	}
	if a.Tokens == nil {
		return nil, errors.New("no tokens")
	}
	t := *a.Tokens
	for _, f := range []struct{ name, v string }{{"access_token", t.Access}, {"id_token", t.ID}, {"refresh_token", t.Refresh}, {"account_id", t.Account}} {
		if err := redactable(f.name, f.v); err != nil {
			return nil, err
		}
	}
	claims, err := jwtClaims(t.Access)
	if err != nil {
		return nil, fmt.Errorf("access_token: %w", err)
	}
	exp, ok := claims["exp"].(float64)
	if !ok || exp <= 0 || exp > 1e11 {
		return nil, errors.New("access_token has no expiry claim, so the run could not tell whether it lasts")
	}
	real := t.Refresh
	t.Refresh = withheld
	a.Tokens, a.Key = &t, nil
	out, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	secrets := []string{real, t.Account}
	for _, tok := range []string{t.Access, t.ID} {
		secrets = append(secrets, tokenSecrets(tok)...)
	}
	// The refresh token can be cut by the same truncations.
	secrets = append(secrets, pieces(real)...)
	return &SignIn{Expires: time.Unix(int64(exp), 0), copy: out, secrets: secrets}, nil
}

func jwtClaims(tok string) (map[string]any, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil, errors.New("not a JSON web token")
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	var m map[string]any
	if err != nil || json.Unmarshal(b, &m) != nil {
		return nil, errors.New("not a JSON web token")
	}
	return m, nil
}

// tokenSecrets is what of one token must not reach disk: the token, each of
// its three parts (an agent can cut them apart), fixed-size pieces of it
// (strace keeps only the start of a long argument, and the CLI cuts long
// output), and the identifying claims an agent could decode: e-mail addresses
// and ids.
func tokenSecrets(tok string) []string {
	out := append([]string{tok}, strings.Split(tok, ".")...)
	out = append(out, pieces(tok)...)
	claims, err := jwtClaims(tok)
	if err != nil {
		return out
	}
	var walk func(key string, v any)
	walk = func(key string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, y := range x {
				walk(k, y)
			}
		case []any:
			for _, y := range x {
				walk(key, y)
			}
		case string:
			if strings.Contains(x, "@") || strings.HasSuffix(key, "_id") {
				out = append(out, x)
			}
		}
	}
	walk("", claims)
	return out
}

// piece is the length of the pieces a long secret is also redacted in: any
// run of 2*piece-1 bytes of it holds one whole, so a cut copy keeps under
// that much.
const piece = 32

func pieces(s string) []string {
	var out []string
	if len(s) < 2*piece {
		return nil
	}
	for i := 0; i+piece <= len(s); i += piece {
		out = append(out, s[i:i+piece])
	}
	return append(out, s[len(s)-piece:])
}

// Provider is where the model is. In key mode BaseURL names a provider that
// speaks the Responses API; with a sign-in it is empty and the CLI uses its
// maker's.
type Provider struct {
	BaseURL string
	Model   string
}

// Validate refuses an entry that could not be used, or that would put the key
// somewhere other than the environment: in a URL or any other value, all of
// which are shown in the process list and saved. a may hold no credential (a
// dry run). Errors never quote the key or a URL, which may hold one.
func (p Provider) Validate(a Auth) error {
	if a.Key != "" && (strings.Contains(p.BaseURL, a.Key) || strings.Contains(p.Model, a.Key)) {
		return fmt.Errorf("a flag holds the value of %s; the key goes in the environment only", KeyEnv)
	}
	if p.Model == "" {
		return errors.New("-model is required: a study run names the model id it asks for")
	}
	if strings.HasPrefix(p.Model, "-") || strings.IndexFunc(p.Model, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("-model %q is not a model id", probe.OneLine(p.Model, 80))
	}
	if a.SignIn != nil {
		if p.BaseURL != "" {
			return errors.New("-base-url goes with a provider key, not with a sign-in: the plan's token is sent only to its maker")
		}
		return nil
	}
	// The value is written between TOML quotes in a -c override.
	plain := strings.IndexFunc(p.BaseURL, func(r rune) bool { return r <= ' ' || r > '~' || r == '"' || r == '\\' }) < 0
	u, err := url.Parse(p.BaseURL)
	switch {
	case !plain || err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http":
		return errors.New("-base-url is not an http(s) URL")
	case u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "":
		return errors.New("-base-url must have no user, query or fragment: a key never goes in a URL")
	case u.Scheme == "http" && !loopback(u.Hostname()):
		return errors.New("-base-url must be https (plain http only to a loopback host): the key is sent with every request")
	}
	return nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// PrepareHome creates CODEX_HOME in the state folder and, with a sign-in,
// writes the sandbox's auth.json. No configuration file is written: every
// setting is on the command line and --ignore-user-config keeps one from
// being read, so nothing an agent writes there changes a later turn's
// provider.
func PrepareHome(w claudecode.Workdir, a Auth) error {
	dir := filepath.Join(w.State(), "codex")
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	if a.SignIn == nil {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(dir, authFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, string(a.SignIn.copy))
	return errors.Join(err, f.Close())
}

// Sandbox is the bubblewrap jail every driver shares, with Codex in it.
type Sandbox struct {
	Bwrap   string // path to bwrap
	Strace  string // empty: no execve capture
	Prlimit string // empty: no process cap (dry runs only)
	Net     claudecode.Network
	Install Install
	Mask    []string // further host directories to hide
}

// Argv is the full command line for one invocation in w, saving the strace
// capture to straceOut when tracing is on.
func (s Sandbox) Argv(w claudecode.Workdir, straceOut string, inner []string) []string {
	return claudecode.Jail{Bwrap: s.Bwrap, Strace: s.Strace, Prlimit: s.Prlimit, Net: s.Net, Mask: s.Mask,
		ReadOnly: []claudecode.Mount{{Host: s.Install.Dir, At: toolDir}}}.Argv(w, straceOut, inner)
}

// Command is how the CLI is started inside the sandbox.
func (s Sandbox) Command() []string { return []string{toolDir + "/bin/codex"} }

// Env is the CLI's whole environment: nothing of the operator's but the key.
// The CLI passes all of it on to the commands it runs, the key included, and
// adds its own CODEX_ variables and its ripgrep to PATH (NOTES.md).
func (s Sandbox) Env(a Auth) []string {
	env := []string{
		"PATH=/usr/local/bin:/usr/bin:/bin:/usr/local/sbin:/usr/sbin:/sbin",
		"HOME=" + SandboxHome,
		"CODEX_HOME=" + codexHome,
		"USER=" + sandboxUser,
		"LOGNAME=" + sandboxUser,
		"SHELL=/bin/bash",
		"TERM=dumb",
		"LANG=C.UTF-8",
	}
	if a.Key != "" {
		env = append(env, KeyEnv+"="+a.Key)
	}
	return env
}

// Redacted is env with the key's value hidden, for printing.
func Redacted(env []string) []string {
	out := append([]string(nil), env...)
	for i, e := range out {
		if v, ok := strings.CutPrefix(e, KeyEnv+"="); ok && v != "" {
			out[i] = KeyEnv + "=" + claudecode.RedactedText
		}
	}
	return out
}

// Invocation is what one codex exec call is asked to do.
type Invocation struct {
	Prompt   string
	ThreadID string // empty for the first message of a task
	Provider Provider
	SignIn   bool

	// testAPI points a sign-in run at a fake endpoint. Only tests set it:
	// the command line never sends a plan's token elsewhere.
	testAPI string
}

// Args are the CLI's arguments. Each flag is in `codex exec --help` of
// TestedVersion, and NOTES.md, "The invocation", says what each does.
func Args(in Invocation) ([]string, error) {
	if err := probe.CheckPrompt(in.Prompt); err != nil {
		return nil, err
	}
	// CheckPrompt refused "-", which would mean standard input; so would none.
	if in.Prompt == "" {
		return nil, errors.New("an empty prompt would be read from the closed standard input")
	}
	if err := claudecode.CheckFlagValue("-model", in.Provider.Model); err != nil {
		return nil, err
	}
	a := []string{"exec"}
	if in.ThreadID == "" {
		// The thread keeps this on resume, where the flag is refused.
		a = append(a, "--no-subagents")
	} else {
		a = append(a, "resume")
	}
	a = append(a, "--json",
		"--skip-git-repo-check",
		"--dangerously-bypass-approvals-and-sandbox",
		"--ignore-user-config",
		// The CLI applies .rules files under CODEX_HOME even with its sandbox
		// off, so an earlier turn could forbid a later one's commands.
		"--ignore-rules",
		"--strict-config",
		"--web-search", "disabled",
		"--disable", "plugins",
		"--disable", "apps",
		"-c", "analytics.enabled=false",
		"-c", "check_for_update_on_startup=false")
	set := func(k, v string) { a = append(a, "-c", k+`="`+v+`"`) }
	switch {
	case in.SignIn:
		set("cli_auth_credentials_store", "file")
		if in.testAPI != "" {
			set("openai_base_url", in.testAPI+"/v1")
			set("chatgpt_base_url", in.testAPI+"/backend-api")
			a = append(a, "--disable", "enable_request_compression")
		}
	default:
		set("model_provider", providerID)
		p := "model_providers." + providerID + "."
		set(p+"name", providerID)
		set(p+"base_url", in.Provider.BaseURL)
		set(p+"env_key", KeyEnv)
		set(p+"wire_api", "responses")
	}
	a = append(a, "-m", in.Provider.Model, "--")
	if in.ThreadID != "" {
		if !threadID.MatchString(in.ThreadID) {
			return nil, errors.New("the thread id to resume is not a UUID")
		}
		a = append(a, in.ThreadID)
	}
	return append(a, in.Prompt), nil
}
