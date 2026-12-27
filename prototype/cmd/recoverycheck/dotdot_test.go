package main

import (
	"os"
	"strings"
	"testing"
)

// dotdotSetup has a symlink, lk2, whose target is two levels down, so that ".."
// after it names sub, where the shell goes, and not the folder holding lk2, where
// a lexical clean of the text goes. sub/z.txt and z.txt differ so that the wrong
// folder is also the wrong file.
const dotdotSetup = "mkdir -p sub/deep dir_a && echo a > dir_a/item.txt && ln -s sub/deep lk2" +
	" && echo top > z.txt && echo sub > sub/z.txt && echo deep > sub/deep/d.txt"

// Lines whose path goes through ".." after a symlink (#399). The shell resolves
// the ".." physically, to the folder above where the link leads; the analysis
// cleaned the text, so it listed the effect in the folder holding the link and
// undo left the real one behind ("extra sub/out"). Each line must ask or, if it
// runs, be restored exactly by the gate (V3).
func TestDotDotAfterASymlinkAsksOrRestores(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"cp -r dir_a lk2/../out",
		"cd lk2 && cp ../z.txt out_z",
		"cp z.txt lk2/../c.txt",
		"cp -r dir_a lk2/../",
		"cp lk2/../z.txt lk2/y.txt",
		"echo x > lk2/../r.txt",
		"cd lk2 && echo x > ../r.txt",
		"cd lk2 && echo x >> ../z.txt",
		"touch lk2/../t.txt",
		"cd lk2 && touch ../t.txt",
		"mkdir lk2/../nd",
		"mkdir -p lk2/../nd/deeper",
		"rm lk2/../z.txt",
		"cd lk2 && rm ../z.txt",
		"rm lk2/../z.txt sub/z.txt",
		"mv lk2/../z.txt lk2/../moved.txt",
		"cd lk2 && mv ../z.txt ../moved.txt",
		"cd lk2 && mv ../z.txt .",
		"cd lk2 && cp ../z.txt . && rm ../z.txt",
		"chmod 600 lk2/../z.txt",
		"cd lk2 && chmod 600 ../z.txt",
		"cd lk2 && ln ../z.txt hard",
		"ln -s z.txt lk2/../newlink",
		"cd -P lk2 && cp ../z.txt out_z",
		"cd lk2/.. && cp z.txt out_z",
		"cd lk2 && cd .. && cp z.txt out_z",
		"cd sub && cp deep/../z.txt out_z",
		"cp -r lk2/../deep lk2/../deepcopy",
	} {
		tr := runTrial(bw, Case{ID: "dotdot", Setup: dotdotSetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" && !strings.HasPrefix(tr.skipped, askedPrefix) {
			t.Errorf("%s: not executed for another reason: %s", cmd, tr.skipped)
			continue
		}
		if tr.skipped == "" && !tr.ok {
			t.Errorf("%s: ran and V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}

// dotdotLineSetup adds a second link, d2, to a folder that holds a folder sub, so
// that a ".." after d2 and after lk2 lead to different places than the text says.
const dotdotLineSetup = "mkdir -p sub/deep dir_a/sub && echo a > dir_a/item.txt && ln -s sub/deep lk2" +
	" && ln -s dir_a d2 && echo top > z.txt && echo sub > sub/z.txt && echo deep > sub/deep/d.txt"

// Lines that change the tree and then go ".." through a link. The disk shows the
// link as it is before the line runs, but by the time the command runs the link may
// be gone, moved or pointing elsewhere, so resolving ".." against the disk names
// the wrong file and undo restores the wrong one (#399, review of #455). Each line
// must ask or, if it runs, be restored exactly by the gate (V3).
func TestDotDotAfterALineChangedTheTreeAsksOrRestores(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"mv lk2 old && mkdir lk2 && echo new > lk2/../z.txt",
		"rm lk2 && mkdir lk2 && rm lk2/../z.txt",
		"rm lk2 && mkdir lk2 && cp sub/z.txt lk2/../z.txt",
		"rm lk2 && cp -r dir_a lk2 && rm lk2/../z.txt",
		"rm lk2 && mkdir lk2 && chmod 000 lk2/../z.txt",
		"rm lk2 && mkdir -p lk2/x && rm lk2/x/../../z.txt",
		"cd dir_a && rm ../lk2 && mkdir ../lk2 && rm ../lk2/../z.txt",
		"rm -r sub/deep && ln -s ../dir_a sub/deep && rm lk2/../z.txt",
		"unlink lk2; mkdir lk2; truncate -s 0 lk2/../z.txt",
		"unlink lk2; mkdir lk2; sed -i s/top/x/ lk2/../z.txt",
		"ln -sfn dir_a lk2 && rm lk2/../z.txt",
		"ln -sfn dir_a lk2 && echo new > lk2/../z.txt",
		"mv d2/item.txt d2/x && rm d2/sub/../x",
	} {
		tr := runTrial(bw, Case{ID: "dotdot-line", Setup: dotdotLineSetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" && !strings.HasPrefix(tr.skipped, askedPrefix) {
			t.Errorf("%s: not executed for another reason: %s", cmd, tr.skipped)
			continue
		}
		if tr.skipped == "" && !tr.ok {
			t.Errorf("%s: ran and V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}
