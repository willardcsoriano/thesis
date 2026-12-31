package probe

import "fmt"

// StatusReason says in this program's own words why a model request came back
// with the given HTTP status. A credential check prints it in place of
// anything the provider sent, which can repeat the credential.
func StatusReason(status int) string {
	var why string
	switch {
	case status == 400:
		why = "the request was refused; check the key, -model and -base-url"
	case status == 401:
		why = "the credential was refused"
	case status == 402:
		why = "the account has no credit"
	case status == 403:
		why = "access was refused"
	case status == 404:
		why = "nothing is at that address; check -base-url and -model"
	case status == 429:
		why = "a rate or usage limit was reached; wait and try again"
	case status >= 300 && status < 400:
		why = "the answer was a redirect, which is not followed: the credential would go with it"
	case status >= 500:
		why = "the provider failed; try again later"
	default:
		why = "an unexpected answer"
	}
	return fmt.Sprintf("%s (HTTP %d)", why, status)
}
