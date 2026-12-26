package effects

import "testing"

// #413: git reads the paths it acts on from a file the analysis does not open, so
// the command is asked about, never taken as recoverable.
func TestGitPathspecFromFileAsks(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"git checkout --pathspec-from-file=F",
		"git checkout HEAD --pathspec-from-file=F",
		"git checkout --pathspec-from-file F",
		"git restore --pathspec-from-file=F",
		"git restore --pathspec-from-file=F --pathspec-file-nul",
		"git restore --staged --worktree --pathspec-from-file=F",
		"git restore --pathspec-file-nul",
		"git restore --pathspec-from-f=F",
		"git -C sub restore --pathspec-from-file=../F",
		"git stash push --pathspec-from-file=F",
		"git rm -f --pathspec-from-file=F",
		"echo F | xargs -I{} git restore --pathspec-from-file={}",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class == Recoverable {
			t.Errorf("%q: recoverable, want it asked about", cmd)
		}
	}
}
