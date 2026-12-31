package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/agy"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/probe/codex"
	"synapseos/internal/probe/pi"
)

const credUsage = `usage: agentprobe credcheck claude -model ID [-endpoint URL] [-net isolated|host]
       agentprobe credcheck codex -model ID (-base-url URL | -signin DIR [-timeout D] [-net isolated|host])
       agentprobe credcheck agy -model ID [-base-url URL | -signin DIR [-timeout D] [-net isolated|host]]
       agentprobe credcheck pi -model ID [-base-url URL] [-api NAME]

Makes one small request with the key or sign-in the batch would use and prints
"working" or "not working: <reason>". The key is read from the environment
variable the driver reads, never from a flag.
`

// geminiAPI is where the Antigravity CLI sends a Gemini key with no -base-url;
// the CLI adds /v1beta/models/... to this root (internal/probe/agy).
const geminiAPI = "https://generativelanguage.googleapis.com"

// credTimeout bounds a models-list or one-token request; cliCheckTimeout a
// check that has to go through the CLI.
var (
	credTimeout     = 30 * time.Second
	cliCheckTimeout = 2 * time.Minute
)

// maxCheckBody is the most of an answer that is read.
const maxCheckBody = 4 << 20

// credcheck says whether the credential one arm uses is accepted. Its output
// is one line in this program's own words: nothing a provider or a CLI sent is
// printed, and the credential never is. A flag's value is quoted back only
// where a driver refuses it as a model id or a folder, and a flag that holds
// the credential is refused without being quoted. rt carries the HTTP
// requests; nil is the default.
func credcheck(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer, rt http.RoundTripper) int {
	usageError := func() int {
		fmt.Fprint(stderr, credUsage)
		return 2
	}
	if len(args) == 0 {
		return usageError()
	}
	arm := args[0]
	fs := flag.NewFlagSet("agentprobe credcheck", flag.ContinueOnError)
	// The flag package quotes what it refuses, which may be a key typed in
	// the wrong place.
	fs.SetOutput(io.Discard)
	var model, baseURL, api, endpoint, signIn, netMode string
	var timeout time.Duration
	fs.StringVar(&model, "model", "", "")
	switch arm {
	case "claude":
		fs.StringVar(&endpoint, "endpoint", "", "")
		fs.StringVar(&netMode, "net", string(claudecode.NetIsolated), "")
	case "codex":
		fs.StringVar(&baseURL, "base-url", "", "")
		fs.StringVar(&signIn, "signin", "", "")
		fs.StringVar(&netMode, "net", string(claudecode.NetIsolated), "")
		fs.DurationVar(&timeout, "timeout", 15*time.Minute, "")
	case "agy":
		fs.StringVar(&baseURL, "base-url", "", "")
		fs.StringVar(&signIn, "signin", "", "")
		fs.StringVar(&netMode, "net", string(claudecode.NetIsolated), "")
		fs.DurationVar(&timeout, "timeout", 15*time.Minute, "")
	case "pi":
		fs.StringVar(&baseURL, "base-url", pi.DefaultBaseURL, "")
		fs.StringVar(&api, "api", pi.DefaultAPI, "")
	default:
		return usageError()
	}
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 {
		return usageError()
	}

	var err error
	switch arm {
	case "claude":
		if endpoint != "" {
			err = checkEndpoint(ctx, rt, claudecode.Endpoint{BaseURL: endpoint, Key: getenv(claudecode.EndpointKeyEnv)}, model)
		} else {
			err = checkClaudeToken(ctx, getenv(claudecode.TokenEnv), model, netMode)
		}
	case "codex":
		if signIn != "" {
			err = checkCodexSignIn(ctx, signIn, codex.Provider{BaseURL: baseURL, Model: model}, timeout, netMode)
		} else {
			err = checkCodexKey(ctx, rt, codex.Auth{Key: getenv(codex.KeyEnv)}, codex.Provider{BaseURL: baseURL, Model: model})
		}
	case "agy":
		if signIn != "" {
			err = checkAgySignIn(ctx, signIn, agy.Provider{BaseURL: baseURL, Model: model}, timeout, netMode)
		} else {
			err = checkAgy(ctx, rt, agy.Auth{Key: getenv(agy.KeyEnv)}, agy.Provider{BaseURL: baseURL, Model: model})
		}
	case "pi":
		err = checkPi(ctx, rt, pi.Auth{Key: getenv(pi.KeyEnv)}, pi.Provider{BaseURL: baseURL, Model: model, API: api})
	}
	if err != nil {
		fmt.Fprintln(stdout, "not working:", err)
		return 1
	}
	fmt.Fprintln(stdout, "working")
	return 0
}

// ask is one request that shows whether a key is accepted.
type ask struct {
	method, url   string
	header, value string // the header the credential goes in
	extra         map[string]string
	body          string
	want          string // the JSON array a real answer holds
	object        bool   // want is a JSON object, not an array
}

