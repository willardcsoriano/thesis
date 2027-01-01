package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/probe/codex"
)

// runCodex is "agentprobe codex": the Codex CLI, sandboxed. It reaches a model
// in one of two ways: a provider the flags name, with that provider's key from
// the operator's environment (codex.KeyEnv), or a plan sign-in the operator
// made into a folder -signin names. No flag takes a key.
func runCodex(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("agentprobe codex", flag.ContinueOnError)
	fs.SetOutput(stderr)
	c := commonFlags(fs, "not supported: Codex has no turn limit, so -timeout alone bounds a turn")
	fs.Lookup("model").Usage = "model id to ask for (required)"
	baseURL := fs.String("base-url", "", "with a provider key: the provider's Responses API root (https); the key is sent there")
	signInDir := fs.String("signin", "", "CODEX_HOME folder a plan sign-in was made into; its auth.json is copied, without the refresh token, for each task, and "+codex.KeyEnv+" is not read")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	maxTurnsSet := false
	fs.Visit(func(f *flag.Flag) { maxTurnsSet = maxTurnsSet || f.Name == "max-turns" })
	if maxTurnsSet {
		fmt.Fprintln(stderr, "agentprobe: -max-turns: Codex has no turn limit; -timeout alone bounds a turn")
		return 2
	}
	tasks, tiers, code := c.load(stderr)
	if code != 0 {
		return code
	}
	var auth codex.Auth
	var stale error
	if *signInDir != "" {
		s, err := codex.LoadSignIn(*signInDir)
		if err != nil {
			fmt.Fprintln(stderr, "agentprobe: -signin:", err)
			fmt.Fprint(stderr, codexSignInHelp)
			return 2
		}
		auth.SignIn = s
		if stale = s.Fresh(time.Now(), c.timeout); stale != nil && !c.dryRun {
			fmt.Fprintln(stderr, "agentprobe: -signin:", stale)
			return 2
		}
	} else {
		auth.Key = getenv(codex.KeyEnv)
		if err := auth.Validate(); err != nil && (!c.dryRun || auth.Key != "") {
			fmt.Fprintf(stderr, "agentprobe: %v.\n", err)
			fmt.Fprint(stderr, codexKeyHelp)
			return 2
		}
		if *baseURL == "" {
			fmt.Fprintln(stderr, "agentprobe: -base-url is required with a provider key (or give -signin)")
			return 2
		}
	}
	provider := codex.Provider{BaseURL: *baseURL, Model: c.model}
	if err := provider.Validate(auth); err != nil {
		fmt.Fprintln(stderr, "agentprobe:", err)
		return 2
	}
	// A sign-in's tripwire reads the trace.
	c.strace = c.strace || auth.SignIn != nil
	s, code := c.host("codex", stderr)
	if code != 0 {
		return code
	}
	if s.net.Isolated() && provider.BaseURL != "" && onLoopback(provider.BaseURL) {
		fmt.Fprintln(stderr, "agentprobe: -base-url is on loopback, which in the isolated network is the sandbox's own; a server on this machine needs -net host")
		return 2
	}
	install, err := codex.ResolveInstall()
	if err != nil {
		fmt.Fprintln(stderr, "agentprobe:", err)
		return 1
	}
	if code := c.checkVersion("codex", install.Version, nil, stderr); code != 0 {
		return code
	}
	if !c.dryRun {
		frozen, unfreeze, err := claudecode.Freeze(install.Dir, "", stderr)
		if err != nil {
			fmt.Fprintln(stderr, "agentprobe:", err)
			return 1
		}
		defer unfreeze()
		install.Dir = frozen
	}
	sb := codex.Sandbox{Bwrap: s.bwrap, Strace: s.strace, Prlimit: s.prlimit, Net: s.net, Install: install}
	r := codex.Runner{Sandbox: sb, Auth: auth, Provider: provider, TurnTimeout: c.timeout, RunID: s.runID, Out: s.out, Log: stderr}

	if c.dryRun {
		notes := netNotes(s.net)
		switch {
		case auth.SignIn != nil:
			notes = append(notes, "a copy of the sign-in's auth.json, without its refresh token, is written to each task's CODEX_HOME; the agent's commands can read it, and the sign-in tripwire stops the run after a turn in which one did")
			if stale != nil {
				notes = append(notes, "a real run would refuse to start: "+stale.Error())
			}
		case auth.Key == "":
			notes = append(notes, codex.KeyEnv+" is not set; a real run would refuse to start")
		}
		wd := claudecode.Workdir{Root: "<workdir>"}
		plan := func(t probe.Task, tier string) ([]dryTurn, error) {
			turns, err := r.Plan(t, tier, wd)
			out := make([]dryTurn, len(turns))
			for i, tu := range turns {
				out[i] = dryTurn{tu.N, tu.Raw, tu.Argv}
			}
			return out, err
		}
		return dry(stdout, notes, codex.Redacted(sb.Env(auth)), nil, tasks, tiers, plan)
	}
	// A refused credential or a used-up plan would repeat for every task.
	stop := func(err error) bool { return errors.Is(err, codex.ErrFatal) }
	return runTasks(ctx, c.stamp(r.RunTask), s.out, tasks, tiers, stop, stderr)
}

const codexKeyHelp = `To run with a provider key:
  1. Make a key for this study alone at the provider, with a small balance.
  2. In the shell you will run agentprobe from, run:  export ` + codex.KeyEnv + `=<the key>
     Keep it out of files, the repository and shell history files you share.
  3. Run this agentprobe command again with -base-url and -model, and revoke the key
     when the batch is done: the agent can read the credential it runs with.
To run on a plan sign-in instead, give -signin (see internal/probe/codex/NOTES.md).
`

const codexSignInHelp = `To sign in (once per run machine, in a terminal, into a folder used for nothing else):
  CODEX_HOME=<folder> codex -c 'cli_auth_credentials_store="file"' login --device-auth
then give -signin <folder>. See internal/probe/codex/NOTES.md, "Signing in".
`
