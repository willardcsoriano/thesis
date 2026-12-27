package effects

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// #390: git takes any unique prefix of a long option, so `git reset --har` runs
// `git reset --hard`. An abbreviation must be judged as the full option is, or
// asked about.

func gitRepoFixture(t *testing.T) string {
	t.Helper()
	wd := fixture(t)
	for _, c := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"}} {
		if out, err := execIn(wd, "git", c...); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(wd, "a.txt"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return wd
}

// prefixes returns every prefix of a long option from "--x" up to the full name.
func prefixes(opt string) []string {
	var out []string
	for n := 3; n <= len(opt); n++ {
		out = append(out, opt[:n])
	}
	return out
}

func TestAbbreviatedGitOptionsAreJudgedAsTheFullOption(t *testing.T) {
	wd := gitRepoFixture(t)
	for _, tc := range []struct{ full, opt string }{
		{"git reset -q --hard", "--hard"},
		{"git -C . reset --hard", "--hard"},
		{"git checkout --force", "--force"},
		{"git checkout --force -- a.txt", "--force"},
		{"git restore --worktree a.txt", "--worktree"},
		{"git switch --discard-changes main", "--discard-changes"},
		{"git stash --include-untracked", "--include-untracked"},
		{"git stash push --include-untracked", "--include-untracked"},
		{"git stash --all", "--all"},
	} {
		want := analyze(t, wd, tc.full, true)
		for _, p := range prefixes(tc.opt) {
			cmd := strings.Replace(tc.full, tc.opt, p, 1)
			t.Run(cmd, func(t *testing.T) {
				got := analyze(t, wd, cmd, true)
				switch gv, wv := got.Verdict(), want.Verdict(); {
				case gv.Class == wv.Class && reflect.DeepEqual(rel(wd, got), rel(wd, want)):
				case gv.Class == Unrecoverable && wv.Class != Unrecoverable:
					// Asking where the full form does not is safe; losing is not.
				default:
					t.Errorf("%q: %v %v, but %q: %v %v", cmd, gv.Class, rel(wd, got), tc.full, wv.Class, rel(wd, want))
				}
			})
		}
	}
}

// The prefixes that git itself accepts, and so the ones that lose files, are
// judged as the full option and not merely asked about.
func TestAnAbbreviationThatGitAcceptsIsExpandedNotJustAsked(t *testing.T) {
	wd := gitRepoFixture(t)
	for _, cmd := range []string{"git reset -q --har", "git reset --ha", "git checkout --forc", "git checkout --for", "git switch --discard"} {
		a := analyze(t, wd, cmd, true)
		if v := a.Verdict(); v.Class != RecoverableWithCapture || !slices.Contains(rel(wd, a), "write a.txt") {
			t.Errorf("%q: %v %v %q, want the edit captured", cmd, v.Class, rel(wd, a), v.Reasons)
		}
	}
	for _, cmd := range []string{"git stash --incl", "git stash --inc", "git stash push --incl", "git stash --al",
		"git stash push -m msg --incl", "git stash save msg --incl", "git stash push --message=m --incl"} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: %v %q, want it asked about", cmd, v.Class, v.Reasons)
		}
	}
}

func TestAGitOptionNotKnownIsAskedAbout(t *testing.T) {
	wd := gitRepoFixture(t)
	for _, cmd := range []string{
		"git reset --frobnicate",
		"git reset --no-",  // a bare prefix of every negation
		"git switch --for", // force and force-create
		"git stash --frob",
		"git restore --s", // source, staged and others
	} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: %v %q, want it asked about", cmd, v.Class, v.Reasons)
		}
	}
}

func TestGitOptionsThatAreKnownDoNotAsk(t *testing.T) {
	wd := gitRepoFixture(t)
	for _, cmd := range []string{
		"git reset --soft HEAD", "git reset --mixed", "git reset --quiet", "git reset --no-refresh",
		"git checkout --quiet main", "git checkout --no-track main", "git switch --quiet main",
		"git restore --staged a.txt", "git restore --stag a.txt", "git stash list", "git stash show --stat",
		"git reset -- a.txt", "git checkout main -- a.txt --not-an-option-after-dashes",
	} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class == Unrecoverable {
			t.Errorf("%q asked: %q", cmd, v.Reasons)
		}
	}
}

func TestGitLongOptions(t *testing.T) {
	for _, tc := range []struct {
		sub     string
		in, out []string
		unknown string
	}{
		{"reset", []string{"--har", "-q"}, []string{"--hard", "-q"}, ""},
		// An abbreviation right after an option may be that option's value (#434).
		{"reset", []string{"-q", "--har"}, []string{"-q", "--hard"}, ""},
		{"reset", []string{"--quiet", "--har"}, []string{"--quiet", "--har"}, "--har"},
		{"tag", []string{"-m", "--forma", "-d", "v1"}, []string{"-m", "--forma", "-d", "v1"}, "--forma"},
		{"tag", []string{"--cleanup", "--forma", "-d", "v1"}, []string{"--cleanup", "--forma", "-d", "v1"}, "--forma"},
		{"tag", []string{"-m", "--forma", "-d", "v1"}, []string{"-m", "--forma", "-d", "v1"}, "--forma"},
		{"tag", []string{"--cleanup=strip", "--forma=x"}, []string{"--cleanup=strip", "--format=x"}, ""},
		{"tag", []string{"--cleanup", "--format", "x"}, []string{"--cleanup", "--format", "x"}, ""},
		{"reset", []string{"--hard"}, []string{"--hard"}, ""},
		{"reset", []string{"--pathspec-from=f.txt"}, []string{"--pathspec-from-file=f.txt"}, ""},
		{"reset", []string{"--no-ref"}, []string{"--no-refresh"}, ""},
		{"reset", []string{"HEAD", "--", "--zzz"}, []string{"HEAD", "--", "--zzz"}, ""},
		{"reset", []string{"--zzz"}, []string{"--zzz"}, "--zzz"},
		{"switch", []string{"--force"}, []string{"--force"}, ""}, // exact beats force-create
		{"switch", []string{"--for"}, []string{"--for"}, "--for"},
		{"stash", []string{"--incl"}, []string{"--include-untracked"}, ""},
		{"stash", []string{"push", "--incl"}, []string{"push", "--include-untracked"}, ""},
		{"stash", []string{"push", "-m", "msg", "--incl"}, []string{"push", "-m", "msg", "--include-untracked"}, ""},
		{"stash", []string{"save", "msg", "--incl"}, []string{"save", "msg", "--include-untracked"}, ""},
		{"stash", []string{"-m", "list", "--incl"}, []string{"-m", "list", "--include-untracked"}, ""},
		{"stash", []string{"push", "--message", "list", "--incl"}, []string{"push", "--message", "list", "--include-untracked"}, ""},
		{"stash", []string{"save", "list", "--incl"}, []string{"save", "list", "--include-untracked"}, ""},
		{"stash", []string{"show", "--incl"}, []string{"show", "--incl"}, ""}, // other options than push's
		{"stash", []string{"pop", "--zzz"}, []string{"pop", "--zzz"}, ""},
		{"clean", []string{"--forc"}, []string{"--forc"}, ""}, // its own parser decides
	} {
		got, unknown := gitLongOptions(tc.sub, tc.in)
		if unknown != tc.unknown || (unknown == "" && !reflect.DeepEqual(got, tc.out)) {
			t.Errorf("%s %q: got %q unknown %q, want %q unknown %q", tc.sub, tc.in, got, unknown, tc.out, tc.unknown)
		}
	}
}
