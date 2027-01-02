package pi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// KeyEnv carries the provider's API key, both in the operator's environment
// and in the sandbox's. It reaches Pi through the environment only, never
// argv or a file: the provider entry names this variable (NOTES.md,
// "Provider entry").
const KeyEnv = "AGENTPROBE_PI_API_KEY"

// The provider entry's protocols. DefaultAPI is Pi's name for the
// chat-completions protocol. GoogleAPI is its name for the Gemini API's own
// protocol, whose base URL ends in the API version (.../v1beta). The driver
// has been run with these two, each against a fake endpoint (NOTES.md). The
// base URL and the model id have no default: the key is sent to the URL, so it
// is always one somebody typed (#684).
const (
	DefaultAPI = "openai-completions"
	GoogleAPI  = "google-generative-ai"
)

// providerID is the name of the entry the driver writes. It matches none of
// Pi's built-in providers, so nothing built in (their endpoints, their key
// variables) stands behind it.
const providerID = "agentprobe"

// Paths inside the sandbox. They are fixed, so nothing in the agent's view
// names the operator's home, username or temp folders. The task workdir is
// claudecode's, so the layout is the same for every CLI driver: the fixture is
// HOME, and Pi's own files are in the state folder beside it.
const (
	SandboxHome = claudecode.SandboxHome
	SandboxCwd  = claudecode.SandboxCwd
	// AgentDirEnv moves what Pi keeps under ~/.pi/agent (models.json,
	// auth.json, settings, its model store) into its value.
	AgentDirEnv = "PI_CODING_AGENT_DIR"
	agentDir    = claudecode.SandboxState + "/agent"
	sessionDir  = claudecode.SandboxState + "/sessions"
	toolRoot    = "/run/agentprobe"
	toolPkg     = toolRoot + "/pi"
	toolJiti    = toolRoot + "/node_modules/jiti" // where Node looks for it from toolPkg
	toolNode    = toolRoot + "/node/bin/node"
	sandboxUser = "agent"
)

// NPMPackage is Pi's npm package.
const NPMPackage = "@earendil-works/pi-coding-agent"

// TestedVersion is the Pi release every fact in this package was checked on
// (NOTES.md).
const TestedVersion = "1.12.0"

// NodeVersion is the Node.js release the study installs to run Pi, and npm
// with it. Pi 1.12.0's package.json asks for >=22.19.0, which the node Debian
// 13 ships (20.19) does not meet.
const NodeVersion = "24.24.0"

// Install is where the host's Pi lives, resolved from PATH.
type Install struct {
	PackageDir string // host directory mounted read-only at toolPkg
	Exe        string // entry point, relative to PackageDir
	Node       string // host node binary, mounted read-only
	Version    string // package.json version; the stream does not carry it
	Jiti       string // host directory of Pi's jiti dependency, mounted read-only at toolJiti
}

// ResolveInstall finds the CLI behind `pi` on PATH: the package directory
// (the one whose package.json names Pi's npm package), mounted whole, the node
// binary that runs its entry script, and jiti. At 1.12.0 the bundle runs with
// the package directory alone, without its installed dependencies, except that
// it loads an extension, the driver's included, with jiti (NOTES.md,
// "Installation").
func ResolveInstall() (Install, error) {
	p, err := exec.LookPath("pi")
	if err != nil {
		return Install{}, fmt.Errorf("pi is not on PATH: %w", err)
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return Install{}, err
	}
	var in Install
	for d := filepath.Dir(real); d != filepath.Dir(d); d = filepath.Dir(d) {
		if v, ok := piPackage(d); ok {
			rel, err := filepath.Rel(d, real)
			if err != nil {
				return Install{}, err
			}
			in = Install{PackageDir: d, Exe: rel, Version: v}
			break
		}
	}
	if in.PackageDir == "" {
		return Install{}, fmt.Errorf("%s is not inside an %s package", real, NPMPackage)
	}
	if in.Jiti, err = findJiti(in.PackageDir); err != nil {
		return Install{}, err
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return Install{}, fmt.Errorf("%s is a node script and node is not on PATH: %w", real, err)
	}
	if in.Node, err = filepath.EvalSymlinks(node); err != nil {
		return Install{}, err
	}
	return in, nil
}

func piPackage(dir string) (string, bool) {
	name, version := packageJSON(dir)
	return version, name == NPMPackage
}

// packageJSON is the name and version dir's package.json gives, or "".
func packageJSON(dir string) (string, string) {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return "", ""
	}
	var pkg struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return "", ""
	}
	return pkg.Name, pkg.Version
}

// findJiti is the jiti package Node would load from pkg: the one in the nearest
// node_modules at or above it. npm puts it inside the package (a global
// install) or beside it (an install with --prefix).
func findJiti(pkg string) (string, error) {
	for d := pkg; ; d = filepath.Dir(d) {
		dir := filepath.Join(d, "node_modules", "jiti")
		if name, _ := packageJSON(dir); name == "jiti" {
			return filepath.EvalSymlinks(dir)
		}
		if d == filepath.Dir(d) {
			return "", fmt.Errorf("%s has no jiti dependency installed, which Pi loads the driver's extension with", pkg)
		}
	}
}

