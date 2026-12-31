// Package agy is the Antigravity CLI driver of the agent command study
// (docs/agent-command-study.md, "Drivers"). It runs the real CLI headless
// inside the Claude Code driver's bubblewrap jail and builds probe.Records
// from the CLI's stream and from the transcripts it keeps in its state
// folder.
//
// The facts this package relies on about the CLI were observed on the
// installed version in a sandbox with no network and an empty home, against a
// scripted endpoint; NOTES.md lists each with what showed it.
package agy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// TestedVersion is the Antigravity CLI release every fact in this package was
// checked on (NOTES.md).
const TestedVersion = "1.4.0"

// KeyEnv carries the Gemini API key in the operator's environment. In the
// sandbox it becomes apiKeyEnv, never argv or a file.
const KeyEnv = "AGENTPROBE_AGY_API_KEY"

const (
	apiKeyEnv  = "GEMINI_API_KEY"         // the CLI's own name for the key
	baseURLEnv = "GOOGLE_GEMINI_BASE_URL" // moves its model requests
	// apiRetries caps the CLI's retries of a failed model request. Left
	// alone it retried a 429 for more than 100 s without ending the turn;
	// at 3 it gave up after about 20 s and said why.
	apiRetries = 3
)

// Paths inside the sandbox. They are fixed, so nothing in the agent's view
// names the operator's home, username or temp folders. The task workdir is
// claudecode's: the fixture is HOME, and everything the CLI keeps is in the
// state folder beside it.
const (
	SandboxHome = claudecode.SandboxHome
	// geminiDir is what --gemini_dir moves the CLI's ~/.gemini to. The flag
	// is not in `agy --help` (NOTES.md, "State folder").
	geminiDir   = claudecode.SandboxState + "/gemini"
	toolExe     = "/run/agentprobe/agy"
	sandboxUser = "agent"
)

// telemetryHosts are resolved to loopback inside the sandbox. The CLI
// contacted both with an API key and no setting found stopped it (NOTES.md,
// "Telemetry and updates").
var telemetryHosts = []string{"antigravity-unleash.goog", "play.googleapis.com"}

// Install is where the host's Antigravity CLI lives, resolved from PATH.
type Install struct {
	Exe     string // the one binary the CLI ships as, mounted read-only at toolExe
	Version string // what `agy --version` prints; the stream does not carry it
}

