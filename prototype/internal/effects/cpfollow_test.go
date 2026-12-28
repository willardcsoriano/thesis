package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cpLinkFixture is a folder with a real directory dir_c (a file and a nested one) and
// a link C to it, and a tree T holding a link inner to dir_c and a link back to T.
func cpLinkFixture(t *testing.T) string {
	t.Helper()
	wd := t.TempDir()
	for p, body := range map[string]string{"dir_c/f": "f\n", "dir_c/sub/g": "g\n", "T/own": "o\n"} {
		full := filepath.Join(wd, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"C": "dir_c", "T/inner": "../dir_c", "T2": "T"} {
		if err := os.Symlink(target, filepath.Join(wd, link)); err != nil {
			t.Fatal(err)
		}
	}
	return wd
}

// #418: a copy that follows a link to a directory makes a directory with what is in
// it, so every one of those paths must be recorded for the undo to remove.
func TestCpFollowingALinkRecordsTheTreeItMakes(t *testing.T) {
	wd := cpLinkFixture(t)
	all := []string{"create D", "create D/f", "create D/sub", "create D/sub/g"}
	for _, tc := range []struct {
		cmd  string
		want []string
	}{
		{"cp -rL C D", all},
		{"cp -rH C D", all},
		{"cp -r --dereference C D", all},
		{"cp -RL C D", all},
		// Not following: the link is copied as a link, one new path.
		{"cp -r C D", []string{"create D"}},
		{"cp -rP C D", []string{"create D"}},
		// -H follows only the link named, so an inner link is one file.
		{"cp -rH T D", []string{"create D", "create D/inner", "create D/own"}},
		{"cp -rH T2 D", []string{"create D", "create D/inner", "create D/own"}},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			a := analyze(t, wd, tc.cmd, false)
			if len(a.Issues) != 0 {
				t.Fatalf("issues: %+v", a.Issues)
			}
			if got := rel(wd, a); strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Errorf("effects = %v, want %v", got, tc.want)
			}
		})
	}
}

// What cannot be listed beforehand asks.
func TestCpFollowingWhatCannotBeListedAsks(t *testing.T) {
	wd := cpLinkFixture(t)
	if err := os.Symlink("..", filepath.Join(wd, "dir_c", "back")); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"ln -s dir_c L && cp -rL L D",                 // a link the line made
		"ln -s dir_c L && cp -rH L D",                 // the same, command-line only
		"mkdir M && ln -s ../dir_c M/x && cp -rL M D", // a link made inside the tree
		"cp -rL dir_c D",                              // a link in the tree leading back above it
		"cp -rL T D",                                  // -L copies the folder a link in the tree points at
		"cp -rL C dir_c/new",                          // into the folder the link points at
		"cp -rH C dir_c",
		"cp -rLP C D", // follows and keeps: which is last is not read
		"cp -aL C D",
	} {
		a := analyze(t, wd, cmd, false)
		if len(a.Issues) == 0 {
			t.Errorf("%q: no issue raised (effects %v)", cmd, rel(wd, a))
		}
	}
}

// #438: a copy that follows a link and also keeps links says in the line which of the
// two comes last, and that is not read. -d keeps links as -P does, and GNU cp takes a
// long option typed in part (--no-dere, --arch), so each spelling asks.
func TestCpFollowingWithAnotherSpellingOfKeepingLinksAsks(t *testing.T) {
	wd := cpLinkFixture(t)
	for _, cmd := range []string{
		"cp -rLd C D",
		"cp -rHd C D",
		"cp -r -L -d C D",
		"cp -rL -d C D",
		"cp -rLdf C D",
		"cp -rL --no-dere C D",
		"cp -rL --no-deref T D",
		"cp -rL --arch C D",
		"cp -rLd T D",
		"cp -rLd T/. D",
	} {
		a := analyze(t, wd, cmd, false)
		if len(a.Issues) == 0 {
			t.Errorf("%q: no issue raised (effects %v)", cmd, rel(wd, a))
		}
	}
	// Following alone, and keeping alone, are still read; so is a link the line made
	// when nothing follows it.
	for _, cmd := range []string{"cp -rL C D", "cp -rd C D", "cp -rL --dereference C D", "ln -s dir_c L && cp -r L D"} {
		a := analyze(t, wd, cmd, false)
		if len(a.Issues) != 0 {
			t.Errorf("%q: asks (%v)", cmd, a.Issues)
		}
	}
}