// Auth is the one credential the sandboxed CLI gets: the provider's API key.
type Auth struct{ Key string }

// minKey is the shortest value claudecode's Redactor replaces.
const minKey = 8

// Validate refuses a key the run could not keep out of its files: none, one
// too short to be redacted, or one with a character that JSON or strace would
// write escaped, so that its exact value would not be found. It never quotes
// the key.
func (a Auth) Validate() error {
	if a.Key == "" {
		return fmt.Errorf("%s is not set", KeyEnv)
	}
	if len(a.Key) < minKey {
		return fmt.Errorf("%s is shorter than %d bytes, too short to redact", KeyEnv, minKey)
	}
	if strings.IndexFunc(a.Key, func(r rune) bool { return r <= ' ' || r > '~' || r == '"' || r == '\\' }) >= 0 {
		return fmt.Errorf("%s holds a space, quote, backslash or non-ASCII byte, which would defeat redaction (a pasted newline?)", KeyEnv)
	}
	return nil
}

// Secrets are the values the run must never write to disk.
func (a Auth) Secrets() []string {
	if a.Key == "" {
		return nil
	}
	return []string{a.Key}
}

// Provider is the model provider entry the driver writes for Pi.
type Provider struct {
	BaseURL string // the API root Pi appends the protocol's path to
	Model   string // the model id asked for
	API     string // Pi's name for the wire protocol
	// Upstream pins an OpenRouter run to one upstream provider, by its slug,
	// with fallbacks off; empty sends no routing field (NOTES.md, "Pinning
	// OpenRouter's upstream").
	Upstream string
}

