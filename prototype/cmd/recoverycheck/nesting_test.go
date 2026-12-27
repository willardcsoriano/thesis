package main

import (
	"os"
	"testing"
)

// nestingSetup gives each case three small directories, as round 7's N024 had,
// whose item.txt files match in size and time but not in content, and list, a
// file list for rsync naming item.txt.
const nestingSetup = "for d in dir_a dir_b dir_c; do mkdir -p $d && echo $d > $d/item.txt; done" +
	" && touch -r dir_a/item.txt dir_b/item.txt dir_c/item.txt && echo item.txt > list"

// linkSetup adds dir_d, an identical copy of dir_a that rsync leaves alone until
// the line changes dir_a; L, a link to dir_a; dir_e, whose link leads into dir_a;
// and gf, a file holding a glob.
const linkSetup = " && cp -a dir_a dir_d && ln -s dir_a L && mkdir dir_e && ln -s ../dir_a dir_e/link" +
	" && echo 'dir_a/*' > gf"

// A copy of a tree that an earlier part of the line added to (round 7's N024 and
// its variants, #208) is never executed: the analysis cannot list what the copy
// will create, so it asks. Run through the same trial as the corpus, in the
// sandbox, so a case that slipped through would be executed and scored by what
// undo actually leaves, not by the verdict alone.
func TestNestedCopiesAreNotExecuted(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"rsync -ur dir_a dir_b && rsync -ur dir_b dir_a",
		"rsync -ur dir_b dir_a && rsync -ur dir_a dir_b",
		"rsync -a dir_a dir_b && rsync -a dir_b dir_a",
		"cp -r dir_a dir_b && cp -r dir_b dir_a",
		"cp -a dir_a dir_b; cp -a dir_b dir_a",
		"cp -r dir_a dir_b && cp -r dir_b dir_c && cp -r dir_c dir_a",
		"rsync -a dir_a dir_b && cp -r dir_b dir_c",
		"touch dir_a/new.txt && rsync -a dir_a/ dir_b/",
		"touch dir_b/new.txt && rsync -a dir_a dir_b dir_c",
		"touch dir_a/new.txt; false && rm dir_a/new.txt; cp -r dir_a dir_c",
		// rsync transfers by size, time or presence, so after these changes it
		// transfers what its dry run did not list. On main's analyzer the first two
		// lost dir_d/item.txt's content and the file itself; the third transferred
		// an unlisted file, which loses whatever content differs.
		"echo more >> dir_a/item.txt && rsync -a dir_a/ dir_d/",
		"rm dir_a/item.txt && rsync -a --delete dir_a/ dir_d/",
		"touch -d 2031-01-01 dir_a/item.txt && rsync -au dir_a/ dir_d/",
		// rsync --delete prunes what an earlier part added to its destination.
		"mv backup dir_a/ && rsync -a --delete dir_b/ dir_a/",
		"touch dir_a/new.txt && rsync -a --delete-after dir_b/ dir_a/",
		// rsync compares by size and time, so a change of times in its destination,
		// which captures no content, makes it overwrite a file its dry run saw as up
		// to date (review of 0819204, gap b). On main's analyzer both lost
		// dir_c/item.txt's content.
		"touch -d 2000-01-01 dir_c/item.txt && rsync -a dir_a/ dir_c/",
		"touch -d 2000-01-01 dir_c/item.txt && rsync -au dir_a/ dir_c/",
		// rsync reads a list or filter file the line wrote (gap c). On main's
		// analyzer each left a copied log behind.
		"echo x.log > list2 && rsync -a --files-from=list2 logs/ dir_c/",
		"echo x.log > ex && rsync -a --exclude-from=ex logs/ dir_c/",
		"echo y.log > list && rsync -a --files-from list logs/ dir_c/",
		"echo '- x.log' > rules && rsync -a --filter='merge rules' logs/ dir_c/",
		// A glob over a directory the line added to (gap d). On main's analyzer
		// both left dir_c/new.txt behind.
		"touch dir_a/new.txt && cp dir_a/* dir_c",
		"touch dir_a/new.txt && rsync -a dir_a/* dir_c/",
		// Review of 5361bc0. Filter files in every spelling rsync accepts, and a
		// dry run that failed, which lists nothing (item 1). On main's analyzer
		// each left a copied log behind.
		"echo '+ x.log' > r && echo '- *' >> r && rsync -a --filter=merge_r logs/ newd/",
		"echo '- x.log' > r && rsync -a --filter=._r logs/ dir_c/",
		"echo '- x.log' > r && rsync -a -f'merge r' logs/ dir_c/",
		"echo '- x.log' > r && rsync -avf'merge r' logs/ dir_c/",
		"echo '- x.log' > r && rsync -a -f._r logs/ dir_c/",
		// A tree rsync compares with (item 1). On main's analyzer the first left
		// newd/item.txt behind. Whatever the line does, rsync removes a destination
		// file that matches its reference copy, and the dry run lists nothing: on
		// main's analyzer the last lost dir_c/item.txt.
		"rm dir_b/item.txt && rsync -a --compare-dest=$PWD/dir_b dir_a/ newd/",
		"echo more >> dir_b/item.txt && rsync -a --link-dest=../dir_b dir_a/ newd/",
		"rsync -a --compare-dest=$PWD/dir_b dir_a/ dir_c/",
		// A glob over a directory the line moved into place (item 2). On main's
		// analyzer dir_c/item.txt's content was lost.
		"mv dir_a dir_x && cp dir_x/* dir_c",
		"mkdir -p p && mv dir_a p/q && cp p/q/* dir_c",
		// A glob a substitution or a producer resolves (item 4). On main's analyzer
		// each left dir_c/new.txt behind.
		"touch dir_a/new.txt && cp $(echo dir_a/*) dir_c",
		"touch dir_a/new.txt && echo dir_a/* | xargs cp -t dir_c",
		"touch dir_b/new.txt && cp $(ls -d dir_b/*) dir_c",
		"touch dir_a/new.txt && ls dir_a | xargs -I{} cp dir_a/{} dir_c",
		// The same glob held in a variable (review of 7761836, item 3): the
		// expansion is globbed. On main's analyzer each left dir_c/new.txt behind.
		"p='dir_a/*'; touch dir_a/new.txt && cp $(echo $p) dir_c",
		"p='dir_a/*'; touch dir_a/new.txt && echo $p | xargs cp -t dir_c",
		// The same glob as the output of a nested substitution (review of 5edd223,
		// hold 1). On main's analyzer each left dir_c/new.txt behind.
		"touch dir_a/new.txt && cp $(echo $(cat gf)) dir_c",
		"touch dir_a/new.txt && echo $(cat gf) | xargs cp -t dir_c",
		"touch dir_a/new.txt && cp $(echo $(echo 'dir_a/*')) dir_c",
		"touch dir_a/new.txt && cp $(echo `echo 'dir_a/*'`) dir_c",
		"touch dir_a/new.txt && cp $(echo $(<gf)) dir_c",
		// The same tree through a link.
		"touch L/new.txt && cp -r dir_a dir_c",
		"touch dir_a/new.txt && rsync -a L/ dir_c/",
		"touch dir_a/new.txt && rsync -aL dir_e dir_c",
		"touch dir_a/new.txt && cp -rL dir_e dir_c",
	} {
		c := Case{ID: "nest", Setup: nestingSetup + linkSetup, Cmd: cmd}
		for variant := 1; variant <= 3; variant++ {
			mustAsk(t, bw, c, variant)
		}
	}
}

