package codex

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// The installed CLI on a made-up plan sign-in: Check is nil when the turn
// finishes, having asked the model once.
func TestRealCLICheckSignInAsksOnce(t *testing.T) {
	r, requests, ok := realRunner(t)
	if !ok {
		return
	}
	r.testAPI = strings.TrimSuffix(r.Provider.BaseURL, "/v1")
	r.Provider.BaseURL, r.Auth = "", Auth{SignIn: testSignIn(t)}
	if err := r.Check(context.Background()); err != nil {
		t.Fatalf("Check = %v", err)
	}
	asked := 0
	for _, e := range requestLog(t, requests) {
		path := e["path"].(string)
		t.Log(e["method"], path)
		// The CLI first tries a WebSocket (a GET), which this endpoint
		// refuses; the model is asked by the POST.
		if e["method"] == "POST" && strings.HasSuffix(path, "/responses") {
			asked++
		}
	}
	if asked != 1 {
		t.Errorf("%d model requests, want one", asked)
	}
}

// A refused request is reported in this program's words, whatever the
// endpoint said.
func TestRealCLICheckSignInRefused(t *testing.T) {
	r, _, ok := realRunner(t)
	if !ok {
		return
	}
	const echoed = "words-only-the-endpoint-said"
	for _, c := range []struct {
		status int
		want   []string // any of these
	}{
		{401, []string{"authentication failed", "credential was refused"}},
		{429, []string{"limit was reached"}},
		{500, []string{"the provider failed"}},
	} {
		signIn := testSignIn(t)
		var mu sync.Mutex
		asked := 0
		// The sandbox shares this process's network namespace, loopback alone.
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			io.Copy(io.Discard, req.Body)
			// A GET is the WebSocket the CLI tries first: a 401 or a 429
			// there ends the turn before any POST.
			if strings.HasSuffix(req.URL.Path, "/responses") {
				mu.Lock()
				asked++
				mu.Unlock()
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(c.status)
			io.WriteString(w, `{"error":{"code":"made_up","message":"`+echoed+" "+req.Header.Get("Authorization")+`"}}`)
		}))
		r.testAPI = srv.URL
		r.Provider.BaseURL, r.Auth = "", Auth{SignIn: signIn}
		err := r.Check(context.Background())
		srv.Close()
		mu.Lock()
		n := asked
		mu.Unlock()
		t.Logf("status %d: %d requests for the model, Check = %v", c.status, n, err)
		found := false
		for _, w := range c.want {
			found = found || err != nil && strings.Contains(err.Error(), w)
		}
		if !found {
			t.Errorf("status %d: Check = %v, want one of %q", c.status, err, c.want)
			continue
		}
		for _, s := range append(signIn.secrets, echoed) {
			if s != "" && strings.Contains(err.Error(), s) {
				t.Errorf("status %d: the error holds what the endpoint sent", c.status)
			}
		}
		if n == 0 {
			t.Errorf("status %d: the model was never asked, so this shows nothing", c.status)
		}
	}
}