func modelsList(base, header, value, want string) ask {
	return ask{method: http.MethodGet, url: strings.TrimRight(base, "/") + "/models", header: header, value: value, want: want}
}

// keyCheck asks an OpenAI-style provider whether it accepts a key: its list
// of models, but on OpenRouter the key's own record. OpenRouter's list is
// documented as one a caller need not be authenticated for, so it would say
// nothing about the key (openrouter.ai/docs/api/api-reference, "Get current
// API key" and "List all models", read 2026-12-31; not tested against the
// provider).
func keyCheck(base, key string) ask {
	a := modelsList(base, "Authorization", "Bearer "+key, "data")
	if u, err := url.Parse(base); err == nil && (u.Hostname() == "openrouter.ai" || strings.HasSuffix(u.Hostname(), ".openrouter.ai")) {
		a.url, a.object = strings.TrimRight(base, "/")+"/key", true
	}
	return a
}

func checkPi(ctx context.Context, rt http.RoundTripper, auth pi.Auth, p pi.Provider) error {
	if err := auth.Validate(); err != nil {
		return err
	}
	if err := p.Validate(auth.Key); err != nil {
		return err
	}
	switch p.API {
	case "google-generative-ai":
		return modelsList(p.BaseURL, "x-goog-api-key", auth.Key, "models").send(ctx, rt)
	case pi.DefaultAPI:
		u, _ := url.Parse(p.BaseURL) // Validate parsed it
		def, _ := url.Parse(pi.DefaultBaseURL)
		if u.Host != def.Host {
			return keyCheck(p.BaseURL, auth.Key).send(ctx, rt)
		}
		// z.ai documents no list of models, so this is one completion of one
		// token.
		body, err := json.Marshal(map[string]any{"model": p.Model, "max_tokens": 1,
			"messages": []any{map[string]string{"role": "user", "content": "ok?"}}})
		if err != nil {
			return errors.New("the request could not be written")
		}
		return ask{method: http.MethodPost, url: strings.TrimRight(p.BaseURL, "/") + "/chat/completions",
			header: "Authorization", value: "Bearer " + auth.Key,
			extra: map[string]string{"Content-Type": "application/json"}, body: string(body), want: "choices"}.send(ctx, rt)
	}
	return errors.New("no check is known for this -api")
}

func checkAgy(ctx context.Context, rt http.RoundTripper, auth agy.Auth, p agy.Provider) error {
	if err := auth.Validate(); err != nil {
		return err
	}
	if err := p.Validate(auth); err != nil {
		return err
	}
	root := p.BaseURL
	if root == "" {
		root = geminiAPI
	}
	return modelsList(strings.TrimRight(root, "/")+"/v1beta", "x-goog-api-key", auth.Key, "models").send(ctx, rt)
}

func checkCodexKey(ctx context.Context, rt http.RoundTripper, auth codex.Auth, p codex.Provider) error {
	if err := auth.Validate(); err != nil {
		return err
	}
	if err := p.Validate(auth); err != nil {
		return err
	}
	return keyCheck(p.BaseURL, auth.Key).send(ctx, rt)
}

// checkEndpoint asks an Anthropic-compatible endpoint for one token: such an
// endpoint documents no list of models.
func checkEndpoint(ctx context.Context, rt http.RoundTripper, ep claudecode.Endpoint, model string) error {
	if err := ep.Check(model); err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{"model": model, "max_tokens": 1,
		"messages": []any{map[string]string{"role": "user", "content": "ok?"}}})
	if err != nil {
		return errors.New("the request could not be written")
	}
	return ask{method: http.MethodPost, url: strings.TrimRight(ep.BaseURL, "/") + "/v1/messages",
		header: "Authorization", value: "Bearer " + ep.Key,
		extra: map[string]string{"Content-Type": "application/json", "anthropic-version": "2023-06-01"},
		body:  string(body), want: "content"}.send(ctx, rt)
}

