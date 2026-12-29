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

// A link on the way to git's folder that the line leaves alone leads where it
// leads now, so it asks nothing; one the line re-points, or one that leads nowhere
// until the line makes its target, asks (#432).
func TestGitIndexCommandsThroughALinkAskOnlyWhenTheLineChangesIt(t *testing.T) {
	work := t.TempDir()
	repo := filepath.Join(work, "repo")
	if out, err := execIn(work, "git", "init", "-q", repo); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a"), 0o644)
	os.Mkdir(filepath.Join(work, "plain"), 0o755)
	for name, to := range map[string]string{"l": "repo", "d": "plain", "q": "later", "chain": "d"} {
		if err := os.Symlink(to, filepath.Join(work, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, cmd := range []string{
		"git -C l add a.txt",
		"git -C l/. add a.txt",
		"cd l && git add a.txt",
		"ls && git -C l add a.txt",
		"git -C d add a.txt",
		"git -C chain add a.txt",
		"git -C q add a.txt",
	} {
		if a := analyze(t, work, cmd, true); len(a.Issues) != 0 {
			t.Errorf("%s: asked: %v", cmd, a.Issues)
		}
	}
	for _, cmd := range []string{
		"ln -sfn repo d && git -C d add a.txt",
		"ln -sfn repo d && git -C chain add a.txt",
		"ln -s repo later && git -C q add a.txt",
		"mv repo later && git -C q add a.txt",
		"rm l && git -C l add a.txt",
	} {
		if a := analyze(t, work, cmd, true); len(a.Issues) == 0 {
			t.Errorf("%s: no issue, so it reads as safe: %v", cmd, rel(work, a))
		}
	}
}

// -C may reach the link the line re-points only through another link on disk
// (d -> e, with e re-pointed): git then works in the new target, while the disk
// still leads to the old one, so the line asks (#602).
func TestGitDirThroughAChainOfLinksTheLineRepointsAsks(t *testing.T) {
	work := t.TempDir()
	for _, name := range []string{"y", "o"} {
		repo := filepath.Join(work, name)
		for _, args := range [][]string{{"init", "-q", repo}, {"-C", repo, "config", "user.email", "t@t"}, {"-C", repo, "config", "user.name", "t"}} {
			if out, err := execIn(work, "git", args...); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		os.WriteFile(filepath.Join(repo, "f"), []byte(name), 0o644)
		for _, args := range [][]string{{"add", "f"}, {"commit", "-qm", "x"}} {
			if out, err := execIn(repo, "git", args...); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
	}
	// d -> e -> y, far -> d, and nest holds a link whose target passes through d.
	for name, to := range map[string]string{"e": "y", "d": "e", "far": "d", "nest": "d/."} {
		if err := os.Symlink(to, filepath.Join(work, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, git := range []string{"rm -qf f", "checkout -q -- f", "reset -q --hard", "clean -qfdx", "add f", "stash -q -u"} {
		for _, dir := range []string{"d", "far", "nest", "d/."} {
			for _, change := range []string{"ln -sfn o e", "rm e", "mv e gone"} {
				cmd := change + " && git -C " + dir + " " + git
				if a := analyze(t, work, cmd, true); len(a.Issues) == 0 {
					t.Errorf("%s: no issue, so it reads as safe: %v", cmd, rel(work, a))
				}
			}
		}
	}
	// Control: a chain the line leaves alone leads where it leads now.
	for _, cmd := range []string{"git -C d rm -qf f", "git -C far checkout -q -- f", "ls && git -C nest rm -qf f"} {
		if a := analyze(t, work, cmd, true); len(a.Issues) != 0 {
			t.Errorf("%s: asked: %v", cmd, a.Issues)
		}
	}
}
