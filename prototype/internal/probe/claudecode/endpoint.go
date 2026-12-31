package claudecode

import (
	"fmt"
	"net/url"
	"strings"
)

// Another provider's Anthropic-compatible endpoint (NOTES.md, "Another
// provider's endpoint"). The CLI is pointed at it through its own
// variables, and is then given no Anthropic credential at all.
const (
	// EndpointKeyEnv is the variable agentprobe reads the endpoint's
	// credential from, in the operator's environment only. It is not one
	// of the CLI's own names on purpose: ANTHROPIC_AUTH_TOKEN exported in
	// the operator's shell would redirect every `claude` run from it.
	EndpointKeyEnv = "AGENTPROBE_ENDPOINT_KEY"
	// BaseURLEnv overrides the CLI's API endpoint.
	BaseURLEnv = "ANTHROPIC_BASE_URL"
	// AuthTokenEnv is sent by the CLI as "Authorization: Bearer <value>".
	// It outranks every other credential the CLI knows.
	AuthTokenEnv = "ANTHROPIC_AUTH_TOKEN"
)

// MainModelEnvs name the model for the main loop and for the aliases a
// session can start on or switch to; SmallModelEnvs name it for background
// work and subagents. All are set, so that the CLI never falls back to a
// Claude model name of its own, which a provider may accept and answer
// with a model the record would not show.
var (
	MainModelEnvs  = []string{"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL"}
	SmallModelEnvs = []string{"ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_SMALL_FAST_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL"}
)

// secretEnvs are the variables whose value is a credential.
var secretEnvs = []string{TokenEnv, AuthTokenEnv}

// Endpoint is another provider's Anthropic-compatible endpoint. The zero
// value means none: the CLI talks to Anthropic with the token.
type Endpoint struct {
	BaseURL    string // https URL of the endpoint; goes in BaseURLEnv and in every record
	Key        string // the provider's credential; only ever placed in the child's environment
	SmallModel string // model id for background work and subagents; empty means the run's model
}

// Set reports whether an endpoint was given.
func (e Endpoint) Set() bool { return e != Endpoint{} }

// Check refuses an endpoint a run must not start with. The URL is kept in
// every record, so it may hold nothing but a scheme, a host and a path: a
// credential in it (user:pass@, ?key=) would be written to disk unredacted.
// It must be https, because the CLI sends the credential to it in a header.
// model is the run's model, which an endpoint cannot do without: the CLI's
// default is a Claude model name.
func (e Endpoint) Check(model string) error {
	// No refusal quotes the URL or the parser's message, which repeats
	// it: a URL that is refused may be one that holds a credential.
	u, err := url.Parse(e.BaseURL)
	switch {
	case e.BaseURL == "":
		return fmt.Errorf("an endpoint needs its base URL")
	case err != nil:
		return fmt.Errorf("the endpoint URL cannot be parsed")
	case u.User != nil:
		return fmt.Errorf("endpoint URL must not carry a user or password; the credential comes from %s", EndpointKeyEnv)
	case u.RawQuery != "" || u.ForceQuery || strings.Contains(e.BaseURL, "#"):
		return fmt.Errorf("endpoint URL must not carry a query or a fragment; it is written to every record")
	case strings.Contains(e.BaseURL, " "): // the parser has refused every control character
		return fmt.Errorf("endpoint URL holds a space")
	case u.Scheme != "https":
		return fmt.Errorf("endpoint URL: only https is accepted, since the credential is sent to it")
	case u.Hostname() == "":
		return fmt.Errorf("endpoint URL has no host")
	}
	if e.Key == "" {
		return fmt.Errorf("%s is not set", EndpointKeyEnv)
	}
	if len(e.Key) < minSecret {
		// A shorter value would not be redacted (NewRedactor).
		return fmt.Errorf("%s is shorter than %d bytes, which is not a credential this driver can keep out of its files", EndpointKeyEnv, minSecret)
	}
	if strings.Contains(e.BaseURL, e.Key) {
		return fmt.Errorf("endpoint URL holds the value of %s", EndpointKeyEnv)
	}
	if model == "" {
		return fmt.Errorf("an endpoint needs a model: without one the CLI asks for a Claude model by name")
	}
	for _, m := range []string{model, e.SmallModel} {
		if strings.ContainsFunc(m, func(r rune) bool { return r < ' ' || r == 0x7f }) {
			return fmt.Errorf("model %q holds a control character", m)
		}
	}
	return nil
}

// small is the model for background work and subagents.
func (e Endpoint) small(model string) string {
	if e.SmallModel != "" {
		return e.SmallModel
	}
	return model
}

// EndpointEnv is the CLI's whole environment when it talks to e: the same
// as Env, with e's URL, credential and model names in place of the token.
// The Anthropic token is not passed, so it can reach neither the provider
// nor the agent.
func (s Sandbox) EndpointEnv(e Endpoint, model string) []string {
	env := append(s.baseEnv(), BaseURLEnv+"="+e.BaseURL, AuthTokenEnv+"="+e.Key)
	for _, k := range MainModelEnvs {
		env = append(env, k+"="+model)
	}
	for _, k := range SmallModelEnvs {
		env = append(env, k+"="+e.small(model))
	}
	return env
}
