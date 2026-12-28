package main

import (
	"os"
	"testing"
)

// rmdirSetup adds an empty directory, and one holding an empty directory,
// and symd, which holds only a link, beside plain dir_a with its single file.
const rmdirSetup = nestingSetup + " && mkdir -p emptyd dir_x/sub symd && ln -s ../dir_a/item.txt symd/s"

// rmdir decides whether a directory is empty by what is on disk, which a line that
// changed the directory earlier has made untrue (#258). A line that empties, fills
// or makes a directory either restores exactly or asks, whichever way rmdir goes.
func TestRmdirOfADirectoryTheLineChangedRestoresExactly(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		// A directory the line made and removed again.
		"mkdir -p n/m && rmdir n/m n",
		// A directory the line emptied: rmdir then removes it.
		"rm dir_a/item.txt && rmdir dir_a",
		"mv dir_a/item.txt x && rmdir dir_a",
		"rmdir dir_x/sub dir_x",
		// A directory the line filled: rmdir fails and changes nothing.
		"touch emptyd/x && rmdir emptyd",
		"mkdir z && touch z/x && rmdir z",
		// Neighbours that never change what rmdir sees.
		"rmdir emptyd",
		"rm symd/s && rmdir symd",
		"mv symd/s . && rmdir symd",
		"rmdir dir_a",
		"mkdir z && rmdir z",
	} {
		tr := runTrial(bw, Case{ID: "rmdir", Setup: rmdirSetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" {
			t.Errorf("%s: not executed: %s", cmd, tr.skipped)
			continue
		}
		if !tr.ok {
			t.Errorf("%s: V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}

// What the analysis cannot decide it asks about: a removal that may not have run, a
// directory made some other way than mkdir, a listing that fails, and rmdir -p,
// whose removed parents are never recorded.
func TestRmdirItCannotDecideIsNotExecuted(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"mkdir L2 && rmdir L2 && ln -s dir_a L2 && cp L2/* dir_c",
		// Another thing made where the line removed a directory asks (#552).
		"mkdir L2 && rmdir L2 && ln -s dir_a L2",
		"mkdir L2 && rmdir L2 && touch L2",
		"rm dir_a/item.txt ; rmdir dir_a",
		"rm dir_a/item.txt || rmdir dir_a",
		"cp -r dir_a dir_n && rm dir_n/item.txt && rmdir dir_n",
		"mv emptyd em2 && rmdir em2",
		"rmdir -p dir_x/sub",
		"rmdir --parent dir_x/sub",
		"false && touch emptyd/x ; rmdir emptyd",
		"[ -e nofile ] && touch emptyd/x ; rmdir emptyd",
		"if [ -e nofile ]; then touch emptyd/x; fi; rmdir emptyd",
		"rm symd/s ; rmdir symd",
		"rmdir --parents emptyd",
		// A folder moved twice shows nothing under its new name, so the last move
		// would overwrite a file unrecorded; removing a folder the line made asks
		// for it (#258).
		"mkdir n && mv dir_b n/ && mv n/dir_b k && rmdir n; mv k/item.txt dir_c/item.txt",
		"mkdir n && mv dir_b n/ && mv n/dir_b k && mkdir m && rmdir m; mv dir_c/item.txt k/item.txt",
	} {
		c := Case{ID: "rmdir", Setup: rmdirSetup, Cmd: cmd}
		for variant := 1; variant <= 3; variant++ {
			mustAsk(t, bw, c, variant)
		}
	}
}