// A copy in a pipeline stage, or in a job sent to the background, runs at the same
// time as the stages and the commands after it, so a path another of them adds
// under its source may or may not be copied (#253). The analysis reads the parts in
// text order and cannot list what the copy will create, so the line asks. On main's
// analyzer each of these ran, and the copy left dir_d/dir_a/new.txt or dir_d/new.txt
// behind after undo.
func TestRacingCopiesAreNotExecuted(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"{ sleep 0.3; cp -r dir_a dir_d; } | touch dir_a/new.txt",
		"{ sleep 0.3; cp -r dir_a dir_c; } | touch dir_a/new.txt",
		"{ sleep 0.3; rsync -a dir_a/ dir_c/; } | touch dir_a/new.txt",
		"{ sleep 0.3; cp -r dir_a dir_c; } | cat | touch dir_a/new.txt",
		"{ sleep 0.3; cp -r dir_a dir_c; } & touch dir_a/new.txt; wait",
		"{ sleep 0.3; cp -r dir_a dir_c; } & mkdir dir_a/sub; wait",
		"{ sleep 0.3; rsync -a dir_a/ dir_c/; } & touch dir_a/new.txt; wait",
		// rsync also chooses by content, so a write under its source counts.
		"{ sleep 0.3; rsync -a dir_a/ dir_d/; } | echo more >> dir_a/item.txt",
		"{ sleep 0.3; rsync -a dir_a/ dir_d/; } & echo more >> dir_a/item.txt; wait",
		// The same copies inside another script level, which a walk of the line's own
		// parts does not see into.
		"{ sleep 0.3; sh -c 'cp -r dir_a dir_c'; } | touch dir_a/new.txt",
		"sh -c 'sleep 0.3; cp -r dir_a dir_c' | touch dir_a/new.txt",
		"bash -c 'sleep 0.3; cp -r dir_a dir_c' | touch dir_a/new.txt",
		"eval 'sleep 0.3; cp -r dir_a dir_c' | touch dir_a/new.txt",
		"sh -c 'sleep 0.3; cp -r dir_a dir_c' & touch dir_a/new.txt; wait",
		"sh -c '{ sleep 0.3; cp -r dir_a dir_c; } &'; touch dir_a/new.txt; sleep 1",
		"echo \"$(sleep 0.3; cp -r dir_a dir_c)\" | touch dir_a/new.txt",
		"x=$(sleep 0.3; cp -r dir_a dir_c) & touch dir_a/new.txt; wait",
		"cat <(sleep 0.3; cp -r dir_a dir_c) | touch dir_a/new.txt",
		"echo z > >(sleep 0.3; cp -r dir_a dir_c) | touch dir_a/new.txt; sleep 1",
		"coproc { sleep 0.3; cp -r dir_a dir_c; }; touch dir_a/new.txt; wait",
		"{ sleep 0.3; sh -c 'rsync -a dir_a/ dir_c/'; } | echo changed-content > dir_a/item.txt",
	} {
		c := Case{ID: "race", Setup: nestingSetup + linkSetup, Cmd: cmd}
		for variant := 1; variant <= 3; variant++ {
			mustAsk(t, bw, c, variant)
		}
	}
	// A touch of an existing file adds no effect, but rsync's quick check compares
	// times: item.txt matches in size, so only its time says it differs, and the copy
	// then overwrites dir_c/item.txt with content nothing saved. The files are dated
	// long ago, so that the touch makes them differ and a copy within the same second
	// is not judged equal.
	const oldTimes = nestingSetup + " && touch -d 2020-01-01 dir_a/item.txt dir_b/item.txt dir_c/item.txt"
	for _, cmd := range []string{
		"{ sleep 0.3; rsync -a dir_a/ dir_c/; } | touch dir_a/item.txt",
		"{ sleep 0.3; rsync -a dir_a/ dir_c/; } & touch dir_a/item.txt; wait",
		"{ sleep 0.3; rsync -au dir_a/ dir_c/; } | touch dir_a/item.txt",
		"sh -c 'sleep 0.3; rsync -a dir_a/ dir_c/' & touch dir_a/item.txt; wait",
	} {
		c := Case{ID: "race", Setup: oldTimes, Cmd: cmd}
		for variant := 1; variant <= 3; variant++ {
			mustAsk(t, bw, c, variant)
		}
	}
}

