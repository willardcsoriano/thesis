package effects

import (
	"reflect"
	"testing"
)

// git's own options --git-dir, --work-tree, --namespace and --bare name another
// repository than the folder the command runs in. The analysis models -C and
// nothing else, so a command that changes files and carries one of them is not
// judged against the wrong repository: it asks (#401).
func TestGitRetargetedWriteAsks(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"git --git-dir=../r2/.git --work-tree=../r2 reset -q --hard",
		"git --git-dir=../r2/.git --work-tree=../r2 reset --hard HEAD~1",
		"git --git-dir ../r2/.git --work-tree ../r2 reset --hard",
		"git --work-tree=../r2 --git-dir=../r2/.git clean -fd",
		"git --git-dir=../r2/.git checkout -- .",
		"git --git-dir=../r2/.git restore .",
		"git --git-dir=../r2/.git stash",
		"git -C . --git-dir=../r2/.git reset --hard",
		"git --git-dir=../r2/.git -C ../r2 reset --hard",
		"git --bare reset --hard",
		"git --namespace=x reset --hard",
		"git -c core.x=y --git-dir=../r2/.git reset --hard",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: %v %q, want unrecoverable", cmd, v.Class, v.Reasons)
		}
	}
}

// Reading through those options changes nothing, and -C stays modelled.
func TestGitRetargetedReadPasses(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"git --git-dir=../r2/.git status",
		"git --git-dir ../r2/.git --work-tree ../r2 log --oneline",
		"git --work-tree=../r2 diff --stat",
		"git -C . status",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Recoverable {
			t.Errorf("%q: %v %q, want recoverable", cmd, v.Class, v.Reasons)
		}
	}
}

// The value of --git-dir in its own word is not the subcommand, and only the
// options that name a repository are reported.
func TestGitGlobalSplit(t *testing.T) {
	for _, c := range []struct {
		args       []string
		dir, sub   string
		rest       []string
		retargeted bool
	}{
		{[]string{"reset", "--hard"}, "", "reset", []string{"--hard"}, false},
		{[]string{"-C", "a", "-C", "b", "reset"}, "a/b", "reset", []string{}, false},
		{[]string{"-C", "a", "-C", "/abs", "-C", "c", "reset"}, "/abs/c", "reset", []string{}, false},
		{[]string{"-C", "a", "-C", "", "reset"}, "a", "reset", []string{}, false},
		{[]string{"-c", "x=y", "status"}, "", "status", []string{}, false},
		{[]string{"--git-dir=g", "reset", "--hard"}, "", "reset", []string{"--hard"}, true},
		{[]string{"--git-dir", "g", "--work-tree", "w", "reset"}, "", "reset", []string{}, true},
		{[]string{"--bare", "reset"}, "", "reset", []string{}, true},
		{[]string{"--no-pager", "reset"}, "", "reset", []string{}, false},
		{[]string{"--git-dir", "g"}, "", "", nil, true},
	} {
		dir, sub, rest, re := gitGlobal(c.args)
		if dir != c.dir || sub != c.sub || !(len(rest) == 0 && len(c.rest) == 0 || reflect.DeepEqual(rest, c.rest)) || re != c.retargeted {
			t.Errorf("gitGlobal(%q) = %q %q %q %v, want %q %q %q %v", c.args, dir, sub, rest, re, c.dir, c.sub, c.rest, c.retargeted)
		}
	}
}
