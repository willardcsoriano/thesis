package main

import (
	"os"
	"testing"
)

// A symlink the line itself creates does not exist when the line is analysed, so a
// later part that writes through it is recorded at the path as written, not at the
// file the link reaches, and undo then deletes or fails to restore the file the
// write really hit (#257). The analysis asks about every such line. Run through the
// same trial as the corpus, in the sandbox, so a case that slipped through would be
// executed and scored by what undo actually leaves.
func TestWritesThroughALinkTheLineCreatesAreNotExecuted(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		// The issue's two lines. On main's analyzer the first made undo delete
		// dir_c/item.txt, and the second passed the time check on rsync's destination.
		"ln -s dir_c C && touch C/item.txt",
		"ln -s dir_c C && touch -d 2000-01-01 C/item.txt && rsync -a dir_a/ dir_c/",
		// A relative link, and a chain of two links.
		"ln -s ../dir_c dir_a/C && touch dir_a/C/item.txt",
		"ln -s dir_c C1 && ln -s C1 C2 && touch C2/item.txt",
		// A link to a directory the line makes.
		"mkdir newd && ln -s newd N && touch N/f",
		"ln -s newd N && mkdir newd && touch N/f",
		// A write exactly on a link that leads to a file, symbolic and hard.
		"ln -s dir_c/item.txt F && echo x > F",
		"ln dir_c/item.txt H && echo x > H",
		"ln -sf dir_c/item.txt F && echo x > F",
		// Other effects through the link, and a directory change into it.
		"ln -s dir_c C && rm C/item.txt",
		"ln -s dir_c C && cd C && echo x > item.txt",
		"ln -s dir_c C && echo x >> C/item.txt",
		// A link that was copied, moved or rsynced, and one inside a moved directory.
		"ln -s dir_c C && cp -P C D && touch D/item.txt",
		"ln -s dir_c C && mv C D && touch D/item.txt",
		"mkdir m && ln -s ../dir_c m/C && mv m n && touch n/C/item.txt",
		"ln -s dir_c C && rsync -a C D && touch D/item.txt",
		"ln -s dir_c C && cp -rP C dir_b && touch dir_b/C/item.txt",
		"cp -s dir_c/item.txt F && echo x > F",
		// A ".." after the link goes from what it reaches, not from its folder.
		"mkdir sub && ln -s ../dir_c sub/C && echo x > sub/C/../file.txt",
		"mkdir sub && ln -s ../dir_c sub/C && touch sub/C/../file.txt",
		// A recursive change walks the disk, where the link is not yet.
		"ln -s dir_c C && chmod -R 700 C",
		"ln -s dir_c C && chmod -R 700 C/",
		// A cd into a folder the line made.
		"mkdir d9 && ln -s ../dir_c d9/C && cd d9 && echo x > C/item.txt",
		// "rm -r C/" removes what the link leads to, not the link.
		"ln -s dir_c C && rm -r C/",
		"ln -s dir_c C && rm -rf C/",
		"ln -s dir_c C && rm -r ./C/",
		"ln -s dir_c C && rm --recursive C/",
		// an abbreviated --recursive, which GNU rm accepts
		"ln -s dir_c C && rm --recurs C/",
		"ln -s dir_c C && ln -sfn dir_b C && rm -rf C/",
		// a link made in a folder the line made, then moved
		"mkdir x && ln -s ../dir_c x/C && mv x y && rm -rf y/C/",
		// A cd to a name the shell leaves unexpanded goes where the analysis cannot see.
		"mkdir d && cd d && cd ~- && rm -r dir_a",
		"mkdir d && cd d && cd ~1 && rm -r dir_a",
		"mkdir d && cd d && cd ~+ && rm -r dir_a",
	} {
		c := Case{ID: "link", Setup: nestingSetup, Cmd: cmd}
		for variant := 1; variant <= 3; variant++ {
			mustAsk(t, bw, c, variant)
		}
	}
}

