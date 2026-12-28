package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// spellingFixture adds to the shared fixture the links the issue's lines go through:
// bk is a link to backup, lk to a folder reached with a ".." after it, and ld to s.
func spellingFixture(t *testing.T) string {
	t.Helper()
	wd := fixture(t)
	for _, d := range []string{"backup/sub", "s", "sub/deep"} {
		if err := os.MkdirAll(filepath.Join(wd, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"bk": "backup", "ld": "s", "lk2": "sub/deep"} {
		if err := os.Symlink(target, filepath.Join(wd, link)); err != nil {
			t.Fatal(err)
		}
	}
	return wd
}

func contentCaptured(a *Analysis, path string) bool {
	for _, c := range a.Plan().Captures {
		if c.Path == path && c.Mechanism == Content {
			return true
		}
	}
	return false
}

// #474: the new name of a moved file written (or removed) through another spelling
// of the same path, a link to its folder or a ".." after one. The move's undo would
// be a move back, wrong once the content at the new name changed, so the source is
// captured as bytes, exactly as when both spellings agree (#403).
func TestMovedThenOtherSpellingKeepsTheSourceBytes(t *testing.T) {
	for _, tc := range []struct{ line, src string }{
		{"mv backup/old.txt backup/x && echo n > bk/x", "backup/old.txt"},
		{"mv bk/old.txt bk/x && echo n > backup/x", "backup/old.txt"},
		{"mv bk/old.txt bk/x && echo n >> backup/x", "backup/old.txt"},
		{"mv bk/old.txt bk/x && echo n > bk/sub/../x", "backup/old.txt"},
		{"mv bk/old.txt bk/x && rm backup/x", "backup/old.txt"},
		{"mv backup/old.txt backup/x && rm bk/x", "backup/old.txt"},
		{"mv backup/old.txt backup/x && truncate -s 0 bk/x", "backup/old.txt"},
		{"mv a.txt ld/f && rm -rf s", "a.txt"},
		{"mv a.txt ld/f && echo n > s/f", "a.txt"},
		{"mv a.txt ld/f && mv s/f ld/g && echo n > s/g", "a.txt"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			wd := spellingFixture(t)
			a := analyze(t, wd, tc.line, true)
			src := filepath.Join(wd, tc.src)
			if !contentCaptured(a, src) && a.Verdict().Class == Recoverable {
				t.Errorf("%s is not captured as content and the line is called recoverable: plan %+v", tc.src, a.Plan().Captures)
			}
		})
	}
}

// A move not written through any spelling of its new name stays a plain move, and a
// write through a link to somewhere else is not matched to it.
func TestOtherSpellingControlsStayPlainMoves(t *testing.T) {
	for _, tc := range []struct{ line, src string }{
		{"mv backup/old.txt backup/x", "backup/old.txt"},
		{"mv bk/old.txt bk/x && cat backup/x", "backup/old.txt"},
		{"mv bk/old.txt bk/x && echo n > ld/x", "backup/old.txt"},
		{"mv bk/old.txt bk/x && echo n > bk/other", "backup/old.txt"},
		{"mv backup/old.txt backup/x && echo n > s/x", "backup/old.txt"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			wd := spellingFixture(t)
			a := analyze(t, wd, tc.line, true)
			src := filepath.Join(wd, tc.src)
			if contentCaptured(a, src) {
				t.Errorf("%s is captured though nothing was written at its new name", tc.src)
			}
		})
	}
}

