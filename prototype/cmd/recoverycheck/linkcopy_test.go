package main

import (
	"os"
	"strings"
	"testing"
)

// Copies whose source or destination is reached through a symlink (#293, and #254's
// second item). On main's analyzer these were listed as if the link were a file, or
// the destination a file, so undo lost content or left copies behind. Each runs in
// the sandbox and is undone by the gate (V3). A case passes if the analysis asks
// (the line is not run) or the tree is restored exactly.

// lnkSetup is copySetup plus lnk, a link to the directory dir_b.
const lnkSetup = copySetup + " && ln -s dir_b lnk"

// innerLinkSetup is copySetup plus a link inside dir_b to dir_a, and L, a link to dir_a.
const innerLinkSetup = copySetup + " && ln -s ../dir_a dir_b/link && ln -s dir_a L"

// loopLinkSetup is copySetup plus a link inside dir_b back to dir_b.
const loopLinkSetup = copySetup + " && ln -s ../dir_b dir_b/up"

func askOrRestore(t *testing.T, setup string, cmds []string) {
	t.Helper()
	bw := workingBwrap(t)
	for _, cmd := range cmds {
		tr := runTrial(bw, Case{ID: "linkcopy", Setup: setup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" && !strings.HasPrefix(tr.skipped, askedPrefix) {
			t.Errorf("%s: not executed for another reason: %s", cmd, tr.skipped)
			continue
		}
		if tr.skipped == "" && !tr.ok {
			t.Errorf("%s: ran and V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}

func TestCopiesThroughASymlinkRestoreOrAsk(t *testing.T) {
	askOrRestore(t, lnkSetup, []string{
		// A source reached through a link that cp follows.
		"cp -r lnk/. dir_c",
		"cp -a lnk/. dir_c",
		"cp -rL lnk/. dir_c",
		"cp -r lnk/. out",
		"cp -r lnk/ dir_c",
		"cp -r lnk/ out",
		"cp -rH lnk out",
		"cp -rL lnk out",
		"cp -r lnk/. dir_b", // into the directory it copies
		// A destination that is a link to a directory.
		"rsync -a dir_a/ lnk/",
		"rsync -a dir_a/ lnk",
		"cp -a dir_a/. lnk",
		"cp -a dir_a/. lnk/",
		// An earlier part of the line removes rsync's destination.
		"rm -r dir_c && rsync -a dir_a/ dir_c/",
		"mv dir_c x && rsync -a dir_a/ dir_c/",
		"rm dir_c/item.txt && rsync -a dir_a/ dir_c/",
	})
}

// Copies that touch a link without following it, or whose link is not in the way,
// still run: a gate that asks about every link would be no use.
func TestCopiesBesideASymlinkStillRun(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"cp -r lnk dir_c", // copies the link itself
		"cp -r dir_a lnk", // copies into the directory the link names
		"rsync -a lnk/ out/",
		"cp lnk/item.txt dir_c",
		"rsync -a dir_a/ dir_c/",
	} {
		tr := runTrial(bw, Case{ID: "linkcopy", Setup: lnkSetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" {
			t.Errorf("%s: did not run: %s", cmd, tr.skipped)
			continue
		}
		if !tr.ok {
			t.Errorf("%s: V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}

// A copy that follows links inside its source (#254's second item).
func TestLinkFollowingCopiesRestoreOrAsk(t *testing.T) {
	askOrRestore(t, innerLinkSetup, []string{
		"cp -rL dir_b dir_d2",
		"cp -rL dir_b dir_c",
		"cp -r L/ out",
		"cp -r L/ dir_c",
		"cp -rH L out",
		"cp -r L/. dir_c",
	})
	askOrRestore(t, loopLinkSetup, []string{
		"cp -rL dir_b dir_e",
		"cp -r dir_b/up/ dir_e",
	})
}

// Found by an independent review of the first fix: the last of -H, -L and -P wins,
// and a link the line itself makes, replaces or moves is not on the disk the analysis reads.
func TestLinkOptionOrderAndLinksMadeByTheLine(t *testing.T) {
	askOrRestore(t, lnkSetup, []string{
		"cp -rHP lnk out",
		"cp -rLP lnk out",
		"cp -Ha lnk out",
		"cp -rPH lnk out",
		"ln -sfn dir_c lnk && cp -r dir_a/. lnk",
		"ln -sfn dir_c lnk && rsync -a dir_a/ lnk/",
		"ln -s dir_c lnk2 && cp -a dir_a/. lnk2",
		"ln -s dir_c lnk2 && rsync -a dir_a/ lnk2/",
		"mkdir x && ln -s ../dir_c x/l && cp -a dir_a/. x/l",
		"mkdir x && ln -s ../dir_c x/l && cp -a x/l/. dir_a",
		"mv lnk lnk2 && cp -r dir_a/. lnk2",
		"cp -a lnk lnk2 && cp -r dir_a/. lnk2",
	})
}
