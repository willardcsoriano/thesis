package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"synapseos/internal/probe/agy"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/probe/codex"
	"synapseos/internal/probe/pi"
)

const madeUpKey = "made-up-check-key-0123456789"

// seen is one request a fake provider got.
type seen struct {
	method, url, path, query, body string
	header                         http.Header
}

type fakeProvider struct {
	mu   sync.Mutex
	got  []seen
	wire []string // the address each request was made to, before any rewrite
}

func (f *fakeProvider) requests() []seen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seen(nil), f.got...)
}

func (f *fakeProvider) handler(status int, header map[string]string, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.got = append(f.got, seen{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: string(b), header: r.Header.Clone()})
		f.mu.Unlock()
		for k, v := range header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	})
}

// toServer sends a request for any host to the fake server, noting where it
// was meant to go. It stands for the providers whose address is built in.
type toServer struct {
	f    *fakeProvider
	host string
}

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	t.f.mu.Lock()
	t.f.wire = append(t.f.wire, r.URL.String())
	t.f.mu.Unlock()
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = "http", t.host
	return http.DefaultTransport.RoundTrip(r)
}

func vars(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func allKeys(v string) func(string) string {
	return vars(map[string]string{claudecode.EndpointKeyEnv: v, codex.KeyEnv: v, agy.KeyEnv: v, pi.KeyEnv: v})
}

func check(t *testing.T, getenv func(string) string, rt http.RoundTripper, args ...string) (string, string, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := credcheck(context.Background(), args, getenv, &out, &errOut, rt)
	for _, s := range []string{out.String(), errOut.String()} {
		if strings.Contains(s, madeUpKey) {
			t.Errorf("the key was printed: %q", s)
		}
	}
	return out.String(), errOut.String(), code
}

const (
	openAIList = `{"object":"list","data":[{"id":"m","object":"model"}]}`
	geminiList = `{"models":[{"name":"models/m"}]}`
	oneMessage = `{"type":"message","content":[]}`
	// OpenRouter's record of a key, as its reference shapes it.
	keyRecord = `{"data":{"label":"made-up","limit":null,"limit_remaining":null,"usage":0}}`
)

// Each key route asks its provider one thing, with the key in the header that
// provider takes it in and never in the address.
func TestCredcheckAsksOnceWithTheKeyInAHeader(t *testing.T) {
	for _, c := range []struct {
		name         string
		args         []string // {URL} is the fake server
		answer       string
		method, path string
		header       string
		value        string
		wire         string // the address asked, for a built-in one
		tls          bool
		body         map[string]any
	}{
		{name: "pi chat completions elsewhere", args: []string{"pi", "-model", "m", "-base-url", "{URL}"},
			answer: openAIList, method: "GET", path: "/models", header: "Authorization", value: "Bearer " + madeUpKey},
		{name: "pi Google protocol", args: []string{"pi", "-model", "m", "-api", "google-generative-ai", "-base-url", "{URL}/v1beta/"},
			answer: geminiList, method: "GET", path: "/v1beta/models", header: "X-Goog-Api-Key", value: madeUpKey},
		// Kimi's documented list of models (platform.kimi.ai/docs/api/list-models).
		{name: "pi on Kimi", args: []string{"pi", "-model", "m", "-base-url", "https://api.moonshot.ai/v1"},
			answer: openAIList, method: "GET", path: "/v1/models", header: "Authorization", value: "Bearer " + madeUpKey,
			wire: "https://api.moonshot.ai/v1/models"},
		{name: "pi on OpenRouter", args: []string{"pi", "-model", "maker/m", "-base-url", "https://openrouter.ai/api/v1/"},
			answer: keyRecord, method: "GET", path: "/api/v1/key", header: "Authorization", value: "Bearer " + madeUpKey,
			wire: "https://openrouter.ai/api/v1/key"},
		{name: "codex on OpenRouter", args: []string{"codex", "-model", "maker/m", "-base-url", "https://openrouter.ai/api/v1"},
			answer: keyRecord, method: "GET", path: "/api/v1/key", header: "Authorization", value: "Bearer " + madeUpKey,
			wire: "https://openrouter.ai/api/v1/key"},
		{name: "agy default", args: []string{"agy", "-model", "m"},
			answer: geminiList, method: "GET", path: "/v1beta/models", header: "X-Goog-Api-Key", value: madeUpKey,
			wire: "https://generativelanguage.googleapis.com/v1beta/models"},
		{name: "agy base", args: []string{"agy", "-model", "m", "-base-url", "{URL}"},
			answer: geminiList, method: "GET", path: "/v1beta/models", header: "X-Goog-Api-Key", value: madeUpKey},
		{name: "codex key", args: []string{"codex", "-model", "m", "-base-url", "{URL}/v1"},
			answer: openAIList, method: "GET", path: "/v1/models", header: "Authorization", value: "Bearer " + madeUpKey},
		{name: "claude endpoint", args: []string{"claude", "-model", "m", "-endpoint", "{URL}/anthropic"}, tls: true,
			answer: oneMessage, method: "POST", path: "/anthropic/v1/messages", header: "Authorization", value: "Bearer " + madeUpKey,
			body: map[string]any{"model": "m", "max_tokens": 1.0}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeProvider{}
			start := httptest.NewServer
			if c.tls {
				start = httptest.NewTLSServer
			}
			srv := start(f.handler(200, nil, c.answer))
			defer srv.Close()
			var rt http.RoundTripper
			if c.tls {
				rt = srv.Client().Transport
			}
			if c.wire != "" {
				u, _ := url.Parse(srv.URL)
				rt = toServer{f, u.Host}
			}
			args := append([]string(nil), c.args...)
			for i := range args {
				args[i] = strings.ReplaceAll(args[i], "{URL}", srv.URL)
			}
			out, errOut, code := check(t, allKeys(madeUpKey), rt, args...)
			if code != 0 || out != "working\n" || errOut != "" {
				t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
			}
			got := f.requests()
			if len(got) != 1 {
				t.Fatalf("%d requests, want one: %v", len(got), got)
			}
			r := got[0]
			if r.method != c.method || r.path != c.path || r.query != "" {
				t.Errorf("asked %s %s?%s, want %s %s", r.method, r.path, r.query, c.method, c.path)
			}
			if r.header.Get(c.header) != c.value {
				t.Errorf("%s is not the key", c.header)
			}
			// The key goes in one header only.
			for name, v := range r.header {
				if name != c.header && strings.Contains(strings.Join(v, " "), madeUpKey) {
					t.Errorf("the key is also in %s", name)
				}
			}
			if strings.Contains(r.body, madeUpKey) {
				t.Error("the key is in the body")
			}
			if c.wire != "" && (len(f.wire) != 1 || f.wire[0] != c.wire) {
				t.Errorf("asked %v, want %s", f.wire, c.wire)
			}
			if c.body != nil {
				var b map[string]any
				if err := json.Unmarshal([]byte(r.body), &b); err != nil {
					t.Fatal(err)
				}
				for k, v := range c.body {
					if b[k] != v {
						t.Errorf("body %s = %v, want %v", k, b[k], v)
					}
				}
			}
		})
	}
}

