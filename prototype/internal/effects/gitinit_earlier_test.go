package effects

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repoWithCommit makes a repository in dir whose only branch holds one commit.
func repoWithCommit(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}} {
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("f"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "f"}, {"commit", "-qm", "work"}} {
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// #417 review: the init is only the line's own when nothing earlier in the line
// took the folder's real .git away. Removed or moved aside, the .git an init makes
// in its place is not what undo should delete: the real one comes back there, and
// deleting it would lose the history. The line asks instead.
func TestGitInitAfterTheLineTookTheRepositoryAwayAsks(t *testing.T) {
	wd := t.TempDir()
	repoWithCommit(t, wd)
	for _, cmd := range []string{
		"rm -rf .git && git init -b main",
		"cd . && rm -rf ./.git && git init",
		"find .git -delete && git init",
		"mv .git old.git && git init",
		"rm -rf .git; git init",
		"rm -rf .git && git init && git init",
		"rm -rf .git || true && git init",
	} {
		t.Run(cmd, func(t *testing.T) {
			a := analyze(t, wd, cmd, false)
			if len(a.Issues) == 0 {
				t.Fatalf("no issue raised, want the line to ask (states %+v, effects %v)", a.States, rel(wd, a))
			}
		})
	}
}

// ...and the same when the folder named is the one the repository was taken from.
func TestGitInitElsewhereAfterTheLineTookTheRepositoryAwayAsks(t *testing.T) {
	wd := t.TempDir()
	repoWithCommit(t, filepath.Join(wd, "r"))
	for _, cmd := range []string{
		"rm -rf r/.git && git init r",
		"mv r/.git r/old.git && git -C r init",
		"rm -rf r && git init r",
	} {
		a := analyze(t, wd, cmd, false)
		if len(a.Issues) == 0 {
			t.Errorf("%q: no issue raised, want the line to ask (states %+v)", cmd, a.States)
		}
	}
}

// A link the line makes is followed to the folder it points at: a repository there
// already makes the init a re-init, which changes nothing, and an empty folder
// there is the one the undo has to clean.
func TestGitInitThroughALinkTheLineMadeFollowsTheLink(t *testing.T) {
	wd := t.TempDir()
	repoWithCommit(t, filepath.Join(wd, "has_repo"))
	if err := os.Mkdir(filepath.Join(wd, "plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(wd, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"ln -s has_repo C && git init C",
		"ln -s has_repo C && git -C C init",
		"ln -s has_repo C && ln -s C D && git init D",
		"ln -s ../has_repo sub/C && git init sub/C",
		"ln -s " + filepath.Join(wd, "has_repo") + " C && git init C",
	} {
		a := analyze(t, wd, cmd, false)
		if len(a.Issues) != 0 {
			t.Errorf("%q: issues %+v", cmd, a.Issues)
		}
		if len(a.States) != 0 {
			t.Errorf("%q: states %+v, want none (a repository is already there)", cmd, a.States)
		}
	}
	for _, cmd := range []string{"ln -s plain C && git init C", "ln -s plain C && ln -s C D && git init D"} {
		a := analyze(t, wd, cmd, false)
		if len(a.Issues) != 0 {
			t.Errorf("%q: issues %+v", cmd, a.Issues)
		}
		want := "git:init:" + filepath.Join(wd, "plain")
		if len(a.States) != 1 || a.States[0].Subject != want {
			t.Errorf("%q: states %+v, want one for %s", cmd, a.States, want)
		}
	}
}

// A link the line made and a repository the line cannot place (a loop of links)
// is not guessed at.
func TestGitInitThroughALoopOfLinksAsks(t *testing.T) {
	wd := t.TempDir()
	a := analyze(t, wd, "ln -s B A && ln -s A B && git init A", false)
	if len(a.Issues) == 0 {
		t.Errorf("no issue raised, want the line to ask (states %+v)", a.States)
	}
}

// The inverse also leaves a repository alone when HEAD is unborn but a branch holds
// commits, as when init -b picks a name other than the one a repository was on.
func TestGitInitInverseRefusesWhenAnyBranchHoldsCommits(t *testing.T) {
	d := t.TempDir()
	repoWithCommit(t, d)
	c := exec.Command("git", "symbolic-ref", "HEAD", "refs/heads/elsewhere")
	c.Dir = d
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := runInverse(t, removeUnbornGitDir(d))
	if err == nil {
		t.Fatalf("inverse succeeded on a repository with a branch holding a commit:\n%s", out)
	}
	if !strings.Contains(out, "commits") {
		t.Errorf("no reason given: %q", out)
	}
	if _, err := os.Lstat(filepath.Join(d, ".git")); err != nil {
		t.Errorf(".git is gone: %v", err)
	}
}
