package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// linkCopyFixture is the standard fixture with two directories, a link to one of
// them (lnk), a link inside dir_b to the other, and links that lead nowhere or to a
// file.
func linkCopyFixture(t *testing.T) string {
	t.Helper()
	wd := fixture(t)
	for i, d := range []string{"dir_a", "dir_b", "dir_c"} {
		if err := os.MkdirAll(filepath.Join(wd, d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wd, d, "item.txt"), []byte(strings.Repeat("x", (i+1)*4)+d+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	symlink(t, "dir_b", filepath.Join(wd, "lnk"))
	symlink(t, "../dir_a", filepath.Join(wd, "dir_b", "link"))
	symlink(t, "nowhere", filepath.Join(wd, "broken"))
	symlink(t, "a.txt", filepath.Join(wd, "flink"))
	return wd
}

// A copy through a symlink acts on the directory the link leads to: cp follows a
// source written "lnk/", "lnk/." or under -H or -L, and rsync and an archive cp
// work in a destination link's directory, not on the link (#293). Each of these
// resolves, with the effects on the directory and none on the link.
func TestCopiesThroughASymlinkResolve(t *testing.T) {
	runRuleCasesIn(t, linkCopyFixture(t), []ruleCase{
		{"cp -r lnk/. dir_c", false, RecoverableWithCapture, []string{"write dir_c/item.txt"}, []string{"create dir_c/lnk"}},
		{"cp -a lnk/. dir_c", false, RecoverableWithCapture, []string{"write dir_c/item.txt", "metadata dir_c"}, nil},
		{"cp -r lnk/ out", false, Recoverable, []string{"create out", "create out/item.txt"}, nil},
		{"cp -r lnk/ dir_c", false, Recoverable, []string{"create dir_c/lnk", "create dir_c/lnk/item.txt"}, nil},
		{"cp -rH lnk out", false, Recoverable, []string{"create out", "create out/item.txt"}, nil},
		// Without a slash or -H/-L, cp copies the link itself.
		{"cp -r lnk out", false, Recoverable, []string{"create out"}, []string{"create out/item.txt"}},
		{"cp -a dir_a/. lnk", false, RecoverableWithCapture, []string{"metadata dir_b", "write dir_b/item.txt"}, []string{"metadata lnk", "write lnk"}},
		{"cp -a dir_a/. lnk/", false, RecoverableWithCapture, []string{"metadata dir_b", "write dir_b/item.txt"}, []string{"metadata lnk"}},
		{"rsync -a dir_a/ lnk/", true, RecoverableWithCapture, []string{"write dir_b/item.txt"}, []string{"write lnk", "metadata lnk"}},
		{"rsync -a dir_a/ lnk", true, RecoverableWithCapture, []string{"write dir_b/item.txt"}, []string{"write lnk", "metadata lnk"}},
		// A link beside the copy changes nothing about it.
		{"cp -r dir_a lnk", false, Recoverable, []string{"create lnk/dir_a"}, nil},
	})
}

// What cannot be listed from the disk asks: a link that leads nowhere, to a file when
// written with a slash, or that the line changed; a copy into itself through a link;
// -L meeting a link to a directory in the tree; and a destination an earlier part of
// the line removed, which rsync's dry run still finds on the disk (#293).
func TestCopiesThroughASymlinkAsk(t *testing.T) {
	wd := linkCopyFixture(t)
	for _, tc := range []struct{ cmd, why string }{
		{"cp -r broken/ out", "leads nowhere"},
		{"cp -rH broken out", "leads nowhere"},
		{"cp -r flink/ out", "trailing slash on a symlink to a file"},
		{"rm -r dir_b && cp -r lnk/ out", "removes, moves or makes"},
		{"mv dir_b dir_x && cp -r lnk/ out", "removes, moves or makes"},
		{"rm lnk; cp -r lnk/ out", "removes, moves or makes"}, // a removal that may not have happened
		{"cp -r lnk/. lnk", "into itself"},
		{"cp -r lnk/. dir_b", "into itself"},
		{"cp -r dir_b/. lnk", "into itself"},
		{"cp -rL dir_b out", "-L meets a link inside the tree"},
		{"cp -rL lnk out", "-L meets a link inside the tree"}, // the link inside dir_b
		{"rm -r dir_c && rsync -a dir_a/ dir_c/", "removes or moves the destination"},
		{"mv dir_c x && rsync -a dir_a/ dir_c/", "removes or moves the destination"},
		{"rm dir_c/item.txt && rsync -a dir_a/ dir_c/", "removes or moves the destination"},
		{"rm -r dir_b && rsync -a dir_a/ lnk/", "removes or moves the destination"},
		{"rm lnk && rsync -a dir_a/ lnk/", "removes or moves the destination"},
		{"rsync -a dir_a/ broken", "does not lead to a directory"},
		{"rsync -a dir_a/ flink", "dry run failed"},
		{"cp -a dir_a/. broken", "does not lead to a directory"},
		{"cp -rHP lnk out", "the last one decides"},
		{"cp -rLP lnk out", "the last one decides"},
		{"cp -Ha lnk out", "the last one decides"},
		{"ln -sfn dir_c lnk && cp -r dir_a/. lnk", "symlink"},
		{"ln -sfn dir_c lnk && rsync -a dir_a/ lnk/", "removes or moves the destination"},
		{"ln -s dir_c lnk2 && cp -a dir_a/. lnk2", "made"},
		{"ln -s dir_c lnk2 && rsync -a dir_a/ lnk2/", "made"},
		{"mkdir x && ln -s ../dir_c x/l && cp -a dir_a/. x/l", "made"},
		{"mkdir x && ln -s ../dir_c x/l && cp -a x/l/. dir_a", "made"},
		{"mv lnk lnk2 && cp -r dir_a/. lnk2", "made"},
		{"cp -a lnk lnk2 && cp -r dir_a/. lnk2", "made"},
	} {
		a := analyze(t, wd, tc.cmd, true)
		if v := a.Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: %v, want it to ask: %v", tc.cmd, v.Class, rel(wd, a))
			continue
		}
		found := false
		for _, is := range a.Issues {
			found = found || strings.Contains(is.Reason, tc.why)
		}
		if !found {
			t.Errorf("%s: asks for another reason, want %q: %+v", tc.cmd, tc.why, a.Issues)
		}
	}
}

// A removal that does not touch the copy's destination leaves the line resolved.
func TestRemovalElsewhereBeforeRsyncStaysResolved(t *testing.T) {
	wd := linkCopyFixture(t)
	for _, cmd := range []string{
		"rm dir_a/item.txt && rsync -a dir_b/ dir_c/", // the source, not the destination
		"rm a.txt && rsync -a dir_a/ dir_c/",
	} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class == Unrecoverable {
			t.Errorf("%s: asks: %v", cmd, v.Reasons)
		}
	}
}

// ln -n treats a last operand that is a link to a directory as a file to replace,
// but not when it is written "lnk/" or "lnk/.", which name the directory the link
// leads to: the new link goes inside it and replaces the file there (#446).
func TestLnNoDereferenceOnADirectorySpelling(t *testing.T) {
	wd := linkCopyFixture(t)
	if err := os.WriteFile(filepath.Join(wd, "dir_b", "a.txt"), []byte("precious\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runRuleCasesIn(t, wd, []ruleCase{
		{"ln -sfn a.txt lnk/", false, RecoverableWithCapture, []string{"remove lnk/a.txt"}, []string{"remove lnk"}},
		{"ln -sfn ../a.txt lnk/.", false, RecoverableWithCapture, []string{"remove lnk/a.txt"}, []string{"remove lnk"}},
		{"ln -snf a.txt lnk/", false, RecoverableWithCapture, []string{"remove lnk/a.txt"}, []string{"remove lnk"}},
		{"ln -sf --no-dereference a.txt ./lnk/", false, RecoverableWithCapture, []string{"remove lnk/a.txt"}, []string{"remove lnk"}},
		// Written without a slash, -n replaces the link itself.
		{"ln -sfn a.txt lnk", false, RecoverableWithCapture, []string{"remove lnk"}, []string{"remove lnk/a.txt"}},
	})
}

// GNU cp and ln read an unambiguous prefix of a long option as that option, so
// --no-deref is --no-dereference and --arch is --archive; one that names no single
// option, with a link among the operands, asks (#446).
func TestAbbreviatedLongOptionsOfCpAndLn(t *testing.T) {
	wd := linkCopyFixture(t)
	for _, cmd := range []string{
		"cp -rL --no-deref lnk out",
		"cp -rL --no-dere lnk out",
		"cp -rH --no-d lnk out",
		"cp -r --dereference --no-deref lnk out",
		"cp -rL --arch lnk out",
		"cp -rH --archiv lnk out",
	} {
		a := analyze(t, wd, cmd, false)
		if v := a.Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: %v, want it to ask (-L/-H against -P/-a): %v", cmd, v.Class, rel(wd, a))
		}
	}
	for _, cmd := range []string{"cp -r --no- lnk out", "cp -r --no-bogus lnk out", "ln -s --no- a.txt lnk"} {
		a := analyze(t, wd, cmd, false)
		if v := a.Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: %v, want it to ask: %v", cmd, v.Class, rel(wd, a))
		}
	}
	// An abbreviation that leaves the meaning alone still resolves.
	runRuleCasesIn(t, wd, []ruleCase{
		{"cp -r --recurs dir_a out", false, Recoverable, []string{"create out"}, nil},
		{"cp -rH --no-clob lnk out", false, Recoverable, []string{"create out", "create out/item.txt"}, nil},
	})
}

