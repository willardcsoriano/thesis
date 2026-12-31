package main

import (
	"context"
	"fmt"
	"io"

	"synapseos/internal/probe"
)

// pinned is the version of a tool its driver was checked on, from pins.
func pinned(name string) string {
	for _, p := range pins {
		if p.name == name {
			return p.version
		}
	}
	return ""
}

// checkVersion keeps a batch on the version its driver was checked on: a
// batch on another one is not the batch the study names. installed is what the
// named tool says it is, or why it could not be asked. -allow-version runs
// another version on purpose, for checking the driver against it, and marks
// the run's records. It returns the exit status to stop with, or 0: a dry run
// runs nothing, so it says the same and goes on.
func (c *common) checkVersion(name, installed string, asked error, stderr io.Writer) int {
	want := pinned(name)
	switch {
	case asked != nil:
		fmt.Fprintf(stderr, "agentprobe: the installed %s does not say its version, so it cannot be compared with %s, the one its driver was checked on: %v\n", name, want, asked)
	case c.allowVersion != "" && c.allowVersion != installed:
		fmt.Fprintf(stderr, "agentprobe: -allow-version %s is not the installed version: %s %s is installed and its driver was checked on %s (`%s` lists every tool's version)\n", c.allowVersion, name, installed, want, setupCheck)
	case installed == want:
		return 0
	case c.allowVersion != "":
		c.unpinned = installed
		fmt.Fprintf(stderr, "agentprobe: -allow-version: running %s %s, though its driver was checked on %s only; the run's records say so\n", name, installed, want)
		return 0
	default:
		fmt.Fprintf(stderr, "agentprobe: %s %s is installed, but its driver was checked on %s and no batch is run on another version (`%s` lists every tool's version)\n", name, installed, want, setupCheck)
	}
	if c.dryRun {
		return 0
	}
	return 1
}

const setupCheck = "bash tools/agent-study/setup.sh check"

// stamp marks a task's records with the version -allow-version let through.
func (c *common) stamp(run taskFunc) taskFunc {
	if c.unpinned == "" {
		return run
	}
	return func(ctx context.Context, t probe.Task, tier string) ([]probe.Record, error) {
		recs, err := run(ctx, t, tier)
		for i := range recs {
			recs[i].AllowedVersion = c.unpinned
		}
		return recs, err
	}
}
