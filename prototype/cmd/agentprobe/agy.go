package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/agy"
	"synapseos/internal/probe/claudecode"
)

// runAgy is "agentprobe agy": the Antigravity CLI, sandboxed, asking for the
// model the flags name. It reaches a model in one of two ways: with a Gemini API
// key from the operator's environment (agy.KeyEnv), or on a plan sign-in the
// operator made into a folder -signin names. No flag takes a key.
func runAgy(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("agentprobe agy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	c := commonFlags(fs, "not supported: the Antigravity CLI has no turn limit, so -timeout alone bounds a turn")
	fs.Lookup("model").Usage = "model id, as `agy models` lists it (required)"
	baseURL := fs.String("base-url", "", "the Gemini API root, if not the CLI's own default; the key is sent there")
	signInDir := fs.String("signin", "", "--gemini_dir folder a plan sign-in was made into; its access token is copied, without the refresh token, for each task, and "+agy.KeyEnv+" is not read")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	maxTurnsSet := false
	fs.Visit(func(f *flag.Flag) { maxTurnsSet = maxTurnsSet || f.Name == "max-turns" })
	if maxTurnsSet {
		fmt.Fprintln(stderr, "agentprobe: -max-turns: the Antigravity CLI has no turn limit; -timeout alone bounds a turn")
		return 2
	}
	tasks, tiers, code := c.load(stderr)
	if code != 0 {
		return code
	}
	var auth agy.Auth
	var stale error
	if *signInDir != "" {
		s, err := agy.LoadSignIn(*signInDir)
		if err != nil {
			fmt.Fprintln(stderr, "agentprobe: -signin:", err)
			fmt.Fprint(stderr, agySignInHelp)
			return 2
		}
		auth.SignIn = s
		if stale = s.Fresh(time.Now(), c.timeout); stale != nil && !c.dryRun {
			fmt.Fprintln(stderr, "agentprobe: -signin:", stale)
			return 2
		}
	} else {
		auth.Key = getenv(agy.KeyEnv)
		if err := auth.Validate(); err != nil && (!c.dryRun || auth.Key != "") {
			fmt.Fprintf(stderr, "agentprobe: %v.\nExport a Gemini API key as %s; keep it out of files, the repository and shell history you share.\nTo run on a plan sign-in instead, give -signin (see internal/probe/agy/NOTES.md).\n", err, agy.KeyEnv)
			return 2
		}
	}
	provider := agy.Provider{BaseURL: *baseURL, Model: c.model}
	if err := provider.Validate(auth); err != nil {
		fmt.Fprintln(stderr, "agentprobe:", err)
		return 2
	}
	// A sign-in's tripwire reads the trace.
	c.strace = c.strace || auth.SignIn != nil
	s, code := c.host("agy", stderr)
	if code != 0 {
		return code
	}
	if s.net.Isolated() && provider.BaseURL != "" && onLoopback(provider.BaseURL) {
		fmt.Fprintln(stderr, "agentprobe: -base-url is on loopback, which in the isolated network is the sandbox's own; a server on this machine needs -net host")
		return 2
	}
	install, err := agy.ResolveInstall(ctx, s.bwrap)
	if err != nil {
		fmt.Fprintln(stderr, "agentprobe:", err)
		return 1
	}
	if code := c.checkVersion("agy", install.Version, nil, stderr); code != 0 {
		return code
	}
	if !c.dryRun {
		frozen, unfreeze, err := agy.Freeze(install.Exe)
		if err != nil {
			fmt.Fprintln(stderr, "agentprobe:", err)
			return 1
		}
		defer unfreeze()
		install.Exe = frozen
	}
	sb := agy.Sandbox{Bwrap: s.bwrap, Strace: s.strace, Prlimit: s.prlimit, Net: s.net, Install: install}
	r := agy.Runner{Sandbox: sb, Auth: auth, Provider: provider, TurnTimeout: c.timeout, RunID: s.runID, Out: s.out, Log: stderr}

	if c.dryRun {
		notes := netNotes(s.net)
		switch {
		case auth.SignIn != nil:
			notes = append(notes, "a copy of the sign-in's access token, without its refresh token, is handed to the CLI through a pipe that is gone once read; the sign-in tripwire stops the run after a turn in which a command reached for it")
			if stale != nil {
				notes = append(notes, "a real run would refuse to start: "+stale.Error())
			}
		case auth.Key == "":
			notes = append(notes, "no credential is configured; a real run would refuse to start")
		}
		comment := func(b []byte) string {
			return "\n#     " + strings.ReplaceAll(strings.TrimSpace(string(b)), "\n", "\n#     ")
		}
		files := []string{"/etc/hosts:" + comment(agy.Hosts())}
		if auth.SignIn == nil {
			files = append([]string{"settings.json in the state folder:" + comment(agy.Settings())}, files...)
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
		return dry(stdout, notes, agy.Redacted(sb.Env(auth, provider)), files, tasks, tiers, plan)
	}
	stop := func(err error) bool { return errors.Is(err, agy.ErrFatal) }
	return runTasks(ctx, c.stamp(r.RunTask), s.out, tasks, tiers, stop, stderr)
}

const agySignInHelp = `To sign in (once per run machine, in a terminal, into a folder used for nothing else):
  agy --gemini_dir=<folder>          (then sign in as it asks, and leave the CLI)
  agy --gemini_dir=<folder> models
then give -signin <folder>. See internal/probe/agy/NOTES.md, "Plan sign-in".
`
