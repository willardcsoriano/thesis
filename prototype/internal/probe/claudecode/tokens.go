package claudecode

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

// What of a plan sign-in's tokens the drivers that use one give the Redactor.

// Piece is the length of the pieces a long secret is also listed in, and the
// length a secret has before the Redactor masks runs of it (Fragment). The
// pieces serve what matches a listed secret exactly, such as the command lines
// probe.Tripwire quotes.
const Piece = 32

// Pieces cuts a secret of at least 2*Piece bytes into the pieces to redact.
func Pieces(s string) []string {
	var out []string
	if len(s) < 2*Piece {
		return nil
	}
	for i := 0; i+Piece <= len(s); i += Piece {
		out = append(out, s[i:i+Piece])
	}
	return append(out, s[len(s)-Piece:])
}

// JWTClaims reads the claims of a JSON web token without checking its
// signature. The error never quotes the token.
func JWTClaims(tok string) (map[string]any, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil, errors.New("not a JSON web token")
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	var m map[string]any
	if err != nil || json.Unmarshal(b, &m) != nil {
		return nil, errors.New("not a JSON web token")
	}
	return m, nil
}

// TokenSecrets is what of one token must not reach disk: the token, each of
// its dot-separated parts (an agent can cut them apart), fixed-size pieces of
// it (strace keeps only the start of a long argument, and a CLI cuts long
// output), and, when it is a JSON web token, the identifying claims an agent
// could decode: e-mail addresses and ids.
func TokenSecrets(tok string) []string {
	out := append([]string{tok}, strings.Split(tok, ".")...)
	out = append(out, Pieces(tok)...)
	claims, err := JWTClaims(tok)
	if err != nil {
		return out
	}
	var walk func(key string, v any)
	walk = func(key string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, y := range x {
				walk(k, y)
			}
		case []any:
			for _, y := range x {
				walk(key, y)
			}
		case string:
			if strings.Contains(x, "@") || strings.HasSuffix(key, "_id") {
				out = append(out, x)
			}
		}
	}
	walk("", claims)
	return out
}
