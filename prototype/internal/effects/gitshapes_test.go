package effects

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The branch name of a forced create is the argument after the option that creates,
// not the first operand: "git checkout -f other -b nb" starts nb at other (#470).
func TestNewBranchNameFollowsItsOption(t *testing.T) {
	cases := []struct {
		args        []string
		name, start string
		ok          bool
	}{
		{[]string{"-b", "nb"}, "nb", "HEAD", true},
		{[]string{"-b", "nb", "other"}, "nb", "other", true},
		{[]string{"other", "-b", "nb"}, "nb", "other", true},
		{[]string{"-f", "other", "-b", "nb"}, "nb", "other", true},
		{[]string{"-q", "-f", "other", "-B", "nb"}, "nb", "other", true},
		{[]string{"-f", "other", "-c", "nb"}, "nb", "other", true},
		{[]string{"-fb", "nb", "other"}, "nb", "other", true},
		{[]string{"other", "--create", "nb"}, "nb", "other", true},
		{[]string{"other", "--force-create", "nb"}, "nb", "other", true},
		// The name is part of the option itself: the operands are shifted.
		{[]string{"-bnb", "other"}, "", "", false},
		{[]string{"--create=nb", "other"}, "", "", false},
		{[]string{"other", "-bnb"}, "", "", false},
		// No name, two names, two starting points, paths after "--", a name that is an option.
		{[]string{"other"}, "", "", false},
		{[]string{"-b"}, "", "", false},
		{[]string{"-b", "nb", "-B", "other"}, "", "", false},
		{[]string{"-b", "nb", "one", "two"}, "", "", false},
		{[]string{"-b", "nb", "--", "a.txt"}, "", "", false},
		{[]string{"-b", "-f"}, "", "", false},
	}
	for _, tc := range cases {
		name, start, ok := gitNewBranchOperands(tc.args)
		if name != tc.name || start != tc.start || ok != tc.ok {
			t.Errorf("%v: got (%q, %q, %v), want (%q, %q, %v)", tc.args, name, start, ok, tc.name, tc.start, tc.ok)
		}
	}
}

// The source of a restore is read from a cluster of flags and is not a path (#470).
func TestRestoreSourceIsNotAPath(t *testing.T) {
	cases := []struct {
		args   []string
		source string
		paths  []string
	}{
		{[]string{"-s", "other", "."}, "other", []string{"."}},
		{[]string{"-qs", "other", "."}, "other", []string{"."}},
		{[]string{"-Ws", "other", "a.txt"}, "other", []string{"a.txt"}},
		{[]string{"-qWs", "other", "a.txt", "b.txt"}, "other", []string{"a.txt", "b.txt"}},
		{[]string{"-qsother", "."}, "other", []string{"."}},
		{[]string{"-q", "-Ws", "other", "deep"}, "other", []string{"deep"}},
		{[]string{"--source", "other", "."}, "other", []string{"."}},
		{[]string{"--source=other", "."}, "other", []string{"."}},
		{[]string{"-s", "other", "--", "-odd"}, "other", []string{"-odd"}},
		{[]string{"-s", "other", "--", "other"}, "other", []string{"other"}},
		{[]string{"-q", "."}, "", []string{"."}},
	}
	for _, tc := range cases {
		po, before, after, _ := gitCheckoutOperands("restore", tc.args)
		src, _ := po.val("s", "source")
		got := append(append([]string{}, before...), after...)
		if src != tc.source || !reflect.DeepEqual(got, tc.paths) {
			t.Errorf("%v: got source %q paths %q, want %q %q", tc.args, src, got, tc.source, tc.paths)
		}
	}
}

// A checkout or a switch has no -s: "-" is the previous branch and the value of
// --conflict is not an operand.
func TestCheckoutOperandsReadOptionValues(t *testing.T) {
	_, before, after, dashed := gitCheckoutOperands("checkout", []string{"-q", "--conflict", "diff3", "-", "--", "a.txt"})
	if !reflect.DeepEqual(before, []string{"@{-1}"}) || !reflect.DeepEqual(after, []string{"a.txt"}) || !dashed {
		t.Errorf("got %q %q %v", before, after, dashed)
	}
	_, before, _, _ = gitCheckoutOperands("switch", []string{"-f", "other"})
	if !reflect.DeepEqual(before, []string{"other"}) {
		t.Errorf("got %q", before)
	}
	// Only the first operand is a branch: a later "-" is a file of that name.
	_, before, _, _ = gitCheckoutOperands("checkout", []string{"-", "-"})
	if !reflect.DeepEqual(before, []string{"@{-1}", "-"}) {
		t.Errorf("got %q", before)
	}
	_, before, _, _ = gitCheckoutOperands("restore", []string{"-q", "-"})
	if !reflect.DeepEqual(before, []string{"-"}) {
		t.Errorf("got %q", before)
	}
}