// A copy or rsync into a link to a directory is recorded under the directory the
// link leads to, so a later part naming the copied files by the link's name, or
// working inside it, asks instead of looking for them where they are not (#446).
func TestLaterPartsThroughALinkCopiedInto(t *testing.T) {
	wd := linkCopyFixture(t)
	if err := os.WriteFile(filepath.Join(wd, "dir_a", "only.txt"), []byte("onlya\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"cp -r dir_a/. lnk && cp lnk/only.txt a.txt",
		"cp -r dir_a/. lnk && mv lnk/only.txt a.txt",
		"cp -r dir_a/. lnk/ && mv lnk/only.txt a.txt",
		"cp -r dir_a/. lnk/ ; mv lnk/only.txt a.txt",
		"cp -r dir_a/. lnk && cd lnk && mv only.txt ../a.txt",
		"rsync -a dir_a/ lnk/ && mv lnk/only.txt a.txt",
		"rsync -a dir_a/ lnk && mv lnk/only.txt b.txt",
		"rsync -a a.txt lnk && mv lnk/a.txt b.txt",
		"rsync -a a.txt lnk/ && mv lnk/a.txt b.txt",
		"cp -r dir_a/. lnk && mv --target-directory=lnk b.txt",
	} {
		a := analyze(t, wd, cmd, true)
		if v := a.Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: %v, want it to ask: %v", cmd, v.Class, rel(wd, a))
		}
	}
	// Names that do not go through the link stay resolved.
	for _, cmd := range []string{
		"cp -r dir_a/. lnk && mv a.txt b.txt",
		"cp -r dir_a/. lnk && mv dir_b/item.txt b.txt",
		"cp -r dir_a/. lnk && cat lnk/item.txt",
	} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class == Unrecoverable {
			t.Errorf("%s: asks: %v", cmd, v.Reasons)
		}
	}
}
