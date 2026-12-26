package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// "rm -r L/" and "chmod -R L" with a trailing slash act on what a link leads to. The
// check for that must run for every route to the operand: a link already on disk that
// the line repoints (the removal "ln -f" records makes the path look gone), an
// abbreviated --recursive, and a link made inside a folder the line then moves (#397).
func TestRecursiveActionThroughALinkAsksOnEveryRoute(t *testing.T) {
	wd := fixture(t)
	if err := os.Symlink("logs", filepath.Join(wd, "L")); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		// a link on disk, repointed by the line
		"ln -sfn src L && rm -rf L/",
		"ln -sfn src L && rm -r L/",
		"ln -sfT src L && rm -rf L/",
		"ln -sf --no-dereference src L && rm -rf L/",
		"ln -nsf src L && rm -rf L/",
		"ln -s logs C && ln -sfn src C && rm -rf C/",
		"ln -sfn src L && chmod -R 700 L",
		"ln -sfn src L && chmod -R 700 L/",
		// a link on disk, no change by the line, abbreviated option
		"rm --rec L/",
		"rm --recu L/",
		"rm --recursive L/",
		"ln -s logs C && rm --recurs C/",
		"chmod --rec 700 L/",
		// a link made in a folder the line made, then moved
		"mkdir x && ln -s ../logs x/C && mv x y && rm -rf y/C/",
		"mkdir x && ln -s ../logs x/C && mv x y && chmod -R 700 y/C",
	} {
		if got := analyze(t, wd, cmd, false).Verdict().Class; got != Unrecoverable {
			t.Errorf("%s: class %v, want Unrecoverable", cmd, got)
		}
	}
	// the neighbours that remove or change only the link itself still run
	for _, cmd := range []string{
		"rm -r L",
		"rm --recursive L",
		"ln -sfn src L && rm L",
		"ln -sfn src L && rm -r L",
	} {
		if got := analyze(t, wd, cmd, false).Verdict().Class; got == Unrecoverable {
			t.Errorf("%s: asks, but it acts on the link alone", cmd)
		}
	}
}