var versionRE = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*$`)

// ResolveInstall finds the binary behind `agy` on PATH and asks it for its
// version. It is never run outside bubblewrap: bwrap is the binary to use.
func ResolveInstall(ctx context.Context, bwrap string) (Install, error) {
	p, err := exec.LookPath("agy")
	if err != nil {
		return Install{}, fmt.Errorf("agy is not on PATH: %w", err)
	}
	exe, err := filepath.EvalSymlinks(p)
	if err != nil {
		return Install{}, err
	}
	if exe, err = filepath.Abs(exe); err != nil {
		return Install{}, err
	}
	if !isELF(exe) {
		return Install{}, fmt.Errorf("%s is not a binary: the driver mounts the CLI's one executable, not a wrapper around it", exe)
	}
	v, err := version(ctx, bwrap, exe)
	if err != nil {
		return Install{}, err
	}
	return Install{Exe: exe, Version: v}, nil
}

func isELF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [4]byte
	_, err = io.ReadFull(f, magic[:])
	return err == nil && string(magic[:]) == "\x7fELF"
}

// version runs `agy --version` with no network, no environment and every
// hidden directory empty, so that it can find no sign-in.
func version(ctx context.Context, bwrap, exe string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := []string{"--unshare-all", "--die-with-parent", "--new-session", "--clearenv",
		"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"}
	for _, d := range claudecode.Hidden() {
		if fi, err := os.Lstat(d); err == nil && fi.IsDir() {
			args = append(args, "--tmpfs", d)
		}
	}
	args = append(args, "--ro-bind", exe, toolExe,
		"--setenv", "HOME", "/tmp", "--setenv", "PATH", "/usr/bin:/bin", "--chdir", "/tmp",
		"--", toolExe, "--version")
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bwrap, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("agy --version in the sandbox: %w (%s)", err, claudecode.OneLine(stderr.String()))
	}
	v := strings.TrimSpace(stdout.String())
	if !versionRE.MatchString(v) {
		return "", fmt.Errorf("agy --version printed %q, not a version", claudecode.OneLine(v))
	}
	return v, nil
}

// Freeze copies the binary into the operator's cache folder, so that an
// update during a run cannot change what later tasks run. The returned
// function removes the copy.
func Freeze(exe string) (string, func(), error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", nil, err
	}
	base := filepath.Join(cache, "agentprobe")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", nil, err
	}
	dir, err := os.MkdirTemp(base, "cli-*")
	if err != nil {
		return "", nil, err
	}
	remove := func() { _ = os.RemoveAll(dir) }
	frozen := filepath.Join(dir, "agy")
	if err := copyFile(exe, frozen); err != nil {
		remove()
		return "", nil, err
	}
	return frozen, remove, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o500)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// Auth is the one credential a run has: a Gemini API key, or a plan sign-in.
type Auth struct {
	Key    string
	SignIn *SignIn
}

// minKey is the shortest value claudecode's Redactor replaces.
const minKey = 8

// redactable refuses a value the run could not keep out of its files: none,
// one too short to be redacted, or one with a character that JSON or strace
// would write escaped, so that its exact value would not be found. The CLI's
// JSON also escapes <, > and &. The error names what, never the value.
func redactable(what, v string) error {
	if v == "" {
		return fmt.Errorf("%s is not set", what)
	}
	if len(v) < minKey {
		return fmt.Errorf("%s is shorter than %d bytes, too short to redact", what, minKey)
	}
	if strings.IndexFunc(v, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`"\<>&`, r) }) >= 0 {
		return fmt.Errorf("%s holds a space, quote, backslash, <, >, & or non-ASCII byte, which would defeat redaction (a pasted newline?)", what)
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

// Provider is where the model requests go and which model they ask for.
type Provider struct {
	BaseURL string // the API root; empty is the CLI's own default
	Model   string // an id `agy models` lists
}