// untrackedRepo is a repository with a file that only the branch "other" commits, and a
// file of that name in the working tree that git does not track.
func untrackedRepo(t *testing.T) string {
	t.Helper()
	parent := t.TempDir()
	wd := filepath.Join(parent, "work")
	if err := os.MkdirAll(wd, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		if out, err := execIn(wd, "git", append([]string{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	put := func(p, body string) {
		t.Helper()
		full := filepath.Join(wd, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	put("base.txt", "base\n")
	git("add", ".")
	git("commit", "-qm", "base")
	git("checkout", "-q", "-b", "other")
	put("gone.txt", "theirs\n")
	put("deep/x", "theirs\n")
	git("add", ".")
	git("commit", "-qm", "other")
	git("checkout", "-q", "main")
	put("gone.txt", "mine\n")
	return wd
}

// A line that would put another commit's file over one git does not track either
// names that file or asks (#470): none of these is read as nothing to lose.
func TestUntrackedFileShapesNameItOrAsk(t *testing.T) {
	wd := untrackedRepo(t)
	if err := os.Symlink(filepath.Join(wd, "gone.txt"), filepath.Join(wd, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"git restore -qs other .",
		"git restore -Ws other gone.txt",
		"git restore -s other " + wd + "/gone.txt",
		"git checkout other -- " + wd + "/gone.txt",
		"git checkout -f other -b nb",
		"git switch -f other -c nb",
	} {
		a := analyze(t, wd, line, true)
		var wrote bool
		for _, e := range a.Effects {
			if e.Kind == Write && strings.HasSuffix(e.Path, "/gone.txt") {
				wrote = true
			}
		}
		if !wrote && len(a.Issues) == 0 {
			t.Errorf("%s: neither names gone.txt nor asks: %v", line, rel(wd, a))
		}
	}
}

// What git is not asked to resolve, the line does not resolve: a start point of
// A...B, and a name that is a branch and a tag.
func TestUntrackedShapesAskWhenNotRead(t *testing.T) {
	wd := untrackedRepo(t)
	if out, err := execIn(wd, "git", "tag", "other", "HEAD"); err != nil {
		t.Fatalf("tag: %v\n%s", err, out)
	}
	if out, err := execIn(wd, "git", "branch", "third", "main"); err != nil {
		t.Fatalf("branch: %v\n%s", err, out)
	}
	for _, line := range []string{
		"git checkout -f other...third",
		"git switch -f --detach other...third",
		"git restore -s other...third .",
		"git checkout -f other",
		"git switch -f other",
	} {
		a := analyze(t, wd, line, true)
		if len(a.Issues) == 0 {
			t.Errorf("%s: no issue: %v", line, rel(wd, a))
		}
	}
}

// A link where the commit has a folder or a file: undo saves only a link to a file.
func TestUntrackedLinkInTheWayAsksUnlessItIsToAFile(t *testing.T) {
	wd := untrackedRepo(t)
	real := filepath.Join(wd, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "x"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(wd, "deep")); err != nil {
		t.Fatal(err)
	}
	a := analyze(t, wd, "git checkout -f other", true)
	if len(a.Issues) == 0 {
		t.Errorf("a link to a folder where the commit has a folder: no issue: %v", rel(wd, a))
	}

	wd = untrackedRepo(t)
	if err := os.Remove(filepath.Join(wd, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/nonexistent-link-target", filepath.Join(wd, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	a = analyze(t, wd, "git checkout -f other", true)
	if len(a.Issues) == 0 {
		t.Errorf("a dangling link where the commit has a file: no issue: %v", rel(wd, a))
	}

	wd = untrackedRepo(t)
	if err := os.Remove(filepath.Join(wd, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "target"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", filepath.Join(wd, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	a = analyze(t, wd, "git checkout -f other", true)
	var wrote bool
	for _, e := range a.Effects {
		if e.Kind == Write && strings.HasSuffix(e.Path, "/gone.txt") {
			wrote = true
		}
	}
	if !wrote {
		t.Errorf("a link to a file: gone.txt is not named: %v (issues %v)", rel(wd, a), a.Issues)
	}
}