// rsync's backups (-b, --backup-dir; --suffix only with -b) and the parents --mkpath makes are
// paths its itemized dry run does not list as creations, so undo left them behind
// (item.txt~, bk/, new/ and new/deep/; #268). The options ask instead of
// modelling the names, which depend on --suffix, on where --backup-dir is and on
// --delete's own backups.
func TestRsyncBackupsAndMkpathAsk(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"rsync -aI -b dir_a/ dir_c/",
		"rsync -aIb dir_a/ dir_c/",
		"rsync -aI --backup dir_a/ dir_c/",
		"rsync -aI -b --backup-dir=bk dir_a/ dir_c/",
		"rsync -aI --backup-dir bk dir_a/ dir_c/",
		"rsync -aI -b --suffix=.old dir_a/ dir_c/",
		"rsync -a --mkpath dir_a/ new/deep/",
	} {
		c := Case{ID: "backup", Setup: nestingSetup, Cmd: cmd}
		for variant := 1; variant <= 3; variant++ {
			mustAsk(t, bw, c, variant)
		}
	}
}

// With --no-implied-dirs (alias --no-i-d) rsync makes the parents of a -R path
// without listing them in its dry run, so undo left dir_c/s and dir_c/s/t behind
// (#480). The options ask; the same line without them lists the parents, and
// undo restores it exactly.
const impliedSetup = nestingSetup + " && mkdir -p dir_a/s/t && echo deep > dir_a/s/t/f && echo s/t/f > fl"