// Validate refuses a provider that could not be used, or that would put the
// key somewhere other than the environment. key may be empty (a dry run
// without a credential). Errors never quote the key or the URL, which may
// hold one.
func (p Provider) Validate(a Auth) error {
	if a.SignIn != nil && p.BaseURL != "" {
		return errors.New("-base-url goes with a provider key, not with a sign-in: the plan's token is sent only to its maker")
	}
	key := a.Key
	for _, v := range []string{p.BaseURL, p.Model} {
		if key != "" && strings.Contains(v, key) {
			return fmt.Errorf("a flag holds the value of %s; the key goes in the environment only", KeyEnv)
		}
	}
	if p.BaseURL != "" {
		u, err := url.Parse(p.BaseURL)
		switch {
		case err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http":
			return errors.New("-base-url is not an http(s) URL")
		case u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "":
			return errors.New("-base-url must have no user, query or fragment: a key never goes in a URL")
		case u.Scheme == "http" && !loopback(u.Hostname()):
			return errors.New("-base-url must be https (plain http only to a loopback host): the key is sent with every request")
		}
	}
	// Without --model the CLI picks one itself, which a study cannot name.
	if p.Model == "" {
		return errors.New("-model is required: an id `agy models` lists")
	}
	if strings.HasPrefix(p.Model, "-") || strings.IndexFunc(p.Model, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("-model %q is not a model id", probe.OneLine(p.Model, 80))
	}
	return nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// Settings is the settings.json the CLI starts each task with. modelProvider
// makes it authenticate with apiKeyEnv instead of asking for a sign-in.
func Settings() []byte { return []byte("{\"modelProvider\":\"gemini\"}\n") }

// Hosts is the sandbox's /etc/hosts: its own names and the telemetry hosts,
// all loopback. It replaces the host's file, which names the machine.
func Hosts() []byte {
	var b strings.Builder
	for _, ip := range []string{"127.0.0.1", "::1"} {
		fmt.Fprintf(&b, "%s localhost agentprobe %s\n", ip, strings.Join(telemetryHosts, " "))
	}
	return []byte(b.String())
}

func hostsFile(w claudecode.Workdir) string { return filepath.Join(w.Root, "hosts") }

// PrepareHome writes what the sandbox needs before it first runs: in the
// state folder outside the fixture, the CLI's settings for a key, or the
// sign-in's copy (with which the CLI needs no settings), and the hosts file,
// which the sandbox gets read-only. None is written again: the state folder
// is the agent's to change after that, and nothing in it goes back to the
// operator's folder.
func PrepareHome(w claudecode.Workdir, a Auth) error {
	dir := filepath.Join(w.State(), filepath.Base(geminiDir))
	if err := os.MkdirAll(filepath.Join(dir, "antigravity-cli"), 0o700); err != nil {
		return err
	}
	name, content := "antigravity-cli/settings.json", Settings()
	if a.SignIn != nil {
		name, content = tokenFile, a.SignIn.copy
	}
	if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
		return err
	}
	return os.WriteFile(hostsFile(w), Hosts(), 0o644)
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

// Command is what runs inside the sandbox, ahead of Args.
func (s Sandbox) Command() []string { return []string{toolExe} }

// Argv is the full host command line (claudecode.Jail.Argv: the same sandbox
// as the Claude Code driver's) with the CLI's binary and the hosts file
// mounted read-only. It never contains a secret; the key goes in Env.
func (s Sandbox) Argv(w claudecode.Workdir, straceOut string, inner []string) []string {
	ro := []claudecode.Mount{{Host: s.Install.Exe, At: toolExe}, {Host: hostsFile(w), At: "/etc/hosts"}}
	return claudecode.Jail{Bwrap: s.Bwrap, Strace: s.Strace, Prlimit: s.Prlimit, Net: s.Net, Mask: s.Mask, ReadOnly: ro}.Argv(w, straceOut, inner)
}

// Env is the CLI's whole environment: nothing from the operator's shell
// except the key. bwrap passes it through unchanged. The agent's shell
// commands inherit it (NOTES.md, "Environment variables").
func (s Sandbox) Env(a Auth, p Provider) []string {
	env := []string{
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"HOME=" + SandboxHome,
		"USER=" + sandboxUser,
		"LOGNAME=" + sandboxUser,
		"SHELL=/bin/bash",
		"TERM=dumb",
		"LANG=C.UTF-8", // fixed: the host locale would name the operator's region and vary between machines
		"AGY_CLI_DISABLE_AUTO_UPDATE=true",
		"AGY_CLI_MODEL_API_MAX_RETRIES=" + strconv.Itoa(apiRetries),
	}
	if p.BaseURL != "" {
		env = append(env, baseURLEnv+"="+p.BaseURL)
	}
	if a.Key != "" {
		env = append(env, apiKeyEnv+"="+a.Key)
	}
	return env
}

// Redacted is env with the key's value replaced, for printing.
func Redacted(env []string) []string {
	out := make([]string, len(env))
	for i, kv := range env {
		if strings.HasPrefix(kv, apiKeyEnv+"=") {
			kv = apiKeyEnv + "=<redacted>"
		}
		out[i] = kv
	}
	return out
}

// Args are the CLI's arguments for one turn. conversation is empty on the
// first turn, when the CLI picks the id, and names the conversation to resume
// after. --dangerously-skip-permissions turns approvals off: without it a
// headless run denies every command. --disable-slash-commands sends a prompt
// that starts with "/" to the model as written. The CLI has no turn limit,
// and --print-timeout is not used: it ends a turn with a success status.
func Args(prompt, conversation, model string) ([]string, error) {
	if err := probe.CheckPrompt(prompt); err != nil {
		return nil, err
	}
	if err := claudecode.CheckFlagValue("model", model); err != nil {
		return nil, err
	}
	args := []string{"--gemini_dir=" + geminiDir, "--output-format", "stream-json",
		"--dangerously-skip-permissions", "--disable-slash-commands", "--model", model}
	if conversation != "" {
		if err := claudecode.CheckFlagValue("conversation", conversation); err != nil {
			return nil, err
		}
		args = append(args, "--conversation", conversation)
	}
	return append(args, "-p", prompt), nil
}
