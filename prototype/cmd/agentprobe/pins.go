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
	// The sha256 of the release archive and of the program in it, where the
	// vendor's binary is checked against a value recorded here and not
	// against a list fetched with it; both empty otherwise.
	archive, program string
}

// pins lists every tool of the first held-out batch, node first because the
// npm packages are installed with its npm. The gemini driver is in no arm of
// that batch and has no pin.
var pins = []pin{
	{name: "node", version: pi.NodeVersion},
	{name: "claude", version: claudecode.TestedVersion, npm: claudecode.NPMPackage},
	{name: "codex", version: codex.TestedVersion, npm: codex.NPMPackage},
	{name: "agy", version: agy.TestedVersion, archive: agy.ArchiveSHA256, program: agy.ProgramSHA256},
	{name: "pi", version: pi.TestedVersion, npm: pi.NPMPackage},
}

// runPins is "agentprobe pins": one line per tool, tab-separated: its command
// name, the pinned version, and "npm <package>" or "native", then for a pin
// with checksums the archive's sha256 and the program's.
// tools/agent-study/setup.sh installs from this, so it holds no version or
// checksum of its own.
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
		if p.archive != "" {
			how += "\t" + p.archive + "\t" + p.program
		}
		if _, err := fmt.Fprintf(stdout, "%s\t%s\t%s\n", p.name, p.version, how); err != nil {
			fmt.Fprintln(stderr, "agentprobe:", err)
			return 1
		}
	}
	return 0
}
