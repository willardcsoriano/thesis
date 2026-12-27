package effects

import (
	"reflect"
	"strings"
	"testing"
)

// #407: the rules for push, branch, tag, fetch, remote, worktree, submodule and
// notes matched option names exactly or by a loose prefix test, so an
// abbreviation git accepts could hide a write from them. Each form here is
// judged as its full line is, or is asked about.

func TestAbbreviatedGitOptionsOfTheOtherSubcommandsAreJudgedAsTheFullOption(t *testing.T) {
	wd := gitRepoFixture(t)
	for _, tc := range []struct{ full, opt string }{
		{"git push --force origin main", "--force"},
		{"git push origin main --force", "--force"},
		{"git push --force-with-lease origin main", "--force-with-lease"},
		{"git push --delete origin topic", "--delete"},
		{"git push --mirror origin", "--mirror"},
		{"git push --prune origin", "--prune"},
		{"git push --receive-pack=x origin", "--receive-pack"},
		{"git branch --force topic HEAD", "--force"},
		{"git branch --delete topic", "--delete"},
		{"git branch --move topic other", "--move"},
		{"git branch --copy topic other", "--copy"},
		{"git branch --set-upstream-to=origin/main", "--set-upstream-to"},
		{"git branch --unset-upstream", "--unset-upstream"},
		{"git branch --edit-description", "--edit-description"},
		{"git tag --delete v1", "--delete"},
		{"git tag --force v1", "--force"},
		{"git fetch --prune", "--prune"},
		{"git fetch --prune-tags", "--prune-tags"},
		{"git fetch --force origin", "--force"},
		{"git fetch --upload-pack=x origin", "--upload-pack"},
		{"git remote update --prune", "--prune"},
		{"git remote set-head origin --delete", "--delete"},
		{"git worktree add --force ../w2", "--force"},
		{"git worktree add ../w3 --force", "--force"},
		{"git submodule update --force", "--force"},
		{"git submodule deinit --force --all", "--force"},
		{"git notes add --force -m x", "--force"},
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

// An option these rules do not know is asked about, not read past.
func TestAnOptionOfTheOtherGitSubcommandsNotKnownIsAskedAbout(t *testing.T) {
	wd := gitRepoFixture(t)
	for _, cmd := range []string{
		"git push --frobnicate origin main",
		"git branch --frobnicate",
		"git tag --frobnicate v1",
		"git fetch --frobnicate",
		"git remote update --frobnicate",
		"git worktree add --frobnicate ../w2",
		"git submodule update --frobnicate",
		"git notes --frobnicate list",
	} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: %v %q, want it asked about", cmd, v.Class, v.Reasons)
		}
	}
}

// The ordinary forms keep their verdicts: no question for a read or a plain
// addition.
func TestKnownOptionsOfTheOtherGitSubcommandsDoNotAsk(t *testing.T) {
	wd := gitRepoFixture(t)
	for _, cmd := range []string{
		"git branch --list", "git branch --show-current", "git branch --all --verbose", "git branch --contains HEAD",
		"git branch --sort=-committerdate", "git branch --format=%'(refname)'", "git branch --merged",
		"git tag --list", "git tag --sort=-v:refname", "git tag --annotate -m msg v2", "git tag v3",
		"git fetch --all", "git fetch --tags", "git fetch --quiet", "git fetch --no-tags",
		"git remote --verbose", "git remote show origin", "git remote get-url --push origin",
		"git worktree list --porcelain",
		"git submodule status --recursive", "git submodule update --init --recursive",
		"git notes list", "git notes --ref=x list",
		"git push --dry-run origin main", "git push --set-upstream origin topic", "git push --tags origin",
	} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class == Unrecoverable {
			t.Errorf("%q asked: %q", cmd, v.Reasons)
		}
	}
}