var apiName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// upstreamSlug is an OpenRouter provider slug: the provider, with an optional
// variant or region after a slash.
var upstreamSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)*$`)

// openRouterHost is the one remote host an Upstream may be sent to: any other
// would be free to ignore the field, and the record would name a pin that held
// nothing. A loopback host is allowed, for a fake or a proxy on this machine.
const openRouterHost = "openrouter.ai"

// Validate refuses an entry that could not be used, or that would put the key
// somewhere other than the environment: in a URL, or in any value, all of
// which are written to disk and shown in the process list. key may be empty
// (a dry run without a credential). Errors never quote the key or a URL,
// which may hold one.
func (p Provider) Validate(key string) error {
	for _, v := range []string{p.BaseURL, p.Model, p.API, p.Upstream} {
		if key != "" && strings.Contains(v, key) {
			return fmt.Errorf("a provider flag holds the value of %s; the key goes in the environment only", KeyEnv)
		}
	}
	u, err := url.Parse(p.BaseURL)
	switch {
	case p.BaseURL == "":
		return errors.New("-base-url is required: the provider's API root, which the key is sent to; none is assumed")
	case err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http":
		return errors.New("-base-url is not an http(s) URL")
	case u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "":
		return errors.New("-base-url must have no user, query or fragment: a key never goes in a URL")
	case u.Scheme == "http" && !loopback(u.Hostname()):
		return errors.New("-base-url must be https (plain http only to a loopback host): the key is sent with every request")
	}
	if p.Model == "" {
		return errors.New("-model is required: the provider entry names the model id to ask for")
	}
	if strings.HasPrefix(p.Model, "-") || strings.IndexFunc(p.Model, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("-model %q is not a model id", probe.OneLine(p.Model, 80))
	}
	if !apiName.MatchString(p.API) {
		return errors.New("-api is not a protocol name (e.g. " + DefaultAPI + ")")
	}
	if p.Upstream == "" {
		return nil
	}
	switch {
	case !upstreamSlug.MatchString(p.Upstream):
		return errors.New("-upstream is not one provider's slug (e.g. deepseek or z-ai)")
	case p.API != DefaultAPI:
		return errors.New("-upstream needs -api " + DefaultAPI + ": Pi sends the routing field on no other protocol")
	case u.Hostname() != openRouterHost && !loopback(u.Hostname()):
		return errors.New("-upstream is OpenRouter's routing field: -base-url must be on " + openRouterHost)
	}
	return nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// Models is the models.json of one task's throwaway agent folder: one custom
// provider with the one model. apiKey is "$" and the variable's name, which
// Pi resolves from its environment, so the file never holds the key. With
// Upstream, the entry's compat block is what Pi sends as the request's
// "provider" field.
func (p Provider) Models() []byte {
	entry := map[string]any{
		"baseUrl": p.BaseURL,
		"api":     p.API,
		"apiKey":  "$" + KeyEnv,
		"models":  []any{map[string]any{"id": p.Model}},
	}
	if p.Upstream != "" {
		entry["compat"] = map[string]any{"openRouterRouting": map[string]any{
			"only":            []string{p.Upstream},
			"allow_fallbacks": false,
		}}
	}
	m := map[string]any{"providers": map[string]any{providerID: entry}}
	b, _ := json.MarshalIndent(m, "", "  ")
	return append(b, '\n')
}

// PrepareHome writes Pi's agent folder into w's state folder, which is
// outside the fixture: models.json, mode 0600, in a directory only the
// operator can enter. It is written once, before the sandbox first runs, and
// never again: after that the agent may have put links there. It also writes
// the driver's extension, into a folder of w that the agent cannot write
// (extension.go).
func PrepareHome(w claudecode.Workdir, p Provider) error {
	if err := writeExtension(w); err != nil {
		return err
	}
	dir := filepath.Join(w.State(), filepath.Base(agentDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(w.State(), filepath.Base(sessionDir)), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "models.json"), p.Models(), 0o600)
}

// Sandbox is how the CLI is run.
type Sandbox struct {
	Bwrap   string             // bubblewrap binary
	Strace  string             // strace binary; empty disables execve capture
	Prlimit string             // prlimit binary (claudecode.Prlimit); RunTask refuses to run without it
	Net     claudecode.Network // see claudecode.Sandbox.Net
	Install Install
	Mask    []string // further host directories hidden behind an empty tmpfs; see claudecode.Sandbox
}

// Argv is the full host command line (claudecode.Jail.Argv: the same sandbox
// as the Claude Code driver's) with Pi's package, its jiti, the node binary and
// the driver's extension folder (PrepareHome) mounted read-only. It never contains
// a secret; the key goes in Env.
func (s Sandbox) Argv(w claudecode.Workdir, straceOut string, inner []string) []string {
	ro := []claudecode.Mount{{Host: s.Install.PackageDir, At: toolPkg}, {Host: filepath.Join(w.Root, extDir), At: toolExt}}
	if s.Install.Node != "" {
		ro = append(ro, claudecode.Mount{Host: s.Install.Node, At: toolNode})
	}
	if s.Install.Jiti != "" {
		ro = append(ro, claudecode.Mount{Host: s.Install.Jiti, At: toolJiti})
	}
	return claudecode.Jail{Bwrap: s.Bwrap, Strace: s.Strace, Prlimit: s.Prlimit, Net: s.Net, Mask: s.Mask, ReadOnly: ro}.Argv(w, straceOut, inner)
}

// Command is Pi's invocation inside the sandbox, before its arguments: node
// and the entry script, or the entry alone for an Install without node (the
// tests' fake).
func (s Sandbox) Command() []string {
	exe := filepath.Join(toolPkg, s.Install.Exe)
	if s.Install.Node != "" {
		return []string{toolNode, exe}
	}
	return []string{exe}
}

// Env is Pi's whole environment: nothing from the operator's shell except the
// key. bwrap passes it through unchanged. The agent's shell commands inherit
// it (NOTES.md, "Environment variables").
func (s Sandbox) Env(a Auth) []string {
	env := []string{
		"PATH=" + filepath.Dir(toolNode) + ":/usr/local/bin:/usr/bin:/bin",
		"HOME=" + SandboxHome,
		AgentDirEnv + "=" + agentDir,
		"USER=" + sandboxUser,
		"LOGNAME=" + sandboxUser,
		"SHELL=/bin/bash",
		"TERM=dumb",
		"LANG=C.UTF-8", // fixed: the host locale would name the operator's region and vary between machines
	}
	if a.Key != "" {
		env = append(env, KeyEnv+"="+a.Key)
	}
	return env
}

// Redacted is env with the key's value replaced, for printing.
func Redacted(env []string) []string {
	out := make([]string, len(env))
	for i, kv := range env {
		if strings.HasPrefix(kv, KeyEnv+"=") {
			kv = KeyEnv + "=<redacted>"
		}
		out[i] = kv
	}
	return out
}

// Args are Pi's arguments for one turn. Every turn names the same session id:
// Pi creates the session on the first and resumes it after. --no-approve
// ignores a .pi folder's settings and resources in the working directory,
// which is the fixture; --no-extensions keeps a later turn from loading code
// an earlier one left in the agent folder, and -e still loads the driver's own
// extension under it (extension.go); --offline stops the startup downloads and
// version check, not the model requests. Pi has no approval prompt and no turn
// limit.
func Args(prompt, sessionID, model string) ([]string, error) {
	if err := probe.CheckPrompt(prompt); err != nil {
		return nil, err
	}
	if strings.HasPrefix(prompt, "@") {
		return nil, errors.New(`a prompt starting with "@" would be read by Pi as a file to attach`)
	}
	if err := claudecode.CheckFlagValue("model", model); err != nil {
		return nil, err
	}
	return []string{"--mode", "json", "--offline", "--no-approve", "--session-dir", sessionDir, "--session-id", sessionID,
		"--no-extensions", "--provider", providerID, "--model", model, "-e", extFile, "--", prompt}, nil
}
