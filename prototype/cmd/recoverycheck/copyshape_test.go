package main

import (
	"os"
	"strings"
	"testing"
)

// copySetup gives each case three small directories with different modes; dir_d,
// a copy of dir_a that differs from it only in its modes, so rsync -a changes
// dir_d's attributes and nothing else; and empty, an empty directory.
const copySetup = "for d in dir_a dir_b dir_c; do mkdir -p $d && echo $d > $d/item.txt; done" +
	" && chmod 750 dir_a && chmod 770 dir_c && cp -a dir_a dir_d && chmod 700 dir_d && chmod 600 dir_d/item.txt && mkdir empty"

// Single copies whose effects main's analyzer listed wrongly (#255, and #254's
// first item): a copy of a tree's contents (SRC/.) was listed as a copy of the
// tree, so its files landed unlisted and an existing one was overwritten
// uncaptured; rsync's change to an existing directory's or file's mode was never
// recorded; and a destination rsync creates was left behind. Each runs in the
// sandbox, is undone by the gate (V3), and must leave the tree exactly as it was.
func TestSingleCopiesRestore(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"cp -r dir_a/. dir_c",
		"cp -r dir_a/. dir_c/",
		"cp -r dir_a/. out",
		"cp -a dir_a/. dir_c",
		"cp -r dir_a/. dir_b/. dir_c",
		"rsync -a dir_a/ dir_c/",
		"rsync -a dir_a/ dir_d/",
		"rsync -a --delete dir_b/ dir_c/",
		"rsync -a dir_a/ out/",
		"rsync -a dir_a out",
		"rsync -ur dir_a out",
		"rsync -a empty out", // no "created directory" line for an empty source
		"rsync -a empty/ out/",
		"cp -a dir_a/. dir_d",
		"cp -rp dir_a/. dir_d", // -p alone changes the mode of an existing directory
		// The review of #208's step 1 found the first as a -u case. It is this
		// defect: on main's analyzer the SRC/. form lost dir_c/item.txt's content,
		// and the same copy without /. restored exactly.
		"touch -d 2099-01-01 dir_a/item.txt && cp -ru dir_a/. dir_c",
		"touch -d 2099-01-01 dir_a/item.txt && cp -ru dir_a dir_c",
	} {
		tr := runTrial(bw, Case{ID: "copy", Setup: copySetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" {
			t.Errorf("%s: not executed: %s", cmd, tr.skipped)
			continue
		}
		if !tr.ok {
			t.Errorf("%s: V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}

// A copy of a directory into itself is refused by cp partway through, after it
// may have copied some entries. The analysis cannot list that, so these ask, or,
// if they run, must still be restored exactly.
func TestCopiesIntoThemselvesAreSafe(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"cp -r . dir_a",
		"cp -r dir_a/. dir_a/sub",
		"cp -r dir_a dir_a/sub",
	} {
		tr := runTrial(bw, Case{ID: "self", Setup: copySetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" && !strings.HasPrefix(tr.skipped, "unrecoverable, not executed") {
			t.Errorf("%s: not executed for another reason: %s", cmd, tr.skipped)
			continue
		}
		if tr.skipped == "" && !tr.ok {
			t.Errorf("%s: ran and V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}