// The neighbours of those lines write nothing through the link, so they still run,
// and the gate's undo (V3) must put the tree back exactly.
func TestLinksTheLineCreatesButDoesNotWriteThroughStillRestore(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"ln -s dir_c C",
		"ln -s dir_c C && touch dir_c/new.txt",
		"ln -s dir_c C && rm C",
		"ln -s dir_c C && touch other.txt",
		"touch dir_a/new.txt && ln -s dir_a/new.txt F",
		"ln dir_a/item.txt H && touch other.txt",
		"mkdir d9 && cd d9 && touch f",
	} {
		tr := runTrial(bw, Case{ID: "near", Setup: nestingSetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" {
			t.Errorf("%s: not executed: %s", cmd, tr.skipped)
			continue
		}
		if !tr.ok {
			t.Errorf("%s: V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}

// A link that is already on disk is resolved as before: a write through it is
// recorded at the file it reaches and undo restores that file.
func TestWritesThroughALinkOnDiskStillRestore(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"touch L/new.txt",
		"echo x >> L/item.txt",
		"rm L/item.txt",
	} {
		tr := runTrial(bw, Case{ID: "near", Setup: nestingSetup + linkSetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" {
			t.Errorf("%s: not executed: %s", cmd, tr.skipped)
			continue
		}
		if !tr.ok {
			t.Errorf("%s: V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}

// "rm -r L/" on a link that is already on disk removes the contents of the folder it
// leads to and keeps the link, which the analysis would record as a removal of the
// link itself. "rm -r L" removes the link alone and is still undone.
func TestRecursiveRemoveOfALinkOnDiskWithASlash(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"rm -r L/", "rm -rf L/", "rm -r ./L/", "rm --recursive L/", "rm --rec L/", "rm --recu L/",
		// repointed by the line: the removal "ln -f" records hides the link
		"ln -sfn dir_c L && rm -rf L/", "ln -sfn dir_b L && rm -r L/",
		"ln -sfT dir_c L && rm -rf L/", "ln -nsf dir_c L && rm -rf L/",
		"ln -sfn dir_c L && chmod -R 700 L",
	} {
		c := Case{ID: "rmlink", Setup: nestingSetup + linkSetup, Cmd: cmd}
		for v := 1; v <= 3; v++ {
			mustAsk(t, bw, c, v)
		}
	}
	for _, cmd := range []string{"rm -r L", "rm L"} {
		tr := runTrial(bw, Case{ID: "rmlink", Setup: nestingSetup + linkSetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" || !tr.ok {
			t.Errorf("%s: skipped %q, V3 did not restore exactly: %v %v", cmd, tr.skipped, tr.diffs, tr.undoErrs)
		}
	}
}

// A link already on disk inside a directory the line moves is reached at its new
// path only after the move, so the analysis cannot resolve it beforehand: the same
// gap as a link the line creates, found while probing #257.
func TestWritesThroughALinkInAMovedDirectoryAreNotExecuted(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"mv dir_e dir_f && echo x >> dir_f/link/item.txt",
		"mv dir_e dir_f && touch dir_f/link/item.txt",
		"mv dir_e dir_f && rm dir_f/link/item.txt",
	} {
		c := Case{ID: "movedlink", Setup: nestingSetup + linkSetup, Cmd: cmd}
		for v := 1; v <= 3; v++ {
			mustAsk(t, bw, c, v)
		}
	}
}

// ln -sfn and -sfT replace a link that is already on disk instead of putting a link
// inside the folder it leads to, so a write through the name lands in the new target.
func TestAnExistingLinkReplacedByLnIsNotExecuted(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"ln -sfn dir_c L && touch L/item.txt",
		"ln -sfT dir_c L && touch L/item.txt",
		"ln -sf --no-dereference dir_c L && echo x > L/item.txt",
	} {
		c := Case{ID: "lnfn", Setup: nestingSetup + linkSetup, Cmd: cmd}
		for v := 1; v <= 3; v++ {
			mustAsk(t, bw, c, v)
		}
	}
}

// rsync copies a link to a file as a link, so a write to the copy lands on what the
// original reaches. A single file source is read apart from a tree, and each of its
// two ways out has to record the link.
func TestARsyncOfAFileLinkIsNotExecuted(t *testing.T) {
	bw := workingBwrap(t)
	setup := nestingSetup + " && ln -s dir_c/item.txt fl"
	for _, cmd := range []string{
		"rsync -a fl fl2 && echo x > fl2",
		"rsync -a fl dir_a/item.txt && echo x > dir_a/item.txt",
	} {
		c := Case{ID: "rsynclink", Setup: setup, Cmd: cmd}
		for v := 1; v <= 3; v++ {
			mustAsk(t, bw, c, v)
		}
	}
	tr := runTrial(bw, Case{ID: "rsynclink", Setup: setup, Cmd: "rsync -a fl fl2 && touch other.txt"}, 3, os.Getenv("HOME"))
	if tr.skipped != "" || !tr.ok {
		t.Errorf("a copy that is not written through did not restore exactly: skipped %q, %v %v", tr.skipped, tr.diffs, tr.undoErrs)
	}
}

// archiveSetup builds, with the real tar and zip, plain.tar and plain.zip (regular
// files and a directory) and link.tar and link.zip (the same with a symbolic link
// to a file outside the archive's folder), then removes what they were made from.
const archiveSetup = nestingSetup +
	" && mkdir -p pk/inner && echo x > pk/inner/m.txt && (cd pk && tar cf ../plain.tar inner && zip -qr ../plain.zip inner)" +
	" && ln -s ../../dir_c/item.txt pk/inner/s && (cd pk && tar cf ../link.tar inner && zip -qry ../link.zip inner)" +
	" && rm -r pk"

// The members of an archive are listed with their types (#396), so a change after
// an archive of regular files is not mistaken for a write through a link: it runs,
// and undo restores the tree exactly. An archive with a link in it still asks, and
// the link then leads out of the tree, so the sandbox would have executed it.
func TestAnArchiveOfPlainFilesDoesNotMakeALaterChangeAsk(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"tar xf plain.tar && chmod +x inner/m.txt",
		"tar xf plain.tar && echo y >> inner/m.txt",
		"unzip -q plain.zip && chmod 600 inner/m.txt",
		"unzip -q plain.zip && echo y >> inner/m.txt",
		// a link in the archive, and a change to a member that is not the link
		"tar xf link.tar && chmod +x inner/m.txt",
		"unzip -q link.zip && chmod 600 inner/m.txt",
	} {
		tr := runTrial(bw, Case{ID: "plainarchive", Setup: archiveSetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" {
			t.Errorf("%s: not executed: %s", cmd, tr.skipped)
			continue
		}
		if !tr.ok {
			t.Errorf("%s: V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}

func TestAnArchiveWithALinkStillMakesAWriteThroughItAsk(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"tar xf link.tar && chmod +x inner/s",
		"tar xf link.tar && echo y >> inner/s",
		"unzip -q link.zip && chmod 600 inner/s",
		"unzip -q link.zip && echo y >> inner/s",
	} {
		c := Case{ID: "linkarchive", Setup: archiveSetup, Cmd: cmd}
		for v := 1; v <= 3; v++ {
			mustAsk(t, bw, c, v)
		}
	}
}
