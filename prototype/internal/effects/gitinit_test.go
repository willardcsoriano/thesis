package effects

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// git init makes a .git folder, and git init NEW makes NEW too. Each is recorded
// as a create so undo takes it back; a folder that already holds a repository is
// left alone; forms that put the repository elsewhere ask (#486).
func TestGitInitRecordsWhatItMakes(t *testing.T) {
	wd := t.TempDir()
	os.MkdirAll(filepath.Join(wd, "plain"), 0o755)
	os.MkdirAll(filepath.Join(wd, "repo", ".git"), 0o755)

	makes := []struct {
		cmd  string
		want []string
	}{
		{"git init", []string{"create .git"}},
		{"git init -q", []string{"create .git"}},
		{"git init -b main", []string{"create .git"}},
		{"git init --initial-branch=main -q", []string{"create .git"}},
		{"git init -bmain", []string{"create .git"}},
		{"git init --quiet --shared", []string{"create .git"}},
		{"git init plain", []string{"create plain/.git"}},
		{"git -C plain init -q", []string{"create plain/.git"}},
		{"git init -- plain", []string{"create plain/.git"}},
		{"git init fresh", []string{"create fresh", "create fresh/.git"}},
		{"git init a/b/c", []string{"create a", "create a/b", "create a/b/c", "create a/b/c/.git"}},
		{"git -C fresh init", []string{"create fresh", "create fresh/.git"}},
		{"mkdir x && git init x", []string{"create x", "create x/.git"}},
	}
	for _, c := range makes {
		a := analyze(t, wd, c.cmd, false)
		got := rel(wd, a)
		if !slices.Equal(got, c.want) || len(a.Issues) != 0 {
			t.Errorf("%s: effects %v, issues %v; want %v and no issue", c.cmd, got, a.Issues, c.want)
		}
	}

	// A folder that already holds a repository gets nothing to take back.
	for _, cmd := range []string{"git init repo", "git -C repo init -q"} {
		a := analyze(t, wd, cmd, false)
		if got := rel(wd, a); len(got) != 0 || len(a.Issues) != 0 {
			t.Errorf("%s: effects %v, issues %v; want none", cmd, got, a.Issues)
		}
	}

	// Forms that put the repository somewhere else, or fill it from a template,
	// are not followed, so they ask.
	for _, cmd := range []string{
		"git init --bare",
		"git init --bare fresh",
		"git init --separate-git-dir=../elsewhere",
		"git init --separate-git-dir ../elsewhere",
		"git init --template=/etc/skel",
		"git init --template /etc/skel",
		"git init --no-such-option",
		"git init a b",
		"git --git-dir=../x init",
		"GIT_DIR=../x git init",
		"GIT_WORK_TREE=../x git init",
		"export GIT_DIR=../x; git init",
		"env GIT_DIR=../x git init",
	} {
		if a := analyze(t, wd, cmd, false); len(a.Issues) == 0 {
			t.Errorf("%s: no issue, so it reads as safe: %v", cmd, rel(wd, a))
		}
	}
}
