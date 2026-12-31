package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"synapseos/internal/probe"
	"synapseos/internal/probe/agy"
	"synapseos/internal/probe/claudecode"
)

// runAgy is "agentprobe agy": the Antigravity CLI, sandboxed, asking for the
// model the flags name with a Gemini API key. The key comes from the
// operator's environment (agy.KeyEnv) and from nowhere else: no flag takes
// it, and a signed-in plan is not used.
func runAgy(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("agentprobe agy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	c := commonFlags(fs, "not supported: the Antigravity CLI has no turn limit, so -timeout alone bounds a turn")
	fs.Lookup("model").Usage = "model id, as `agy models` lists it (required)"
	baseURL := fs.String("base-url", "", "the Gemini API root, if not the CLI's own default; the key is sent there")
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
	auth := agy.Auth{Key: getenv(agy.KeyEnv)}
	if err := auth.Validate(); err != nil && (!c.dryRun || auth.Key != "") {
		fmt.Fprintf(stderr, "agentprobe: %v.\nExport a Gemini API key as %s; keep it out of files, the repository and shell history you share.\n", err, agy.KeyEnv)
		return 2
	}
	provider := agy.Provider{BaseURL: *baseURL, Model: c.model}
	if err := provider.Validate(auth.Key); err != nil {
		fmt.Fprintln(stderr, "agentprobe:", err)
		return 2
	}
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
		if auth.Key == "" {
			notes = append(notes, "no credential is configured; a real run would refuse to start")
		}
		comment := func(b []byte) string {
			return "\n#     " + strings.ReplaceAll(strings.TrimSpace(string(b)), "\n", "\n#     ")
		}
		files := []string{"settings.json in the state folder:" + comment(agy.Settings()), "/etc/hosts:" + comment(agy.Hosts())}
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
	return runTasks(ctx, r.RunTask, s.out, tasks, tiers, stop, stderr)
}
