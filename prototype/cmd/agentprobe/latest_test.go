package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// answers is the release data a stand-in serves: by path, what each tool's
// newest version is said to be. newest gives every tool its pin.
func newestAnswers(t *testing.T) map[string]string {
	t.Helper()
	answers := map[string]string{}
	for _, p := range pins {
		switch {
		case p.npm != "":
			answers["/npm/"+p.npm+"/latest"] = `{"name":"x","version":"` + p.version + `"}`
		case p.releases != "":
			answers["/gh/repos/"+p.releases+"/releases/latest"] = `{"tag_name":"` + p.version + `"}`
		}
	}
	// The four tools of the study, and not Node.
	if len(answers) != 4 {
		t.Fatalf("%d tools are asked about, want 4: %v", len(answers), answers)
	}
	return answers
}

// runLatest is "agentprobe pins -latest" against a stand-in that serves
// answers and, for a path it has none for, what other does.
func runLatest(t *testing.T, answers map[string]string, other http.HandlerFunc) (int, map[string][]string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.Header.Get("User-Agent") != "version-check" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("request: %s %s %v", r.Method, r.URL, r.Header)
		}
		if body, ok := answers[r.URL.Path]; ok {
			_, _ = w.Write([]byte(body))
			return
		}
		if other == nil {
			http.NotFound(w, r)
			return
		}
		other(w, r)
	}))
	t.Cleanup(server.Close)
	npm, github := npmRegistry, githubAPI
	t.Cleanup(func() { npmRegistry, githubAPI = npm, github })
	npmRegistry, githubAPI = server.URL+"/npm", server.URL+"/gh"

	var out, errOut strings.Builder
	code := run(context.Background(), []string{"pins", "-latest"}, func(string) string { return "" }, &out, &errOut)
	if errOut.Len() != 0 {
		t.Errorf("stderr: %s", errOut.String())
	}
	if strings.ContainsAny(out.String(), "\x1b\r") {
		t.Errorf("a control character reached the output: %q", out.String())
	}
	lines := map[string][]string{}
	for _, line := range strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			t.Fatalf("not four tab-separated fields: %q", line)
		}
		lines[f[0]] = f[1:]
	}
	if len(lines) != 4 {
		t.Fatalf("%d tools reported, want 4:\n%s", len(lines), out.String())
	}
	return code, lines
}

func TestPinsLatestAllNewest(t *testing.T) {
	code, lines := runLatest(t, newestAnswers(t), nil)
	if code != 0 {
		t.Errorf("exit %d: %v", code, lines)
	}
	for name, f := range lines {
		if f[0] != f[1] || f[2] != "newest" {
			t.Errorf("%s: %v", name, f)
		}
	}
}

// One tool that is not the newest, or that cannot be looked up, fails the
// check, and the others are still reported.
func TestPinsLatestFails(t *testing.T) {
	var codexPath, agyPath, agyPin, codexPin string
	for _, p := range pins {
		switch p.name {
		case "codex":
			codexPath, codexPin = "/npm/"+p.npm+"/latest", p.version
		case "agy":
			agyPath, agyPin = "/gh/repos/"+p.releases+"/releases/latest", p.version
		}
	}
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}
	for name, c := range map[string]struct {
		tool, path, body string
		other            http.HandlerFunc // for the path taken out, when body is ""
		newest, state    string
	}{
		"a newer release":  {tool: "agy", path: agyPath, body: `{"tag_name":"999.0.0"}`, newest: "999.0.0", state: "differs"},
		"an older release": {tool: "codex", path: codexPath, body: `{"version":"0.0.1"}`, newest: "0.0.1", state: "differs"},
		"the pin with a v": {tool: "agy", path: agyPath, body: `{"tag_name":"v` + agyPin + `"}`, state: "lookup failed"},
		"a pre-release":    {tool: "codex", path: codexPath, body: `{"version":"` + codexPin + `-alpha.1"}`, state: "lookup failed"},
		"not found":        {tool: "agy", path: agyPath, state: "lookup failed: status 404"},
		"rate limited":     {tool: "agy", path: agyPath, other: status(http.StatusForbidden), state: "lookup failed: status 403"},
		"a server error":   {tool: "codex", path: codexPath, other: status(http.StatusBadGateway), state: "lookup failed: status 502"},
		"a redirect": {tool: "agy", path: agyPath, other: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusMovedPermanently)
		}, state: "lookup failed: status 301"},
		"not JSON":               {tool: "codex", path: codexPath, body: `<html>`, state: "lookup failed: the answer is not a JSON object"},
		"a list":                 {tool: "agy", path: agyPath, body: `[{"tag_name":"` + agyPin + `"}]`, state: "lookup failed: the answer is not a JSON object"},
		"cut short":              {tool: "codex", path: codexPath, body: `{"version":"` + codexPin, state: "lookup failed"},
		"null":                   {tool: "codex", path: codexPath, body: `null`, state: "lookup failed"},
		"no field":               {tool: "codex", path: codexPath, body: `{"name":"x"}`, state: "lookup failed"},
		"a number":               {tool: "codex", path: codexPath, body: `{"version":1}`, state: "lookup failed"},
		"empty":                  {tool: "agy", path: agyPath, body: `{"tag_name":""}`, state: "lookup failed"},
		"a terminal escape":      {tool: "agy", path: agyPath, body: `{"tag_name":"\u001b[2K\r` + agyPin + `"}`, state: "lookup failed"},
		"a newline after it":     {tool: "agy", path: agyPath, body: `{"tag_name":"` + agyPin + `\n"}`, state: "lookup failed"},
		"a line of its own":      {tool: "codex", path: codexPath, body: `{"version":"1\ncodex\t1\t1\tnewest"}`, state: "lookup failed"},
		"very long":              {tool: "codex", path: codexPath, body: `{"version":"` + strings.Repeat("1", 10000) + `"}`, state: "lookup failed"},
		"too large":              {tool: "codex", path: codexPath, body: `{"version":"` + codexPin + `","x":"` + strings.Repeat("y", latestLimit) + `"}`, state: "lookup failed: the answer is too large"},
		"the connection dropped": {tool: "agy", path: agyPath, other: func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, state: "lookup failed"},
	} {
		t.Run(name, func(t *testing.T) {
			answers := newestAnswers(t)
			delete(answers, c.path)
			if c.body != "" {
				answers[c.path] = c.body
			}
			code, lines := runLatest(t, answers, c.other)
			if code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			for tool, f := range lines {
				if tool != c.tool {
					if f[2] != "newest" {
						t.Errorf("%s: %v", tool, f)
					}
					continue
				}
				newest := c.newest
				if newest == "" {
					newest = "-"
				}
				if f[1] != newest || !strings.HasPrefix(f[2], c.state) || len(f[2]) > 400 {
					t.Errorf("%s: %q, want %q %q", tool, f, newest, c.state)
				}
			}
		})
	}
}

// A registry that cannot be reached is a failed check, not a passed one.
func TestPinsLatestUnreachable(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	npm, github := npmRegistry, githubAPI
	t.Cleanup(func() { npmRegistry, githubAPI = npm, github })
	npmRegistry, githubAPI = server.URL, server.URL
	var out, errOut strings.Builder
	code := run(context.Background(), []string{"pins", "-latest"}, func(string) string { return "" }, &out, &errOut)
	if code != 1 || strings.Count(out.String(), "\tlookup failed: ") != 4 {
		t.Errorf("exit %d:\n%s", code, out.String())
	}
}
