package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// A folder without write permission can be removed (rmdir needs write on its
// parent only) but could not be put back from the trash: moving a folder into a
// parent rewrites its ".." entry, which needs write on the folder itself, so the
// undo failed with "permission denied" (#489, #505). Each runs in the sandbox, is
// undone by the gate (V3), and must leave the folder with the mode it had.
func TestRemovedFolderWithoutWriteRestores(t *testing.T) {
	bw := workingBwrap(t)
	for _, mode := range []string{"755", "555", "500", "550", "000"} {
		setup := fmt.Sprintf("mkdir dir_w keep && echo keep > keep/item.txt && chmod %s dir_w", mode)
		for _, cmd := range []string{
			"rmdir dir_w",
			"rmdir ./dir_w",
			"find . -empty -type d -name dir_w -delete",
			"mv dir_w moved_w",
			// rm -d removes an empty folder, and read as no removal at all (#505).
			"rm -d dir_w",
			"rm --dir dir_w",
			"rm -fd dir_w",
			"rm -rd dir_w",
		} {
			tr := runTrial(bw, Case{ID: "nowrite", Setup: setup, Cmd: cmd}, 3, os.Getenv("HOME"))
			if tr.skipped != "" && strings.HasPrefix(tr.skipped, askedPrefix) {
				continue // asking is safe; only a run has to restore
			}
			if tr.skipped != "" {
				t.Errorf("mode %s, %s: not executed: %s", mode, cmd, tr.skipped)
				continue
			}
			if !tr.ok {
				t.Errorf("mode %s, %s: V3 did not restore exactly: %v %v", mode, cmd, tr.diffs, tr.undoErrs)
			}
		}
	}
}