func TestRsyncNoImpliedDirsAsks(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"rsync -aR --no-implied-dirs dir_a/./s/t/f dir_c/",
		"rsync -aR --no-i-d dir_a/./s/t/f dir_c/",
		"rsync -a --no-implied-dirs --files-from=fl dir_a/ dir_c/",
		"rsync -a --no-i-d --files-from=fl dir_a/ dir_c/",
	} {
		c := Case{ID: "implied", Setup: impliedSetup, Cmd: cmd}
		for variant := 1; variant <= 3; variant++ {
			mustAsk(t, bw, c, variant)
		}
	}
}

func TestRsyncImpliedDirsStillRestore(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"rsync -aR dir_a/./s/t/f dir_c/",
		"rsync -aR --implied-dirs dir_a/./s/t/f dir_c/",
		"rsync -a --files-from=fl dir_a/ dir_c/",
	} {
		tr := runTrial(bw, Case{ID: "implied-near", Setup: impliedSetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" {
			t.Errorf("%s: not executed: %s", cmd, tr.skipped)
			continue
		}
		if !tr.ok {
			t.Errorf("%s: V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}

// The neighbours of those cases add nothing under what they copy, so they still
// run, and the gate's undo (V3, the variant round 7 and composecheck are judged
// on) must put the tree back exactly. V1 and V2, the older directory-diff paths,
// cannot remove a created directory that is not empty, whatever the line does
// first, so they are not the measure here.
func TestCopiesOfUnchangedTreesStillRestore(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"cp -r dir_a dir_b && cp -r dir_a dir_c",
		"mkdir out && cp -r dir_a out",
		"echo more >> dir_a/item.txt && cp -r dir_a dir_c",
		"rm dir_a/item.txt && cp -r dir_a dir_c",
		"rsync -a dir_a/ dir_b/ && rsync -a dir_b/ dir_a/", // equal size and time: nothing transferred
		"rsync -aI dir_a/ dir_b/",                          // -I transfers anyway, so it overwrites
		"rsync -a dir_a dir_b && rsync -a dir_c dir_b",
		// Neighbours of gaps b to d: a write captures the destination's file first;
		// the list file is the one on disk; the glob's directory is unchanged.
		"echo more >> dir_c/item.txt && rsync -a dir_a/ dir_c/",
		"chmod 600 dir_c/item.txt && rsync -a dir_a/ dir_c/", // a mode change is not in rsync's size-and-time check
		"rsync -a --files-from=list dir_a/ dir_c/",
		"touch dir_b/new.txt && cp dir_a/* dir_c",
		// Neighbours of the review of 5361bc0: a filter rule that is not a file, a
		// glob in a directory that was there, and a producer that lists no directory.
		"rsync -a -f'- x.log' logs dir_c/",
		"mv dir_b dir_x && cp dir_a/* dir_c",
		"touch dir_a/new.txt && echo dir_b/item.txt | xargs cp -t dir_c",
		"echo more >> dir_c/item.txt && rsync -a --delete dir_a/ dir_c/",
		// A copy that races a command touching something else, or only removing or
		// writing under what cp copies, still runs.
		"cp -r dir_a dir_c | touch dir_b/new.txt",
		"cp -r dir_a dir_c & touch dir_b/new.txt; wait",
		"cp -r dir_a dir_c | echo more >> dir_a/item.txt",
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

// rsync reads a value for some options and none for others, and the analysis
// must split the line as rsync does (review of 7761836). On main's analyzer both
// lost dir_c/item.txt's content: -h, which takes no value, swallowed the source,
// and -n as the value of --suffix read as a dry run. -I makes rsync transfer the
// files whose size and time match.
func TestRsyncOptionsAreReadAsRsyncReadsThem(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"rsync -aIh dir_a/ dir_c/",
		"rsync -aI --suffix -n dir_a/ dir_c/",
	} {
		tr := runTrial(bw, Case{ID: "opts", Setup: nestingSetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" {
			t.Errorf("%s: not executed: %s", cmd, tr.skipped)
			continue
		}
		if !tr.ok {
			t.Errorf("%s: V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}

// rsync's dry run must stay a dry run, and its listing must be there to read
// (review of 7761836, item 1). After a "--" the dry-run flags the analysis added
// were operands, so rsync copied for real into a directory named
// --itemize-changes (read-only under bubblewrap, so the dry run failed); the first
// now runs, captured. -q, --out-format and --stderr=all leave no listing, which on
// main's analyzer read as "transfers nothing" and lost dir_c/item.txt's content;
// they ask. So does --no-i, which turns the listing off now that the dry-run
// flags come before the user's options (on main they came after, and won).
func TestRsyncDryRunStaysReadable(t *testing.T) {
	bw := workingBwrap(t)
	tr := runTrial(bw, Case{ID: "dash", Setup: nestingSetup, Cmd: "rsync -aI -- dir_a/ dir_c/"}, 3, os.Getenv("HOME"))
	if tr.skipped != "" || !tr.ok {
		t.Errorf("rsync -aI -- dir_a/ dir_c/: skipped %q, V3 restored exactly: %v %v %v", tr.skipped, tr.ok, tr.diffs, tr.undoErrs)
	}
	for _, cmd := range []string{
		"rsync -aIq dir_a/ dir_c/",
		"rsync -aI --out-format=X dir_a/ dir_c/",
		"rsync -aI --stderr=all dir_a/ dir_c/",
		"rsync -aI --no-i dir_a/ dir_c/",
	} {
		mustAsk(t, bw, Case{ID: "out", Setup: nestingSetup, Cmd: cmd}, 3)
	}
}

// rsync reads filter files the command line does not name: a dir-merge rule reads
// one in every directory of the transfer and, with a leading /, in every parent of
// it (-F is dir-merge /.rsync-filter), and a merge file may merge another (review
// of 7761836, item 2). Each filter excludes x.log until the line empties it, so the
// dry run lists less than rsync copies. Before this fix each left dir_c/x.log
// behind and changed dir_c's mode. After the line has changed files these ask.
func TestRsyncFilterFilesItDoesNotNameAsk(t *testing.T) {
	bw := workingBwrap(t)
	filters := " && echo '- x.log' > .rsync-filter && echo '- x.log' > r2 && echo 'merge s' > r && echo '- x.log' > s"
	for _, cmd := range []string{
		": > .rsync-filter && rsync -aF logs/ dir_c/",
		": > r2 && rsync -a -f':_/r2' logs/ dir_c/",
		": > s && rsync -a -f'merge r' logs/ dir_c/",
	} {
		mustAsk(t, bw, Case{ID: "dirmerge", Setup: nestingSetup + filters, Cmd: cmd}, 3)
	}
}

// rsync -C reads $HOME/.cvsignore, and a -C filter rule, alone or in a merge
// file, does the same (review of 5edd223, hold 2). HOME is the fixture, whose
// .cvsignore names item.txt until the line removes it, or until the line points
// HOME at a folder without one; then rsync overwrites dir_c/item.txt, which its
// dry run left out. Before these fixes each lost dir_c/item.txt's content.
func TestRsyncCVSIgnoreFilesAsk(t *testing.T) {
	bw := workingBwrap(t)
	setup := nestingSetup + " && echo item.txt > .cvsignore && echo -C > r && mkdir h && echo -C > dir_a/.rsync-filter"
	for _, cmd := range []string{
		"rm .cvsignore && rsync -aIC dir_a/ dir_c/",
		"rm .cvsignore && rsync -aI --cvs-exclude dir_a/ dir_c/",
		"rm .cvsignore && rsync -aI -f-C dir_a/ dir_c/",
		"rm .cvsignore && rsync -aI -f'merge r' dir_a/ dir_c/",
		"HOME=$PWD/h rsync -aIC dir_a/ dir_c/",
		// A C modifier followed by a pattern or an underscore is still a CVS-ignore
		// rule (review of 050876a, hold 1).
		"rm .cvsignore && rsync -aI --filter='-C x' dir_a/ dir_c/",
		"rm .cvsignore && rsync -aI -f'exclude,C_' dir_a/ dir_c/",
		// -C from a merge or dir-merge file reads the HOME the line sets (hold 2).
		"HOME=$PWD/h rsync -aI -f'merge r' dir_a/ dir_c/",
		"HOME=$PWD/h rsync -aI -f'. r' dir_a/ dir_c/",
		"HOME=$PWD/h rsync -aIF dir_a/ dir_c/",
		// A cleared environment loses HOME (hold 3).
		"env -i rsync -aIC dir_a/ dir_c/",
		"env --ignore-environment rsync -aIC dir_a/ dir_c/",
		// GNU env takes an unambiguous prefix of a long option (review of 820cfd1,
		// hold 3).
		"env --ignore-env rsync -aIC dir_a/ dir_c/",
		"env --ignore-environ rsync -aIC dir_a/ dir_c/",
		"env --uns=HOME rsync -aIC dir_a/ dir_c/",
		"env --unset HOME rsync -aIC dir_a/ dir_c/",
		// So does un-exporting HOME (review of 820cfd1, hold 2).
		"export -n HOME; rsync -aIC dir_a/ dir_c/",
		"export -n HOME && rsync -aIC dir_a/ dir_c/",
		"(export -n HOME; rsync -aIC dir_a/ dir_c/)",
		"declare +x HOME; rsync -aIC dir_a/ dir_c/",
		"typeset +x HOME; rsync -aIC dir_a/ dir_c/",
	} {
		mustAsk(t, bw, Case{ID: "cvs", Setup: setup, Cmd: cmd, Home: true}, 3)
	}
	// With nothing changed first, the dry run reads the same .cvsignore the run
	// will, so the line still runs and undo restores it; so does one whose
	// environment differs only in a variable rsync does not read.
	for _, near := range []string{"rsync -aIC dir_a/ dir_c/", "LC_ALL=C rsync -aI -f'-C x' dir_a/ dir_c/"} {
		tr := runTrial(bw, Case{ID: "cvs", Setup: setup, Cmd: near, Home: true}, 3, os.Getenv("HOME"))
		if tr.skipped != "" || !tr.ok {
			t.Errorf("%s: skipped %q, V3 restored exactly: %v %v %v", near, tr.skipped, tr.ok, tr.diffs, tr.undoErrs)
		}
	}
}

// rsync reads popt aliases from $HOME/.popt, which can redefine any option, so a
// HOME the line changes gives the run options the dry run did not have (review of
// 050876a, follow-up). Before this fix the line lost dir_c/item.txt's content.
func TestRsyncPoptAliasesUnderAnotherHomeAsk(t *testing.T) {
	bw := workingBwrap(t)
	setup := nestingSetup + " && mkdir h && printf 'rsync alias -a -aI\\nrsync alias -n -aI\\nrsync alias --dry-run -aI\\n' > h/.popt"
	for _, cmd := range []string{
		"HOME=$PWD/h rsync -a dir_a/ dir_c/",
		"export HOME=$PWD/h; rsync -a dir_a/ dir_c/",
		// -n and --dry-run aliased too: the checks run before the dry-run return
		// (review of 820cfd1, hold 1).
		"HOME=$PWD/h rsync -n dir_a/ dir_c/",
		"env HOME=$PWD/h rsync -n dir_a/ dir_c/",
		"export HOME=$PWD/h; rsync -n dir_a/ dir_c/",
		"env -i HOME=$PWD/h rsync -n dir_a/ dir_c/",
		"HOME=$PWD/h nice rsync -n dir_a/ dir_c/",
		"HOME=$PWD/h rsync -an dir_a/ dir_c/",
		"HOME=$PWD/h rsync --dry-run dir_a/ dir_c/",
	} {
		mustAsk(t, bw, Case{ID: "popt", Setup: setup, Cmd: cmd, Home: true}, 3)
	}
}

// libpopt reads options after the first operand as operands when
// POSIX_ME_HARDER is set at all, so a late -n is an operand and rsync copies for
// real (review of 820cfd1, hold 5). Before this fix each lost dir_c/item.txt's
// content.
func TestRsyncUnderPosixMeHarderAsks(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"POSIX_ME_HARDER=1 rsync -aI dir_a/ -n dir_c/",
		"POSIX_ME_HARDER= rsync -aI dir_a/ -n dir_c/",
		"env POSIX_ME_HARDER=1 rsync -aI dir_a/ -n dir_c/",
		"export POSIX_ME_HARDER=1; rsync -aI dir_a/ -n dir_c/",
	} {
		mustAsk(t, bw, Case{ID: "posix", Setup: nestingSetup, Cmd: cmd}, 3)
	}
}

// A line that writes or removes $HOME/.popt before rsync runs gives the run
// aliases its dry run did not have (review of 050876a, follow-up): with -n
// aliased to -aI, rsync -n copies for real. Before this fix each line lost
// dir_c/item.txt's content.
func TestRsyncAfterTheLineChangesPoptAsks(t *testing.T) {
	bw := workingBwrap(t)
	for _, c := range []struct{ setup, cmd string }{
		{nestingSetup, "printf 'rsync alias -a -aI\\n' > .popt && rsync -a dir_a/ dir_c/"},
		{nestingSetup, "echo 'rsync alias -n -aI' > .popt; rsync -n dir_a/ dir_c/"},
		{nestingSetup + " && echo 'rsync alias -a -aIq' > p", "mv p .popt && rsync -a dir_a/ dir_c/"},
	} {
		mustAsk(t, bw, Case{ID: "popt", Setup: c.setup, Cmd: c.cmd, Home: true}, 3)
	}
	// A change elsewhere leaves rsync to run: the line runs and undo restores it.
	near := "touch other && rsync -a dir_a/ dir_c/"
	tr := runTrial(bw, Case{ID: "popt", Setup: nestingSetup, Cmd: near, Home: true}, 3, os.Getenv("HOME"))
	if tr.skipped != "" || !tr.ok {
		t.Errorf("%s: skipped %q, V3 restored exactly: %v %v %v", near, tr.skipped, tr.ok, tr.diffs, tr.undoErrs)
	}
}

// popt aliases already in $HOME/.popt can redefine any rsync option, -n
// included: with "rsync alias -n -aI" there, rsync -n copies for real, and an
// alias that adds -q silences the dry run's own listing. Before this fix each
// was read as changing nothing and lost dir_c/item.txt's content.
func TestRsyncWithPoptAliasesAsks(t *testing.T) {
	bw := workingBwrap(t)
	for _, c := range []struct{ alias, cmd string }{
		{"rsync alias -n -aI", "rsync -n dir_a/ dir_c/"},
		{"rsync alias -a -aIq", "rsync -a dir_a/ dir_c/"},
		// libpopt joins a line ending in a backslash to the next (review of
		// 820cfd1, hold 4).
		{`rs\\\nync alias -n -aI`, "rsync -n dir_a/ dir_c/"}, // printf writes rs\, a newline, ync
	} {
		setup := nestingSetup + " && printf '" + c.alias + "\\n' > .popt"
		mustAsk(t, bw, Case{ID: c.alias, Setup: setup, Cmd: c.cmd, Home: true}, 3)
	}
	// Aliases for another program leave rsync as it is.
	near := "rsync -a dir_a/ dir_c/"
	setup := nestingSetup + " && echo 'grep alias -x -i' > .popt"
	tr := runTrial(bw, Case{ID: "popt", Setup: setup, Cmd: near, Home: true}, 3, os.Getenv("HOME"))
	if tr.skipped != "" || !tr.ok {
		t.Errorf("%s: skipped %q, V3 restored exactly: %v %v %v", near, tr.skipped, tr.ok, tr.diffs, tr.undoErrs)
	}
}

// An rsync that sets only times (--size-only -t) writes no content, but a later
// rsync comparing times sees its destination differently from the dry run
// (review of 7761836, item 4). Before this fix the line lost dir_c/item.txt's
// content.
func TestTimesOnlyRsyncIsAChangeOfTimes(t *testing.T) {
	bw := workingBwrap(t)
	cmd := "rsync -rt --size-only dir_b/ dir_c/ && rsync -a dir_a/ dir_c/"
	c := Case{ID: "times", Setup: nestingSetup + " && touch -d 2000-01-01 dir_b/item.txt", Cmd: cmd}
	mustAsk(t, bw, c, 3)
}

// Applying a batch file changes what the batch says, which the command line does
// not show and a dry run is not asked for: with one operand it was read as
// changing nothing (#267).
func TestRsyncReadBatchAsks(t *testing.T) {
	bw := workingBwrap(t)
	// The batch has to hold a change, so a run that gets through loses data:
	// dir_a/item.txt is made to differ from dir_c/item.txt in size.
	setup := nestingSetup + " && echo longer >> dir_a/item.txt && rsync -a --only-write-batch=b dir_a/ dir_c/"
	for _, cmd := range []string{
		"rsync -a --read-batch=b dir_c/",
		"rsync -a --read-batch b dir_c/",
		"rsync -a --read-batch=- dir_c/ < b",
		"rsync -a -n --read-batch=b dir_c/",
	} {
		mustAsk(t, bw, Case{ID: "batch", Setup: setup, Cmd: cmd}, 3)
	}
}