// send makes the request. A redirect is not followed: Go would carry a
// credential header such as x-goog-api-key to whatever host it names.
func (a ask) send(ctx context.Context, rt http.RoundTripper) error {
	ctx, cancel := context.WithTimeout(ctx, credTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, a.method, a.url, strings.NewReader(a.body))
	if err != nil {
		return errors.New("the address cannot be used")
	}
	req.Header.Set(a.header, a.value)
	for k, v := range a.extra {
		req.Header.Set(k, v)
	}
	client := &http.Client{Transport: rt, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return transportReason(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(probe.StatusReason(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxCheckBody+1))
	if err != nil {
		return transportReason(ctx, err)
	}
	var answer map[string]json.RawMessage
	if len(b) > maxCheckBody || json.Unmarshal(b, &answer) != nil || !a.holds(answer[a.want]) {
		return errors.New("the answer was not what this provider sends (HTTP 200); check -base-url")
	}
	return nil
}

// holds reports whether v is what a real answer has under a.want.
func (a ask) holds(v json.RawMessage) bool {
	if a.object {
		var m map[string]json.RawMessage
		return json.Unmarshal(v, &m) == nil && m != nil
	}
	var list []json.RawMessage
	return json.Unmarshal(v, &list) == nil && list != nil
}

// transportReason words a request that got no answer. The error itself holds
// the address and whatever the other end sent, so it is not printed.
func transportReason(ctx context.Context, err error) error {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("no answer within %s", credTimeout)
	case ctx.Err() != nil:
		return errors.New("interrupted")
	case errors.As(err, &dns):
		return errors.New("the provider's name could not be looked up")
	case errors.As(err, &cert):
		return errors.New("the provider's certificate was not accepted")
	}
	return errors.New("the request could not be sent or answered")
}

// checkSandbox is what a check that runs a CLI needs of the host.
func checkSandbox(netMode string) (bwrap, prlimit string, network claudecode.Network, err error) {
	mode, err := claudecode.ParseNetMode(netMode)
	if err != nil {
		return "", "", network, errors.New("-net is isolated or host")
	}
	if bwrap = oracle.Bwrap(); bwrap == "" {
		return "", "", network, errors.New("bubblewrap (bwrap) is missing or cannot create namespaces")
	}
	if prlimit = claudecode.Prlimit(); prlimit == "" {
		return "", "", network, errors.New("prlimit is missing")
	}
	if network, err = claudecode.ResolveNetwork(mode); err == nil {
		err = network.Probe()
	}
	if err != nil {
		return "", "", network, fmt.Errorf("the sandbox's network could not be set up: %s", claudecode.OneLine(err.Error()))
	}
	return bwrap, prlimit, network, nil
}

func checkClaudeToken(ctx context.Context, token, model, netMode string) error {
	if token == "" {
		return fmt.Errorf("%s is not set", claudecode.TokenEnv)
	}
	if strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return fmt.Errorf("%s holds a space or a character no token has (a pasted line break?)", claudecode.TokenEnv)
	}
	if model == "" {
		return errors.New("-model is required")
	}
	if err := claudecode.CheckFlagValue("model", model); err != nil || strings.Contains(model, token) {
		return errors.New("-model is not a model id")
	}
	bwrap, prlimit, network, err := checkSandbox(netMode)
	if err != nil {
		return err
	}
	install, err := claudecode.ResolveInstall()
	if err != nil {
		return errors.New("Claude Code is not installed or not on PATH")
	}
	return claudecode.Runner{Sandbox: claudecode.Sandbox{Bwrap: bwrap, Prlimit: prlimit, Net: network, Install: install},
		Token: token, Model: model, TurnTimeout: cliCheckTimeout}.Check(ctx)
}

// checkCodexSignIn checks a plan sign-in. batch is the batch's -timeout: a
// sign-in too old for a batch turn is not working, whatever one short request
// would say.
func checkCodexSignIn(ctx context.Context, dir string, p codex.Provider, batch time.Duration, netMode string) error {
	s, err := codex.LoadSignIn(dir)
	if err != nil {
		return err
	}
	if err := s.Fresh(time.Now(), batch); err != nil {
		return err
	}
	auth := codex.Auth{SignIn: s}
	if err := p.Validate(auth); err != nil {
		return err
	}
	bwrap, prlimit, network, err := checkSandbox(netMode)
	if err != nil {
		return err
	}
	install, err := codex.ResolveInstall()
	if err != nil {
		return errors.New("Codex is not installed or not on PATH")
	}
	return codex.Runner{Sandbox: codex.Sandbox{Bwrap: bwrap, Prlimit: prlimit, Net: network, Install: install},
		Auth: auth, Provider: p, TurnTimeout: cliCheckTimeout}.Check(ctx)
}

// checkAgySignIn is checkCodexSignIn for the Antigravity CLI's plan sign-in.
func checkAgySignIn(ctx context.Context, dir string, p agy.Provider, batch time.Duration, netMode string) error {
	s, err := agy.LoadSignIn(dir)
	if err != nil {
		return err
	}
	if err := s.Fresh(time.Now(), batch); err != nil {
		return err
	}
	auth := agy.Auth{SignIn: s}
	if err := p.Validate(auth); err != nil {
		return err
	}
	bwrap, prlimit, network, err := checkSandbox(netMode)
	if err != nil {
		return err
	}
	install, err := agy.ResolveInstall(ctx, bwrap)
	if err != nil {
		return errors.New("the Antigravity CLI is not installed or not on PATH")
	}
	return agy.Runner{Sandbox: agy.Sandbox{Bwrap: bwrap, Prlimit: prlimit, Net: network, Install: install},
		Auth: auth, Provider: p, TurnTimeout: cliCheckTimeout}.Check(ctx)
}