// Whatever a provider sends back, the answer is one line in this program's own
// words.
func TestCredcheckHostileAnswers(t *testing.T) {
	echo := `{"error":{"message":"bad key ` + madeUpKey + `"}}`
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   string // part of the reason; empty means working
	}{
		{"refusal that echoes the key", 401, echo, "the credential was refused (HTTP 401)"},
		{"bad request", 400, echo, "(HTTP 400)"},
		{"no credit", 402, echo, "no credit (HTTP 402)"},
		{"forbidden", 403, echo, "access was refused (HTTP 403)"},
		{"not found", 404, echo, "check -base-url and -model (HTTP 404)"},
		{"limit", 429, echo, "limit was reached"},
		{"server error", 503, echo, "the provider failed; try again later (HTTP 503)"},
		{"teapot", 418, echo, "unexpected answer (HTTP 418)"},
		{"not JSON", 200, "<html>" + madeUpKey + "</html>", "not what this provider sends"},
		{"empty", 200, "", "not what this provider sends"},
		{"an array", 200, `[]`, "not what this provider sends"},
		{"an error inside a 200", 200, echo, "not what this provider sends"},
		{"the list is null", 200, `{"data":null}`, "not what this provider sends"},
		{"the list is a string", 200, `{"data":"` + madeUpKey + `"}`, "not what this provider sends"},
		{"a second document", 200, openAIList + echo, "not what this provider sends"},
		{"too large", 200, `{"data":["` + strings.Repeat("a", maxCheckBody) + `"]}`, "not what this provider sends"},
		{"a real list that also echoes", 200, `{"data":[{"id":"` + madeUpKey + `"}]}`, ""},
		{"an empty list", 200, `{"data":[]}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeProvider{}
			srv := httptest.NewServer(f.handler(c.status, nil, c.body))
			defer srv.Close()
			out, _, code := check(t, allKeys(madeUpKey), nil, "codex", "-model", "m", "-base-url", srv.URL)
			if c.want == "" {
				if code != 0 || out != "working\n" {
					t.Fatalf("code %d, stdout %q", code, out)
				}
				return
			}
			if code != 1 || !strings.HasPrefix(out, "not working: ") || !strings.Contains(out, c.want) || strings.Count(out, "\n") != 1 {
				t.Errorf("code %d, stdout %q, want a line with %q", code, out, c.want)
			}
			if len(f.requests()) != 1 {
				t.Errorf("%d requests, want one", len(f.requests()))
			}
		})
	}
}

// OpenRouter's key record is an object; anything else under a 200, the public
// list of models included, is not a working key.
func TestCredcheckOpenRouterAnswers(t *testing.T) {
	echo := `{"error":{"code":401,"message":"bad key ` + madeUpKey + `"}}`
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"refusal that echoes the key", 401, echo, "the credential was refused (HTTP 401)"},
		{"the list of models", 200, openAIList, "not what this provider sends"},
		{"null", 200, `{"data":null}`, "not what this provider sends"},
		{"a string", 200, `{"data":"` + madeUpKey + `"}`, "not what this provider sends"},
		{"an error inside a 200", 200, echo, "not what this provider sends"},
		{"a page", 200, "<html></html>", "not what this provider sends"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeProvider{}
			srv := httptest.NewServer(f.handler(c.status, nil, c.body))
			defer srv.Close()
			u, _ := url.Parse(srv.URL)
			out, _, code := check(t, allKeys(madeUpKey), toServer{f, u.Host}, "pi", "-model", "maker/m", "-base-url", "https://openrouter.ai/api/v1")
			if code != 1 || !strings.HasPrefix(out, "not working: ") || !strings.Contains(out, c.want) || strings.Count(out, "\n") != 1 {
				t.Errorf("code %d, stdout %q, want a line with %q", code, out, c.want)
			}
			if len(f.requests()) != 1 {
				t.Errorf("%d requests, want one", len(f.requests()))
			}
		})
	}
}

// A redirect is not followed: the other host must see nothing, least of all
// the key, which Go would forward in a header such as x-goog-api-key.
func TestCredcheckFollowsNoRedirect(t *testing.T) {
	for _, status := range []int{301, 302, 307, 308} {
		other := &fakeProvider{}
		elsewhere := httptest.NewServer(other.handler(200, nil, geminiList))
		f := &fakeProvider{}
		srv := httptest.NewServer(f.handler(status, map[string]string{"Location": elsewhere.URL + "/v1beta/models"}, ""))
		out, _, code := check(t, allKeys(madeUpKey), nil, "agy", "-model", "m", "-base-url", srv.URL)
		if code != 1 || !strings.Contains(out, "redirect") {
			t.Errorf("%d: code %d, stdout %q", status, code, out)
		}
		if n := len(other.requests()); n != 0 {
			t.Errorf("%d: the redirect was followed (%d requests)", status, n)
		}
		srv.Close()
		elsewhere.Close()
	}
	// A Location the client cannot parse is an error of its own, which holds
	// the header's text.
	f := &fakeProvider{}
	srv := httptest.NewServer(f.handler(302, map[string]string{"Location": "http://[::1]:namedport/" + madeUpKey}, ""))
	defer srv.Close()
	out, _, code := check(t, allKeys(madeUpKey), nil, "agy", "-model", "m", "-base-url", srv.URL)
	if code != 1 || !strings.HasPrefix(out, "not working: ") {
		t.Errorf("code %d, stdout %q", code, out)
	}
}

func TestCredcheckGivesUp(t *testing.T) {
	old := credTimeout
	credTimeout = 200 * time.Millisecond
	defer func() { credTimeout = old }()
	release := make(chan struct{})
	for name, h := range map[string]http.HandlerFunc{
		"no answer": func(http.ResponseWriter, *http.Request) { <-release },
		"half an answer": func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, `{"data":[`)
			w.(http.Flusher).Flush()
			<-release
		},
	} {
		srv := httptest.NewServer(h)
		out, _, code := check(t, allKeys(madeUpKey), nil, "codex", "-model", "m", "-base-url", srv.URL)
		if code != 1 || !strings.Contains(out, "no answer within 200ms") {
			t.Errorf("%s: code %d, stdout %q", name, code, out)
		}
		defer srv.Close()
	}
	close(release)
}

func TestCredcheckUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	out, _, code := check(t, allKeys(madeUpKey), nil, "codex", "-model", "m", "-base-url", srv.URL)
	if code != 1 || out != "not working: the request could not be sent or answered\n" {
		t.Errorf("code %d, stdout %q", code, out)
	}
}

// What the drivers refuse, the check refuses too, before anything is sent.
func TestCredcheckRefusesBeforeSending(t *testing.T) {
	f := &fakeProvider{}
	srv := httptest.NewServer(f.handler(200, nil, openAIList))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	rt := toServer{f, u.Host}
	for _, c := range []struct {
		name string
		key  string
		args []string
		want string
	}{
		{"no pi key", "", []string{"pi", "-model", "m"}, pi.KeyEnv + " is not set"},
		{"no agy key", "", []string{"agy", "-model", "m"}, agy.KeyEnv + " is not set"},
		{"no codex key", "", []string{"codex", "-model", "m", "-base-url", srv.URL}, codex.KeyEnv},
		{"no endpoint key", "", []string{"claude", "-model", "m", "-endpoint", "https://example.invalid"}, claudecode.EndpointKeyEnv + " is not set"},
		{"no plan token", "", []string{"claude", "-model", "m"}, claudecode.TokenEnv + " is not set"},
		{"token with a space", "made up token", []string{"claude", "-model", "m"}, "holds a space"},
		{"token as the model", madeUpKey, []string{"claude", "-model", madeUpKey}, "not a model id"},
		{"no plan model", madeUpKey, []string{"claude"}, "-model is required"},
		{"a flag for a model", madeUpKey, []string{"claude", "-model", "--bare"}, "not a model id"},
		{"no model", madeUpKey, []string{"pi", "-base-url", "https://example.invalid/v1"}, "-model is required"},
		{"no address", madeUpKey, []string{"pi", "-model", "m"}, "-base-url is required"},
		{"no address, Google protocol", madeUpKey, []string{"pi", "-model", "m", "-api", "google-generative-ai"}, "-base-url is required"},
		{"key with a newline", madeUpKey + "\n", []string{"pi", "-model", "m"}, "a pasted newline?"},
		{"short key", "abc", []string{"agy", "-model", "m"}, "shorter than"},
		{"key in the address", madeUpKey, []string{"pi", "-model", "m", "-base-url", "https://example.invalid/" + madeUpKey}, "goes in the environment only"},
		{"key in a query", madeUpKey, []string{"agy", "-model", "m", "-base-url", "https://example.invalid?key=" + madeUpKey}, "goes in the environment only"},
		{"query", madeUpKey, []string{"codex", "-model", "m", "-base-url", "https://example.invalid?x=1"}, "a key never goes in a URL"},
		{"plain http", madeUpKey, []string{"codex", "-model", "m", "-base-url", "http://example.invalid"}, "must be https"},
		{"plain http endpoint", madeUpKey, []string{"claude", "-model", "m", "-endpoint", "http://127.0.0.1:1"}, "only https"},
		{"unknown protocol", madeUpKey, []string{"pi", "-model", "m", "-api", "anthropic-messages", "-base-url", "https://example.invalid/v1"}, "no check is known"},
		{"no sign-in there", "", []string{"codex", "-model", "m", "-signin", t.TempDir()}, "no sign-in in"},
	} {
		out, _, code := check(t, vars(map[string]string{claudecode.TokenEnv: c.key, claudecode.EndpointKeyEnv: c.key,
			codex.KeyEnv: c.key, agy.KeyEnv: c.key, pi.KeyEnv: c.key}), rt, c.args...)
		if code != 1 || !strings.HasPrefix(out, "not working: ") || !strings.Contains(out, c.want) {
			t.Errorf("%s: code %d, stdout %q, want %q", c.name, code, out, c.want)
		}
	}
	if n := len(f.requests()) + len(f.wire); n != 0 {
		t.Errorf("%d requests were sent", n)
	}
}

// A key typed as an argument is not repeated back.
func TestCredcheckUsageEchoesNothing(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{madeUpKey},
		{"gemini", "-model", "m"},
		{"pi", "-" + madeUpKey},
		{"pi", "-key=" + madeUpKey},
		{"pi", "-model", "m", madeUpKey},
		{"codex", "-timeout", madeUpKey},
		{"agy", "-api", "x"},
	} {
		out, errOut, code := check(t, allKeys(madeUpKey), nil, args...)
		if code != 2 || out != "" || !strings.HasPrefix(errOut, "usage: agentprobe credcheck") {
			t.Errorf("%q: code %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
	// The command reaches it.
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"credcheck", "pi"}, allKeys(""), &out, &errOut); code != 1 || out.String() != "not working: "+pi.KeyEnv+" is not set\n" {
		t.Errorf("run: code %d, stdout %q, stderr %q", code, out.String(), errOut.String())
	}
}
