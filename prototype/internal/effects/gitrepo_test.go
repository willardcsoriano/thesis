package effects

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A reset, checkout, restore, switch, stash or clean that runs where no repository
// is found, or that is pointed at another repository, is not listed beforehand, so
// it must ask rather than read as nothing to lose (#393).
func TestGitRepositoryNotFoundOrNamedElsewhereAsks(t *testing.T) {
	parent := t.TempDir()
	src := filepath.Join(parent, "src")
	os.MkdirAll(src, 0o755)
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}} {
		if out, err := execIn(src, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(src, "a.txt"), []byte("a"), 0o644)
	for _, args := range [][]string{{"add", "."}, {"commit", "-qm", "x"}} {
		if out, err := execIn(src, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	work := filepath.Join(parent, "work")
	os.MkdirAll(work, 0o755)
	os.WriteFile(filepath.Join(work, "a.txt"), []byte("mine"), 0o644)

	asks := []string{
		"cp -a ../src/.git .git && git reset --hard",
		"cp -a ../src/.git .git && git checkout -f",
		"cp -a ../src/.git .git && git restore .",
		"cp -a ../src/.git .git && git switch -f --detach",
		"cp -a ../src/.git .git && git stash",
		"cp -a ../src/.git .git && git clean -fd",
		"git --git-dir=../src/.git --work-tree=. reset --hard",
		"git --git-dir ../src/.git --work-tree . reset --hard",
		"git --work-tree=. --git-dir=../src/.git checkout -f",
		"git --git-dir=../src/.git --work-tree=. restore .",
		"git --git-dir=../src/.git --work-tree=. stash",
		"git --git-dir=../src/.git --work-tree=. clean -fd",
		"git -C . --git-dir=../src/.git --work-tree=. reset --hard",
		"git -c core.worktree=. --git-dir=../src/.git reset --hard",
		"git -c core.worktree=. reset --hard",
		"GIT_DIR=../src/.git GIT_WORK_TREE=. git reset --hard",
		"export GIT_DIR=../src/.git GIT_WORK_TREE=.; git reset --hard",
		"env GIT_DIR=../src/.git GIT_WORK_TREE=. git checkout -f",
	}
	for _, cmd := range asks {
		a := analyze(t, work, cmd, true)
		if len(a.Issues) == 0 {
			t.Errorf("%s: no issue, so it reads as safe: %v", cmd, rel(work, a))
		}
	}

	// GIT_DIR in the environment the commands run in is followed no more than one on
	// the line: the repository around the folder is not the one git would use.
	for _, cmd := range []string{"git reset --hard", "git checkout -f", "git stash", "git clean -fd"} {
		for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE"} {
			in := New(work)
			in.Run = DefaultRunner(10 * time.Second)
			in.Env = []string{name + "=../src/.git"}
			if a := in.Analyze(context.Background(), cmd); len(a.Issues) == 0 {
				t.Errorf("%s with %s set: no issue, so it reads as safe", cmd, name)
			}
		}
	}

	// A line that names no other repository and runs in one is unchanged: it is
	// listed as before, and asks about nothing.
	// It has a commit: with none, HEAD cannot be read and the listing fails, which
	// asks (#316).
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"}} {
		if out, err := execIn(work, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	a := analyze(t, work, "git -C . reset --hard", true)
	if len(a.Issues) != 0 {
		t.Errorf("a plain reset in its own repository asked: %+v", a.Issues)
	}
}

// An option naming no repository, and a variable that is not git's, change nothing.
func TestGitRedirected(t *testing.T) {
	for args, want := range map[string]bool{
		"reset --hard":                         false,
		"-C x reset --hard":                    false,
		"-c core.quotepath=false reset --hard": false,
		"--git-dir=x reset --hard":             true,
		"--git-dir x reset --hard":             true,
		"--work-tree=x reset --hard":           true,
		"-C x --work-tree y reset":             true,
		"-c core.worktree=x reset --hard":      true,
		"-c Core.WorkTree=x reset --hard":      true,
		"--config-env=core.worktree=V reset":   true,
		"--no-pager reset --hard":              false,
		"reset --hard --git-dir=x":             false, // after the subcommand it is not a global option
	} {
		if got := gitRedirected(strings.Fields(args)); got != want {
			t.Errorf("gitRedirected(%q) = %v, want %v", args, got, want)
		}
	}
}

// The value of --git-dir and --work-tree is not the subcommand: a read beside them
// is still a read.
func TestGitSplitSkipsTheValueOfGitDirAndWorkTree(t *testing.T) {
	for args, want := range map[string]string{
		"--git-dir x status":               "status",
		"--work-tree y --git-dir x status": "status",
		"--git-dir=x status":               "status",
		"--git-dir x reset --hard":         "reset",
	} {
		if _, sub, _ := gitSplit(strings.Fields(args)); sub != want {
			t.Errorf("gitSplit(%q) subcommand = %q, want %q", args, sub, want)
		}
	}
}

// git rm and git mv name the files they remove or overwrite in the folder, so with
// the repository set by GIT_DIR or GIT_WORK_TREE on the line or in the environment
// they would be listed from the wrong repository (#482).
func TestGitRmAndMvInARepositoryNamedByTheEnvironmentAsk(t *testing.T) {
	work := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}} {
		if out, err := execIn(work, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(work, "keep.txt"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(work, "untracked.txt"), []byte("b"), 0o644)
	for _, args := range [][]string{{"add", "keep.txt"}, {"commit", "-qm", "x"}} {
		if out, err := execIn(work, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	asks := []string{
		"GIT_DIR=r2/.git GIT_WORK_TREE=r2 git rm -f keep.txt",
		"GIT_DIR=r2/.git git rm -f keep.txt",
		"GIT_WORK_TREE=r2 git rm -f keep.txt",
		"export GIT_DIR=r2/.git GIT_WORK_TREE=r2; git rm -f keep.txt",
		"env GIT_DIR=r2/.git GIT_WORK_TREE=r2 git rm -f keep.txt",
		"GIT_DIR=r2/.git GIT_WORK_TREE=r2 git mv -f keep.txt untracked.txt",
		"export GIT_DIR=r2/.git GIT_WORK_TREE=r2; git mv -f keep.txt untracked.txt",
		"GIT_DIR=r2/.git GIT_WORK_TREE=r2 git reset --hard",
	}
	for _, cmd := range asks {
		a := analyze(t, work, cmd, true)
		if !hasEnvReason(a) {
			t.Errorf("%s: no ask for the variable, so it reads as safe: %+v", cmd, a.Issues)
		}
	}

	for _, cmd := range []string{"git rm -f keep.txt", "git mv -f keep.txt untracked.txt", "git rm --cached keep.txt", "FOO=1 git rm -f keep.txt"} {
		if a := analyze(t, work, cmd, true); hasEnvReason(a) {
			t.Errorf("%s: asked about GIT_DIR though none is set: %+v", cmd, a.Issues)
		}
	}

	// The variable in the environment the commands run in.
	for _, cmd := range []string{"git rm -f keep.txt", "git mv -f keep.txt untracked.txt"} {
		for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE"} {
			in := New(work)
			in.Run = DefaultRunner(10 * time.Second)
			in.Env = []string{name + "=r2/.git"}
			if a := in.Analyze(context.Background(), cmd); !hasEnvReason(a) {
				t.Errorf("%s with %s set: no ask for the variable", cmd, name)
			}
		}
	}
}

func hasEnvReason(a *Analysis) bool {
	for _, is := range a.Issues {
		if strings.Contains(is.Reason, "GIT_DIR or GIT_WORK_TREE may be set") {
			return true
		}
	}
	return false
}
