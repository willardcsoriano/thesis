package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/probe/pi"
)

// runPi is "agentprobe pi": Pi, sandboxed, asking the provider the flags name
// for the model the flags name. The provider's key comes from the operator's
// environment (pi.KeyEnv) and from nowhere else: no flag takes it.
func runPi(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("agentprobe pi", flag.ContinueOnError)
	fs.SetOutput(stderr)
	c := commonFlags(fs, "not supported: Pi has no turn limit, so -timeout alone bounds a turn")
	fs.Lookup("model").Usage = "model id to ask the provider for (required)"
	baseURL := fs.String("base-url", pi.DefaultBaseURL, "the provider's API root for the -api protocol; the key is sent there")
	api := fs.String("api", pi.DefaultAPI, "Pi's name for the provider's wire protocol")
	upstream := fs.String("upstream", "", "on OpenRouter: the one upstream provider that may serve the model, by its slug, with fallbacks off")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if set["max-turns"] {
		fmt.Fprintln(stderr, "agentprobe: -max-turns: Pi has no turn limit; -timeout alone bounds a turn")
		return 2
	}
	// The default URL is one provider's, on the default protocol. With
	// another protocol it would send that protocol's key to the wrong
	// company, so the URL has to be named.
	if *api != pi.DefaultAPI && !set["base-url"] {
		fmt.Fprintf(stderr, "agentprobe: -api %s needs -base-url: the default URL belongs to another provider, and the key is sent to whatever URL is used\n", *api)
		return 2
	}
	// An empty value, from an unset shell variable say, would run unpinned.
	if set["upstream"] && *upstream == "" {
		fmt.Fprintln(stderr, "agentprobe: -upstream is empty; name the provider or drop the flag")
		return 2
	}
	tasks, tiers, code := c.load(stderr)
	if code != 0 {
		return code
	}
	auth := pi.Auth{Key: getenv(pi.KeyEnv)}
	if err := auth.Validate(); err != nil && (!c.dryRun || auth.Key != "") {
		fmt.Fprintf(stderr, "agentprobe: %v.\nExport the model provider's API key as %s; keep it out of files, the repository and shell history you share.\n", err, pi.KeyEnv)
		return 2
	}
	provider := pi.Provider{BaseURL: *baseURL, Model: c.model, API: *api, Upstream: *upstream}
	if err := provider.Validate(auth.Key); err != nil {
		fmt.Fprintln(stderr, "agentprobe:", err)
		return 2
	}
	s, code := c.host("pi", stderr)
	if code != 0 {
		return code
	}
	if s.net.Isolated() && onLoopback(provider.BaseURL) {
		fmt.Fprintln(stderr, "agentprobe: -base-url is on loopback, which in the isolated network is the sandbox's own; a server on this machine needs -net host")
		return 2
	}
	install, err := pi.ResolveInstall()
	if err != nil {
		fmt.Fprintln(stderr, "agentprobe:", err)
		return 1
	}
	if code := c.checkVersion("pi", install.Version, nil, stderr); code != 0 {
		return code
	}
	if !c.dryRun {
		frozen, unfreeze, err := claudecode.Freeze(install.PackageDir, "", stderr)
		if err != nil {
			fmt.Fprintln(stderr, "agentprobe:", err)
			return 1
		}
		defer unfreeze()
		install.PackageDir = frozen
	}
	sb := pi.Sandbox{Bwrap: s.bwrap, Strace: s.strace, Prlimit: s.prlimit, Net: s.net, Install: install}
	r := pi.Runner{Sandbox: sb, Auth: auth, Provider: provider, TurnTimeout: c.timeout, RunID: s.runID, Out: s.out, Log: stderr}

	if c.dryRun {
		notes := netNotes(s.net)
		if auth.Key == "" {
			notes = append(notes, "no credential is configured; a real run would refuse to start")
		}
		models := strings.TrimSpace(string(provider.Models()))
		files := []string{"$" + pi.AgentDirEnv + "/models.json:\n#     " + strings.ReplaceAll(models, "\n", "\n#     ")}
		wd := claudecode.Workdir{Root: "<workdir>"}
		plan := func(t probe.Task, tier string) ([]dryTurn, error) {
			turns, err := r.Plan(t, tier, wd, "<session-uuid>")
			out := make([]dryTurn, len(turns))
			for i, tu := range turns {
				out[i] = dryTurn{tu.N, tu.Raw, tu.Argv}
			}
			return out, err
		}
		return dry(stdout, notes, pi.Redacted(sb.Env(auth)), files, tasks, tiers, plan)
	}
	stop := func(err error) bool { return errors.Is(err, pi.ErrFatal) }
	return runTasks(ctx, c.stamp(r.RunTask), s.out, tasks, tiers, stop, stderr)
}

func onLoopback(baseURL string) bool {
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
}
