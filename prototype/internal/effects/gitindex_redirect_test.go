package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// The index is copied from the repository found around the folder. A command given
// another repository (--git-dir, --work-tree, GIT_DIR) changes an index that copy
// would not be of, so it must ask rather than read as safe (#432, #393).
func TestGitIndexCommandsNamingARepositoryAsk(t *testing.T) {
	work := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}} {
		if out, err := execIn(work, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(work, "a.txt"), []byte("a"), 0o644)
	for _, args := range [][]string{{"add", "."}, {"commit", "-qm", "x"}} {
		if out, err := execIn(work, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(work, "a.txt"), []byte("b"), 0o644)

	asks := []string{
		"git --git-dir=.git add a.txt",
		"git --git-dir .git --work-tree . add -A",
		"git --git-dir=.git rm --cached a.txt",
		"git --git-dir=.git --work-tree=. restore --staged a.txt",
		"git --git-dir=.git reset a.txt",
		"GIT_DIR=.git git add a.txt",
		"export GIT_DIR=.git; git add a.txt",
	}
	for _, cmd := range asks {
		a := analyze(t, work, cmd, true)
		if len(a.Issues) == 0 {
			t.Errorf("%s: no issue, so it reads as safe: %v", cmd, rel(work, a))
		}
	}
	// Control: the same commands with no repository named are copied and do not ask.
	for _, cmd := range []string{"git add a.txt", "git rm --cached a.txt", "git restore --staged a.txt"} {
		a := analyze(t, work, cmd, true)
		if len(a.Issues) != 0 {
			t.Errorf("%s: asked: %v", cmd, a.Issues)
		}
	}
}
