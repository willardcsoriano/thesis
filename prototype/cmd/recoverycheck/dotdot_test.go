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
		"rm lk2//./../z.txt",
		"mv lk2 lk3 && rm lk3/../z.txt",
		"cp -P lk2 lk3 && rm lk3/../z.txt",
		"mv lk2 dir_a/ && rm dir_a/lk2/../z.txt",
		"ln -sfn dir_a lk2 && touch lk2/../after.txt",
		"env -C lk2/.. rm z.txt",
		"bash -c 'rm lk2/../z.txt'",
		"truncate -s0 lk2/../z.txt",
		"sed -i s/s/S/ lk2/../z.txt",
		"cd lk2 && sed -i s/t/T/ ../z.txt",
		"echo y | tee lk2/../z.txt",
		"sort -o lk2/../z.txt z.txt",
		"find lk2/.. -maxdepth 1 -name z.txt -delete",
		"cd lk2 && find .. -name z.txt -delete",
		"echo lk2/../z.txt | xargs rm",
		"cd lk2 && rm ../*.txt",
		"rm lk2/../*.txt",
		"gzip lk2/../z.txt",
		"tar -cf o.tar --remove-files -C lk2 ../z.txt",
		"tar -cf o.tar z.txt && tar -xf o.tar -C lk2/..",
		"rsync --remove-source-files lk2/../z.txt got.txt",
		"cd -P lk2/.. && rm z.txt",
		"set -P && cd lk2/.. && rm z.txt",
		"install -m 644 z.txt lk2/../inst.txt",
		"cp -t lk2/.. dir_a/item.txt",
		"cp --target-directory=lk2/.. dir_a/item.txt",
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

// Git is given its operands as paths too, from the folder it runs in.
func TestDotDotAfterASymlinkUnderGitAsksOrRestores(t *testing.T) {
	bw := workingBwrap(t)
	setup := dotdotSetup + " && git init -q && git config user.email t@example.invalid && git config user.name t" +
		" && git add . && git commit -qm a && echo changed >> sub/z.txt && echo new > sub/new.txt"
	for _, cmd := range []string{
		"cd lk2 && git rm -f ../z.txt",
		"cd lk2 && git mv ../z.txt ../moved.txt",
		"cd lk2 && git checkout -- ../z.txt",
		"cd lk2 && git restore ../z.txt",
		"cd lk2 && git clean -fd ..",
		"git -C lk2/.. clean -fd",
		"git -C lk2/.. reset --hard",
		"git checkout -- lk2/../z.txt",
		"git rm -f lk2/../z.txt",
	} {
		tr := runTrial(bw, Case{ID: "dotdot-git", Setup: setup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if tr.skipped != "" && !strings.HasPrefix(tr.skipped, askedPrefix) {
			t.Errorf("%s: not executed for another reason: %s", cmd, tr.skipped)
			continue
		}
		if tr.skipped == "" && !tr.ok {
			t.Errorf("%s: ran and V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		}
	}
}
