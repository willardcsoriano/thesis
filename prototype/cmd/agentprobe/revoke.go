package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"

	"synapseos/internal/probe/agy"
)

const revokeUsage = `usage: agentprobe revoke agy -signin DIR

Asks Google to cancel the plan sign-in in DIR (the folder the Antigravity CLI
was signed in with as --gemini_dir) and prints "revoked" or
"not revoked: <reason>". No token is printed.
`

// revoke cancels an arm's plan sign-in at its provider. Its output is one line
// in this program's own words. rt carries the HTTP requests; nil is the
// default.
func revoke(ctx context.Context, args []string, stdout, stderr io.Writer, rt http.RoundTripper) int {
	usageError := func() int {
		fmt.Fprint(stderr, revokeUsage)
		return 2
	}
	if len(args) == 0 || args[0] != "agy" {
		return usageError()
	}
	fs := flag.NewFlagSet("revoke agy", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	signin := fs.String("signin", "", "")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 || *signin == "" {
		return usageError()
	}
	if err := agy.Revoke(ctx, *signin, rt); err != nil {
		fmt.Fprintf(stdout, "not revoked: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "revoked")
	return 0
}
