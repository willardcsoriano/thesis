package pi

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// Pi runs the calls of one model reply concurrently unless a called tool asks
// to run alone, and has no flag or setting for it. The replay needs the order
// the calls ran in, so the driver loads one extension that registers Pi's own
// bash, write and edit again with that request (NOTES.md, "Order of concurrent
// calls"). Args names it with -e, which loads under --no-extensions.
//
// The file is written into a folder of the task's workdir that the sandbox
// mounts read-only, beside the two folders the agent can write, so no turn can
// change what a later one loads.

//go:embed sequential_tools.js
var sequentialTools []byte

const (
	extDir  = "ext" // in the workdir
	toolExt = toolRoot + "/ext"
	extName = "sequential_tools.js"
	extFile = toolExt + "/" + extName // inside the sandbox
)

func writeExtension(w claudecode.Workdir) error {
	dir := filepath.Join(w.Root, extDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, extName), sequentialTools, 0o400)
}

// overlappedReplies counts the replies in one turn's records that call a tool
// the extension registers and yet ran calls at the same time: the extension
// did not take effect for them. A reply that only reads may overlap.
func overlappedReplies(recs []probe.Record) int {
	changes, overlapped := map[int]bool{}, map[int]bool{}
	for _, r := range recs {
		switch strings.TrimPrefix(r.Kind, NotRun) {
		case probe.KindBash, "write", "edit":
			changes[r.Reply] = true
		}
		if r.Alone != nil && !*r.Alone {
			overlapped[r.Reply] = true
		}
	}
	n := 0
	for reply := range overlapped {
		if changes[reply] {
			n++
		}
	}
	return n
}