// canonSpelling resolves the links above the last element and applies "..", and
// leaves the last element alone, since a link there is the name, not the folder.
func TestCanonSpelling(t *testing.T) {
	wd := spellingFixture(t)
	real := func(p string) string {
		r, err := filepath.EvalSymlinks(wd)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.Join(r, p)
	}
	for _, tc := range []struct{ in, want string }{
		{filepath.Join(wd, "bk/x"), real("backup/x")},
		{filepath.Join(wd, "backup/x"), real("backup/x")},
		{filepath.Join(wd, "bk/sub/../x"), real("backup/x")},
		{filepath.Join(wd, "ld/f"), real("s/f")},
		{filepath.Join(wd, "bk"), real("bk")},
		{"rel/x", "rel/x"},
	} {
		if got := canonSpelling(tc.in); got != tc.want {
			t.Errorf("canonSpelling(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// chainFixture adds links to a file, to another link, to a name not there yet, and
// with absolute and ".." targets.
func chainFixture(t *testing.T) string {
	t.Helper()
	wd := spellingFixture(t)
	for link, target := range map[string]string{
		"lf": "backup/old.txt", "la": "a.txt", "l2": "bk", "dang": "new",
		"dang2": "dang", "dangsub": "s/new", "dangabs": filepath.Join(wd, "new"),
		"abs": filepath.Join(wd, "backup"), "sub/up": "../backup", "lf2": "lf",
	} {
		if err := os.Symlink(target, filepath.Join(wd, link)); err != nil {
			t.Fatal(err)
		}
	}
	return wd
}

// A path through a link that leads to a name the line has moved away or made into
// a link reaches something else when the line runs than the disk shows now, so the
// line asks. Here bk is a link to backup.
func TestLinkToAChangedNameAsks(t *testing.T) {
	for _, line := range []string{
		"mv backup k && ln -s s backup && echo n > bk/old.txt",
		"mv backup k && ln -s k backup && echo n > bk/old.txt",
		"mv backup k && ln -s s backup && echo n >> bk/old.txt",
		"mv backup k && ln -s s backup && tee bk/old.txt < a.txt",
		"mv backup k && ln -s s backup && ln -sfn a.txt bk/old.txt",
		"mv backup k && ln -s s backup && cd bk && echo n > old.txt",
		"mv backup k && ln -s s backup && rm bk/old.txt",
		"mv backup k && ln -s s backup && rm -r bk/",
		"mv backup k && ln -s s backup && cp a.txt bk/",
		"mv backup k && ln -s s backup && mv a.txt bk/",
		"mv backup k && mkdir backup && echo n > bk/old.txt",
		"ln -s s new && mv backup k && ln -s new backup && echo n > bk/old.txt",
		"mv backup k && ln -s s backup && rm bk/*",
		"mv backup k && ln -s s backup && echo n > lf",
		"ln -s s new && echo n > dang/a.txt",
		"rm bk && echo n > l2",
		"rm lf && echo n > lf2",
		"mv backup k && ln -s s backup && echo n > abs/old.txt",
		"mv backup k && ln -s s backup && echo n > sub/up/old.txt",
	} {
		t.Run(line, func(t *testing.T) {
			wd := chainFixture(t)
			if a := analyze(t, wd, line, true); a.Verdict().Class != Unrecoverable {
				t.Errorf("%s does not ask: %+v", line, a.Plan().Captures)
			}
		})
	}
}

// A link that leads nowhere on disk may lead to a file once the line has made its
// target, which matching by spelling cannot see, so after any change the line asks.
func TestDanglingLinkAfterAChangeAsks(t *testing.T) {
	for _, line := range []string{
		"mv backup new && echo n > dang/old.txt",
		"mv backup new && echo n >> dang/old.txt",
		"mv backup new && cp a.txt dang/old.txt",
		"mv backup new && mv a.txt dang/old.txt",
		"mv backup new && echo n > dang2/old.txt",
		"mv backup new && echo n > dangabs/old.txt",
		"mv backup new && cd dang && echo n > old.txt",
		"cd sub && mv ../backup ../new && echo n > ../dang/old.txt",
		"mv a.txt new && echo n > dang",
		"mv backup new && cd dang && rm old.txt",
		"mv backup new && env -C dang rm old.txt",
		"mv backup new && find dang/ -delete",
		"mv backup new && find -H dang -type f -delete",
		"mkdir new && echo n > dang/x",
	} {
		t.Run(line, func(t *testing.T) {
			wd := chainFixture(t)
			if a := analyze(t, wd, line, true); a.Verdict().Class != Unrecoverable {
				t.Errorf("%s does not ask: %+v", line, a.Plan().Captures)
			}
		})
	}
}

// A link that leads to no name the line has changed is followed as before.
func TestLinkToAnUntouchedNameDoesNotAsk(t *testing.T) {
	for _, line := range []string{
		"mv a.txt b2.txt && echo n > bk/old.txt",
		"mv s s2 && echo n > bk/old.txt",
		"mv backup/old.txt backup/x && echo n > bk/new",
		"mv a.txt ld/f && echo n > ld/g",
		"rm sub/two.tmp && echo n > lk2/new",
		// the file a link leads to is gone: that is the moved-file bookkeeping's
		"rm a.txt && echo n > la",
		"mv a.txt b2.txt && echo n > la",
		// nothing changed before the dangling link is written through
		"echo n > dang",
		// a file the line made, written again through a link to a folder
		"echo 1 > bk/n1 && echo 2 >> bk/n1",
	} {
		t.Run(line, func(t *testing.T) {
			wd := chainFixture(t)
			if a := analyze(t, wd, line, true); a.Verdict().Class == Unrecoverable {
				t.Errorf("%s asks: %+v", line, a.Issues)
			}
		})
	}
}
