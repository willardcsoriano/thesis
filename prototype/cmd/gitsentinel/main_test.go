package main

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

// Each case runs a real command under gitsentinel from a working folder that
// is not the sentinel, the way a test's throwaway repository sits in a
// t.TempDir while git's variables point elsewhere. Each write names the path
// it changed in the main repository, the one a stray write damages most.
func TestTheSentinelCatchesAWriteThroughAnInheritedGitDir(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	// No personal hook or identity may decide whether the writes happen.
	git := "git -c core.hooksPath=/dev/null -c user.name=t -c user.email=t@example.invalid "
	for _, c := range []struct {
		name, script string
		code         int
		names        string // in the report of what changed
	}{
		{"a commit", git + "commit -q --allow-empty -m first", 1, "changed main/.git/refs/heads/wt"},
		{"a bare git init (the incident)", git + "init -q repo", 1, "changed main/.git/config"},
		{"a config write", git + "config core.bare true", 1, "changed main/.git/config"},
		{"an index write", git + "rm -q --cached tracked.txt", 1, "changed main/.git/worktrees/wt/index"},
		{"a branch deletion", git + "branch -q -D other", 1, "removed main/.git/refs/heads/other"},
		{"a tag deletion", git + "tag -d t >/dev/null", 1, "removed main/.git/refs/tags/t"},
		{"a read", git + "log --oneline >/dev/null", 0, ""},
		{"a fixture repository of its own", "env -u GIT_DIR -u GIT_INDEX_FILE " + git + "init -q . && " +
			"env -u GIT_DIR -u GIT_INDEX_FILE " + git + "commit -q --allow-empty -m init", 0, ""},
		{"the command's own failure", "exit 3", 3, ""},
		{"variables in the shape a linked worktree's hook gets", `test -f "$GIT_INDEX_FILE" && test -z "${GIT_WORK_TREE+set}" && ` +
			`case "$GIT_DIR" in */main/.git/worktrees/wt) ;; *) exit 9 ;; esac && test "$(git rev-parse --git-dir)" = "$GIT_DIR"`, 0, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			cmd := []string{"bash", "-c", "cd \"$1\" && " + c.script, "-", t.TempDir()}
			got := run(cmd, strings.NewReader(""), &out, &errOut)
			if got != c.code {
				t.Fatalf("exit %d, want %d; stderr:\n%s", got, c.code, errOut.String())
			}
			if c.names != "" && !strings.Contains(errOut.String(), c.names) {
				t.Errorf("the report does not name %q:\n%s", c.names, errOut.String())
			}
			if c.code != 1 && strings.Contains(errOut.String(), "changed the repository") {
				t.Errorf("an untouched sentinel was reported changed:\n%s", errOut.String())
			}
		})
	}
}

// A run from inside a hook or rebase --exec: the caller's own GIT_ variables
// must reach neither the sentinel's setup nor the command.
func TestTheCallersGitVariablesDoNotLeakIn(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_DIR", "/nonexistent/caller.git")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'core.bare'='true'")
	var out, errOut bytes.Buffer
	got := run([]string{"bash", "-c", `test -z "$GIT_CONFIG_PARAMETERS" && test "$GIT_DIR" != /nonexistent/caller.git && echo ok`},
		strings.NewReader(""), &out, &errOut)
	if got != 0 || strings.TrimSpace(out.String()) != "ok" {
		t.Fatalf("exit %d, stdout %q, stderr:\n%s", got, out.String(), errOut.String())
	}
}

func TestABadInvocationIsTwo(t *testing.T) {
	var out, errOut bytes.Buffer
	if got := run(nil, strings.NewReader(""), &out, &errOut); got != 2 {
		t.Errorf("no command: exit %d, want 2", got)
	}
	if got := run([]string{"/nonexistent/command"}, strings.NewReader(""), &out, &errOut); got != 2 {
		t.Errorf("a missing command: exit %d, want 2", got)
	}
}
