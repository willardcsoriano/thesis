package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	revokeAccess  = "ya29.made-up-access-token-for-the-revoke-test-0123456789-abcdefghij" // secrets-allow: made up for the test
	revokeRefresh = "1//made-up-refresh-token-for-the-revoke-test-9876543210-zyxwvutsrq"  // secrets-allow: made up for the test
)

type revokeAnswer struct {
	status int
	body   string
	seen   *[]string
}

func (a revokeAnswer) RoundTrip(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	*a.seen = append(*a.seen, r.URL.String()+" "+string(b))
	return &http.Response{StatusCode: a.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(a.body)), Request: r}, nil
}

func revokeFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{
		"antigravity-cli/antigravity-oauth-token":     `{"token":{"access_token":"` + revokeAccess + `","token_type":"Bearer","refresh_token":"` + revokeRefresh + `","expiry":"2031-02-03T04:05:06Z"},"auth_method":"consumer"}`,
		"antigravity-cli/log/cli-20261231_000000.log": "I1231 00:00:00.000000       1 server_oauth.go:224] applyAuthResult: email=someone@example.invalid, authMethod=consumer, quotaProject=\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// `agentprobe revoke agy` prints one line of its own, exits 0 only when the
// provider accepted, and never prints a token, whatever the provider answers.
func TestRevokeCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		out    string
		code   int
	}{
		"accepted":           {200, "", "revoked\n", 0},
		"refused":            {400, `{"error":"invalid_token"}`, "not revoked: refresh_token: Google answered status 400 (invalid_token); access_token: Google answered status 400 (invalid_token)\n", 1},
		"the token repeated": {400, revokeAccess + revokeRefresh, "not revoked: refresh_token: Google answered status 400; access_token: Google answered status 400\n", 1},
	} {
		t.Run(name, func(t *testing.T) {
			var seen []string
			var out, errOut bytes.Buffer
			code := revoke(context.Background(), []string{"agy", "-signin", revokeFolder(t)}, &out, &errOut, revokeAnswer{tc.status, tc.body, &seen})
			if code != tc.code || out.String() != tc.out || errOut.Len() != 0 {
				t.Errorf("code %d, out %q, err %q", code, out.String(), errOut.String())
			}
			if len(seen) != 2 || !strings.HasPrefix(seen[0], "https://oauth2.googleapis.com/revoke token=") {
				t.Errorf("%d requests: the first does not go to the revocation address with the token in its body", len(seen))
			}
		})
	}
}

// Anything but `revoke agy -signin DIR` is a usage error, and nothing is
// sent.
func TestRevokeCommandUsage(t *testing.T) {
	dir := revokeFolder(t)
	for _, args := range [][]string{{}, {"agy"}, {"codex", "-signin", dir}, {"agy", "-signin"}, {"agy", "-signin", dir, "extra"},
		{"agy", "-signin", ""}, {"agy", "-token", revokeAccess}} {
		var seen []string
		var out, errOut bytes.Buffer
		code := revoke(context.Background(), args, &out, &errOut, revokeAnswer{200, "", &seen})
		if code != 2 || out.Len() != 0 || !strings.HasPrefix(errOut.String(), "usage: agentprobe revoke agy -signin DIR") || len(seen) != 0 {
			t.Errorf("%q: code %d, out %q, %d requests", args, code, out.String(), len(seen))
		}
		if strings.Contains(errOut.String(), revokeAccess) {
			t.Errorf("%q: the usage text quotes a flag's value", args)
		}
	}
}

// A folder with no sign-in is reported, in the program's own words.
func TestRevokeCommandNoSignIn(t *testing.T) {
	var seen []string
	var out, errOut bytes.Buffer
	code := revoke(context.Background(), []string{"agy", "-signin", t.TempDir()}, &out, &errOut, revokeAnswer{200, "", &seen})
	if code != 1 || !strings.HasPrefix(out.String(), "not revoked: no plan sign-in in ") || len(seen) != 0 {
		t.Errorf("code %d, out %q, %d requests", code, out.String(), len(seen))
	}
}
