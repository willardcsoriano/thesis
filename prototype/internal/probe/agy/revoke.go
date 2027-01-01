package agy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// RevokeURL is where Google takes an OAuth token back
// (https://developers.google.com/identity/protocols/oauth2/native-app, "Token
// revocation", read 2026-12-31): the token as a form parameter, 200 when it is
// revoked, 400 with an error code when not. The page says an access token
// takes the token that renews it with it, and that the effect can take some
// time. Not tried against Google.
const RevokeURL = "https://oauth2.googleapis.com/revoke"

// revokeTimeout bounds one request.
const revokeTimeout = 30 * time.Second

// errorCode is the shape of the short code an OAuth error answer carries. Only
// a match is ever shown: the rest of an answer is the provider's text.
var errorCode = regexp.MustCompile(`^[a-z_]{1,40}$`)

// Revoke asks Google to cancel the plan sign-in in the operator's folder: the
// token that renews it, where the folder holds one, and the access token. It
// returns nil when Google accepted either. Its errors are in its own words and
// a status and an OAuth error code at most, never a token or anything else
// Google sent. A redirect is not followed, so the tokens go to RevokeURL's
// host and nowhere else. rt carries the requests; nil is the default.
func Revoke(ctx context.Context, dir string, rt http.RoundTripper) error {
	s, err := LoadSignIn(dir)
	if err != nil {
		return err
	}
	client := &http.Client{
		Transport: rt,
		Timeout:   revokeTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var refused []string
	revoked := false
	for _, t := range s.revocable {
		why, err := revokeOne(ctx, client, t.value)
		switch {
		case err != nil:
			refused = append(refused, t.name+": "+err.Error())
		case why != "":
			refused = append(refused, t.name+": "+why)
		default:
			revoked = true
		}
	}
	if !revoked {
		return errors.New(strings.Join(refused, "; "))
	}
	return nil
}

// revokeOne sends one token. why says how Google refused it, "" when it did
// not.
func revokeOne(ctx context.Context, client *http.Client, token string) (why string, err error) {
	body := strings.NewReader(url.Values{"token": {token}}.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, RevokeURL, body)
	if err != nil {
		return "", errors.New("the request could not be built")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		// A transport error quotes the URL, which holds no token, and a cause
		// that is this machine's; neither is the provider's text.
		var ue *url.Error
		if errors.As(err, &ue) {
			if ue.Timeout() {
				return "", errors.New("no answer in time")
			}
		}
		return "", errors.New("the request did not reach Google")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return "", nil
	}
	why = fmt.Sprintf("Google answered status %d", resp.StatusCode)
	var answer struct {
		Error string `json:"error"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if json.Unmarshal(b, &answer) == nil && errorCode.MatchString(answer.Error) {
		why += " (" + answer.Error + ")"
	}
	return why, nil
}
