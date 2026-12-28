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

// Found by the review of #446. ln -n replaces a link to a directory only when it is
// written without a trailing "/" or "/."; written with one it names the directory,
// and the new link goes inside it over the file there.
func TestLnNoDereferenceOnADirectorySpellingRestoresOrAsks(t *testing.T) {
	askOrRestore(t, lnkSetup+" && echo top > a.txt && echo precious > dir_b/a.txt", []string{
		"ln -sfn a.txt lnk/",
		"ln -sfn ../a.txt lnk/.",
		"ln -snf a.txt lnk/",
		"ln -sf --no-dereference a.txt lnk/",
		"ln -sfn a.txt ./lnk/",
		"ln -sfn a.txt lnk",
	})
}

// Found by the review of #446: cp and GNU tools read an unambiguous prefix of a long
// option as that option, so --no-deref is --no-dereference.
func TestAbbreviatedLongOptionsRestoreOrAsk(t *testing.T) {
	askOrRestore(t, lnkSetup+" && echo dir_b > dir_b/item.txt", []string{
		"cp -rL --no-deref lnk out",
		"cp -rL --no-dere lnk out",
		"cp -rH --no-d lnk out",
		"cp -r --dereference --no-deref lnk out",
		"cp -rL --arch lnk out",
		"cp -rH --archiv lnk out",
		"cp -r --no- lnk out",
	})
}

// Found by the review of #446: a copy into a link to a directory is recorded under
// the directory, so a later part naming the copied files by the link's name looked
// for them where they are not, and its changes were neither captured nor asked about.
func TestLaterPartsThroughALinkCopiedIntoRestoreOrAsk(t *testing.T) {
	askOrRestore(t, lnkSetup+" && echo top > a.txt && echo bee > b.txt && echo onlya > dir_a/only.txt", []string{
		"cp -r dir_a/. lnk && cp lnk/only.txt a.txt",
		"cp -r dir_a/. lnk && mv lnk/only.txt a.txt",
		"cp -r dir_a/. lnk/ && mv lnk/only.txt a.txt",
		"cp -r dir_a/. lnk/ ; mv lnk/only.txt a.txt",
		"cp -r dir_a/. lnk && cd lnk && mv only.txt ../a.txt",
		"rsync -a dir_a/ lnk/ && mv lnk/only.txt a.txt",
		"rsync -a a.txt lnk && mv lnk/a.txt b.txt",
		"rsync -a a.txt lnk/ && mv lnk/a.txt b.txt",
	})
}

// The word after -S or --suffix is the backup suffix, however it is spelled: it
// must not be read as an option, or the file named by it is overwritten unlisted
// (#446).
func TestBackupSuffixThatLooksLikeAnOption(t *testing.T) {
	for _, suffix := range []string{"--par", "--parents", "--no-clob", "--arch"} {
		setup := "mkdir bsrc bout && echo new > bsrc/a.txt && echo precious > bout/a.txt && echo keep > bout/a.txt" + suffix
		askOrRestore(t, setup, []string{
			"cp -b -S " + suffix + " bsrc/a.txt bout",
			"cp -b --suffix " + suffix + " bsrc/a.txt bout",
			"cp -b --suffix=" + suffix + " bsrc/a.txt bout",
			"cp -bS " + suffix + " bsrc/a.txt bout",
			"cp -S" + suffix + " bsrc/a.txt bout",
			"mv --suffix " + suffix + " bsrc/a.txt bout",
		})
	}
}

// Two spellings of one backup option override each other in line order, and a bare
// --backup takes back no value given before it.
func TestTheLastBackupOptionWins(t *testing.T) {
	suffixes := "mkdir bsrc bout && echo new > bsrc/a.txt && echo precious > bout/a.txt && echo keep > bout/a.txt.two"
	askOrRestore(t, suffixes, []string{
		"cp -b -S .one --suffix=.two bsrc/a.txt bout",
		"mv -b -S .one --suffix=.two bsrc/a.txt bout",
		"cp -S.one --suffix=.two bsrc/a.txt bout",
		"mv -S .one --suffix .two bsrc/a.txt bout",
	})
	controls := "mkdir bsrc bout && echo new > bsrc/a.txt && echo precious > bout/a.txt && echo keep > bout/a.txt~ && echo v > bout/a.txt.~1~"
	askOrRestore(t, controls, []string{
		"cp --backup=simple --backup bsrc/a.txt bout",
		"mv --backup=simple --backup bsrc/a.txt bout",
	})
	// cp and mv use ~ for a suffix they cannot use.
	fallback := "mkdir bsrc bout && echo new > bsrc/a.txt && echo precious > bout/a.txt && echo keep > bout/a.txt~"
	askOrRestore(t, fallback, []string{
		"cp -b -S '' bsrc/a.txt bout",
		"mv -b --suffix=x/y bsrc/a.txt bout",
	})
}
