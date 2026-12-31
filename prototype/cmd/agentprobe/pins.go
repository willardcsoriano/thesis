package main

import (
	"fmt"
	"io"

	"synapseos/internal/probe/agy"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/probe/codex"
	"synapseos/internal/probe/pi"
)

// pin is one tool the study machine installs, at the version its driver was
// checked on. name is the command the driver finds on PATH.
type pin struct {
	name, version string
	npm           string // the npm package to install; empty for a vendor's own binary
}

// pins lists every tool of the first held-out batch, node first because the
// npm packages are installed with its npm. The gemini driver is in no arm of
// that batch and has no pin.
var pins = []pin{
	{name: "node", version: pi.NodeVersion},
	{name: "claude", version: claudecode.TestedVersion, npm: claudecode.NPMPackage},
	{name: "codex", version: codex.TestedVersion, npm: codex.NPMPackage},
	{name: "agy", version: agy.TestedVersion},
	{name: "pi", version: pi.TestedVersion, npm: pi.NPMPackage},
}

// runPins is "agentprobe pins": one line per tool, tab-separated: its command
// name, the pinned version, and "npm <package>" or "native".
// tools/agent-study/setup.sh installs from this, so it holds no version of
// its own.
func runPins(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "agentprobe: pins takes no argument")
		return 2
	}
	for _, p := range pins {
		how := "native"
		if p.npm != "" {
			how = "npm " + p.npm
		}
		if _, err := fmt.Fprintf(stdout, "%s\t%s\t%s\n", p.name, p.version, how); err != nil {
			fmt.Fprintln(stderr, "agentprobe:", err)
			return 1
		}
	}
	return 0
}
