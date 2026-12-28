package main

import (
	"os"
	"testing"
)

// forcedLinkSetup is three files, three folders and L, a link to dir_a.
const forcedLinkSetup = "for d in dir_a dir_b dir_c; do mkdir -p $d && echo $d > $d/item.txt; done" +
	" && echo only > dir_c/only.txt && echo a > a.txt && echo b > b.txt && echo notes > notes.txt" +
	" && ln -s dir_a L"

// "ln -f" over a name that exists makes a link there, which a later part of the line
// can move or copy and then write through, and a find that starts under a link the
// line made lists nothing beforehand (#565).
func TestWritesThroughALinkForcedOverANameAreNotExecuted(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"ln -sfn dir_c L && mv L M && rm -rf M/",
		"ln -sfn dir_c L && mv --no-target-dir L M && rm -rf M/",
		"ln -sfn dir_c L && cp -a L D && rm -rf D/",
		"ln -sfn dir_c L && mv L M && find M/item.txt -delete",
		"ln -sf dir_c/only.txt a.txt && mv a.txt M && echo x > M",
		"ln -sf dir_c/only.txt a.txt && mv a.txt M && cp notes.txt M",
		"ln -f a.txt b.txt && mv b.txt c.txt && echo x > c.txt",
		"ln -f a.txt b.txt && mv b.txt c.txt && cp notes.txt c.txt",
		"ln -s dir_c C && find C/item.txt -delete",
		// The neighbours: a find under the link itself, and a link forced twice.
		"ln -sfn dir_c L && find L/item.txt -delete",
		"ln -sfn dir_b L && ln -sfn dir_c L && mv L M && rm -rf M/",
		"echo y | ln -si dir_c/only.txt a.txt && mv a.txt M && echo x > M",
		// -u and --update can skip the move and exit 0, leaving the source, which the
		// line then writes or removes.
		"mv --update=none a.txt b.txt && echo x > a.txt",
		"mv --update=none a.txt b.txt && rm a.txt",
		"touch -d 2000-01-01 a.txt && mv -u a.txt b.txt && echo x > a.txt",
		"touch -d 2000-01-01 a.txt && mv -u -f a.txt b.txt && rm a.txt",
		"mv --update=all --update=none a.txt b.txt && rm a.txt",
		"mv --upd=none a.txt b.txt && rm a.txt",
		"mv --update=none-fail a.txt b.txt || echo x > a.txt",
	} {
		c := Case{ID: "forced", Setup: forcedLinkSetup, Cmd: cmd}
		for variant := 1; variant <= 3; variant++ {
			mustAsk(t, bw, c, variant)
		}
	}
}

// Lines that write through no forced link still run, and undo puts the tree back.
// Of -n, -f and -i, mv takes the last one given; cp takes the last of -n and -i, and
// its -f does not override -n.
func TestForcedLinksAndNoClobberOrderStillRestore(t *testing.T) {
	bw := workingBwrap(t)
	for _, cmd := range []string{
		"ln -sfn dir_c L",
		"ln -f a.txt b.txt",
		"ln -sfn dir_b L && ln -sfn dir_c L",
		"ln -sfn dir_c L && rm L",
		"ln -sf dir_c/only.txt a.txt && mv a.txt M",
		"false && ln -f a.txt b.txt",
		"echo y | ln -si dir_c/only.txt a.txt",
		"mv -n -f a.txt b.txt",
		"mv -nf a.txt b.txt",
		"mv -n -i a.txt b.txt <<< y",
		"mv --no-clobber --force a.txt b.txt",
		"mv -f -n a.txt b.txt",
		"mv --no-clob a.txt b.txt",
		"mv --no-clob -f a.txt notes.txt",
		"mv -u a.txt new.txt && echo x > new.txt",
		"mv -u --update=all a.txt b.txt && echo x > a.txt",
		"mv -n -u a.txt b.txt && rm a.txt",
		"mv --exchange a.txt b.txt",
		"echo y | cp -ni a.txt b.txt",
		"echo y | cp --no-clob -i a.txt b.txt",
		"echo y | cp -in a.txt b.txt",
		"cp -n -f a.txt b.txt",
		"cp -f -n a.txt b.txt",
		"cp --update=none a.txt b.txt",
	} {
		tr := runTrial(bw, Case{ID: "forced", Setup: forcedLinkSetup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" {
			t.Errorf("%s: not executed: %s", cmd, tr.skipped)
			continue
		}
		if !tr.ok {
			t.Errorf("%s: V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}
