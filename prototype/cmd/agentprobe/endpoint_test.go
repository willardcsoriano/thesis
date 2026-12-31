package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"synapseos/internal/oracle"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

// Made-up values: no test sends anything to the host named.
const (
	endpointURL = "https://api.provider.invalid/anthropic"
	endpointKey = "sk-endpoint-SECRET-TEST"  // secrets-allow: made up for the test
	oauthSecret = "sk-ant-oat01-SECRET-TEST" // secrets-allow: made up for the test
)

// With -endpoint the planned run points the CLI at the endpoint with the
// credential from the operator's environment, names the model for every
// role, passes no Anthropic token even when one is set, and prints neither
// secret. It runs nothing.
func TestEndpointDryRun(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	fakeInstalls(t)
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"claude", "-tasks", suite, "-tiers", "technical", "-dry-run", "-out", t.TempDir(),
		"-endpoint", endpointURL, "-model", "other-model[1m]", "-endpoint-small-model", "other-small"},
		env(map[string]string{claudecode.EndpointKeyEnv: endpointKey, claudecode.TokenEnv: oauthSecret}), &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	s := out.String()
	for _, secret := range []string{endpointKey, oauthSecret} {
		if strings.Contains(s, secret) || strings.Contains(errb.String(), secret) {
			t.Fatalf("the dry run printed a credential (%s...)", secret[:10])
		}
	}
	want := []string{
		"#   " + claudecode.BaseURLEnv + "=" + endpointURL + "\n",
		"#   " + claudecode.AuthTokenEnv + "=<redacted>\n",
		"model requests go to " + endpointURL + ", not to Anthropic",
		"--model 'other-model[1m]'",
	}
	for _, k := range claudecode.MainModelEnvs {
		want = append(want, "#   "+k+"=other-model[1m]\n")
	}
	for _, k := range claudecode.SmallModelEnvs {
		want = append(want, "#   "+k+"=other-small\n")
	}
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("dry run lacks %q:\n%s", w, s)
		}
	}
	if strings.Contains(s, claudecode.TokenEnv) {
		t.Errorf("an endpoint run names the Anthropic token variable in its environment:\n%s", s)
	}
}

// A dry run needs no credential, says a real run would refuse, and still
// checks everything else about the endpoint.
func TestEndpointDryRunWithoutKey(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	fakeInstalls(t)
	var out, errb bytes.Buffer
	args := []string{"claude", "-tasks", suite, "-tiers", "technical", "-dry-run", "-out", t.TempDir(), "-endpoint", endpointURL, "-model", "m"}
	if code := run(context.Background(), args, env(nil), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), claudecode.EndpointKeyEnv+" is not set; a real run would refuse to start") {
		t.Errorf("no note about the missing credential:\n%s", out.String())
	}
	out.Reset()
	args[len(args)-3] = "http://api.provider.invalid/"
	if code := run(context.Background(), args, env(nil), &out, &errb); code != 2 || out.Len() != 0 {
		t.Errorf("a dry run accepted a plain-http endpoint: exit %d\n%s", code, out.String())
	}
}

// A real run is refused, before anything is looked up or created, when the
// endpoint, its credential or its model is missing or unsafe. The refusal
// never prints the credential.
func TestEndpointRefusals(t *testing.T) {
	// A CLI that cannot run: were a refusal ever missing, the run that
	// followed would fail at once and never start the operator's real CLI.
	fakeInstalls(t)
	key := map[string]string{claudecode.EndpointKeyEnv: endpointKey}
	cases := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"no credential", []string{"-endpoint", endpointURL, "-model", "m"}, nil, claudecode.EndpointKeyEnv + " is not set"},
		{"the token is no substitute", []string{"-endpoint", endpointURL, "-model", "m"}, map[string]string{claudecode.TokenEnv: oauthSecret}, claudecode.EndpointKeyEnv + " is not set"},
		{"no model", []string{"-endpoint", endpointURL}, key, "needs a model"},
		{"plain http", []string{"-endpoint", "http://api.provider.invalid/", "-model", "m"}, key, "only https"},
		{"credential in the URL", []string{"-endpoint", "https://u:" + endpointKey + "@api.provider.invalid/", "-model", "m"}, key, "must not carry a user or password"},
		{"query", []string{"-endpoint", "https://api.provider.invalid/?key=" + endpointKey, "-model", "m"}, key, "query"},
		{"short credential", []string{"-endpoint", endpointURL, "-model", "m"}, map[string]string{claudecode.EndpointKeyEnv: "abc"}, "shorter than"},
		{"small model alone", []string{"-endpoint-small-model", "s", "-model", "m"}, map[string]string{claudecode.TokenEnv: oauthSecret}, "-endpoint-small-model needs -endpoint"},
	}
	for _, c := range cases {
		out := t.TempDir()
		var stdout, errb bytes.Buffer
		code := run(context.Background(), append([]string{"claude", "-tasks", suite, "-out", out}, c.args...), env(c.env), &stdout, &errb)
		if code != 2 {
			t.Errorf("%s: exit %d, want 2: %s", c.name, code, errb.String())
		}
		if !strings.Contains(errb.String(), c.want) {
			t.Errorf("%s: the refusal lacks %q:\n%s", c.name, c.want, errb.String())
		}
		for _, secret := range []string{endpointKey, oauthSecret} {
			if strings.Contains(errb.String()+stdout.String(), secret) {
				t.Errorf("%s: the refusal prints a credential", c.name)
			}
		}
		if entries, _ := os.ReadDir(out); len(entries) != 0 {
			t.Errorf("%s: a refused run created %d entries under -out", c.name, len(entries))
		}
	}
	// The first two say how to supply the credential.
	var stdout, errb bytes.Buffer
	run(context.Background(), []string{"claude", "-tasks", suite, "-out", t.TempDir(), "-endpoint", endpointURL, "-model", "m"}, env(nil), &stdout, &errb)
	if !strings.Contains(errb.String(), "export "+claudecode.EndpointKeyEnv+"=") || !strings.Contains(errb.String(), "revoke the key") {
		t.Errorf("no help on supplying the credential:\n%s", errb.String())
	}
}

// Without -endpoint nothing changes: the token is required and no endpoint
// variable is in the environment, even when the endpoint's key is set.
func TestNoEndpointLeavesTheTokenRunAlone(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	fakeInstalls(t)
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"claude", "-tasks", suite, "-tiers", "technical", "-dry-run", "-out", t.TempDir()},
		env(map[string]string{claudecode.EndpointKeyEnv: endpointKey, claudecode.TokenEnv: oauthSecret}), &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	s := out.String()
	for _, k := range append(append([]string{claudecode.BaseURLEnv, claudecode.AuthTokenEnv}, claudecode.MainModelEnvs...), claudecode.SmallModelEnvs...) {
		if strings.Contains(s, k+"=") {
			t.Errorf("a token run sets %s:\n%s", k, s)
		}
	}
	if !strings.Contains(s, claudecode.TokenEnv+"=<redacted>") || strings.Contains(s+errb.String(), endpointKey) || strings.Contains(s+errb.String(), oauthSecret) {
		t.Errorf("the token run's environment changed, or a credential was printed:\n%s", s)
	}
}
