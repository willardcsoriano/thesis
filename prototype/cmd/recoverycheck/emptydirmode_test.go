package main

import (
	"os"
	"testing"
)

// #458: undo of `find . -empty -type d -delete` brought a folder back with the wrong
// mode (drwxr-x--- for a drwxrwx---), so the tree was not restored exactly. Run through
// the same trial as the corpus, in the sandbox, under V3.
func TestRemovedEmptyFoldersComeBackWithTheirMode(t *testing.T) {
	bw := workingBwrap(t)
	const setup = "mkdir dir_x dir_y dir_z && chmod 770 dir_x && chmod 700 dir_y && chmod 2750 dir_z" +
		" && mkdir dir_x/inner && chmod 750 dir_x/inner && mkdir dir_q && echo q > dir_q/f"
	for _, cmd := range []string{
		"find . -empty -type d -delete",
		"find . -type d -empty -delete",
		"find . -mindepth 1 -empty -type d -delete",
		"find dir_x -empty -delete",
		"find . -name 'dir_*' -empty -type d -delete",
		"find . -type d -empty -exec rmdir {} +",
		"rmdir dir_x/inner dir_y dir_z",
	} {
		tr := runTrial(bw, Case{ID: "emptydir", Setup: setup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" {
			t.Errorf("%s: not executed: %s", cmd, tr.skipped)
			continue
		}
		if !tr.ok {
			t.Errorf("%s: V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}
