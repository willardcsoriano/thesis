// Command gitsentinel runs a command as git runs one from a linked worktree's
// pre-commit hook: with GIT_DIR and GIT_INDEX_FILE exported, naming the
// worktree's git directory (rebase --exec exports GIT_DIR alone). They name a
// throwaway sentinel, a repository and a linked worktree of it, and
// gitsentinel fails if the command changed a byte of either. GIT_WORK_TREE
// stays unset on purpose: with it set, a stray git init writes nothing, and
// without it, it sets core.bare=true in the main repository's config, which is
// the incident this guards against. A test that builds a throwaway repository with an
// inherited GIT_DIR acts on the enclosing repository instead (#270: commits on
// a worktree's HEAD, and core.bare=true in the main checkout's config); run
// under gitsentinel, the suite would change the sentinel and fail here.
//
//	gitsentinel go test ./...
//
// The command's standard streams are passed through. Exit status: the
// command's own when the sentinel is unchanged, 1 when the sentinel changed
// (it prints what changed), 2 for a bad invocation or a sentinel it could not
// build.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"synapseos/internal/treesnap"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, in io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: gitsentinel command [args...]")
		return 2
	}
	tmp, err := os.MkdirTemp("", "gitsentinel-")
	if err != nil {
		fmt.Fprintln(stderr, "gitsentinel:", err)
		return 2
	}
	defer os.RemoveAll(tmp)
	gitDir, err := build(tmp)
	if err != nil {
		fmt.Fprintln(stderr, "gitsentinel: building the sentinel:", err)
		return 2
	}
	before, err := treesnap.Take(tmp)
	if err != nil {
		fmt.Fprintln(stderr, "gitsentinel:", err)
		return 2
	}

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, stdout, stderr
	cmd.Env = append(withoutGit(os.Environ()),
		"GIT_DIR="+gitDir,
		"GIT_INDEX_FILE="+filepath.Join(gitDir, "index"))
	code := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			fmt.Fprintln(stderr, "gitsentinel:", err)
			return 2
		}
		code = exit.ExitCode()
		if code < 0 { // killed by a signal
			code = 1
		}
	}

	after, err := treesnap.Take(tmp)
	if err != nil {
		fmt.Fprintln(stderr, "gitsentinel:", err)
		return 1
	}
	if changed := treesnap.Diff(before, after); len(changed) > 0 {
		fmt.Fprintf(stderr, "gitsentinel: the command changed the repository GIT_DIR named, so something it ran used an inherited GIT_DIR (see testenv.HermeticGit):\n")
		for _, c := range changed {
			fmt.Fprintln(stderr, "  "+c)
		}
		return 1
	}
	return code
}

// build makes the sentinel under dir: a repository "main" with a commit, a
// tracked file, a branch and a tag, and a linked worktree "wt" of it, so a
// commit, reset, add, init, config write or ref change through the worktree's
// git directory each shows in the bytes. It returns that git directory.
func build(dir string) (string, error) {
	main := filepath.Join(dir, "main")
	if err := os.MkdirAll(main, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(main, "tracked.txt"), []byte("sentinel\n"), 0o644); err != nil {
		return "", err
	}
	for _, args := range [][]string{
		{"git", "init", "-q", "-b", "main"},
		// A commit starts maintenance in the background, which would write
		// here while the tree is being snapshotted (#305).
		{"git", "config", "maintenance.auto", "false"},
		{"git", "add", "tracked.txt"},
		{"git", "commit", "-q", "-m", "sentinel"},
		{"git", "branch", "other"},
		{"git", "tag", "t"},
		{"git", "worktree", "add", "-q", "-b", "wt", filepath.Join(dir, "wt")},
	} {
		c := exec.Command(args[0], args[1:]...)
		c.Dir = main
		c.Env = append(withoutGit(os.Environ()),
			"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=sentinel", "GIT_AUTHOR_EMAIL=sentinel@example.invalid",
			"GIT_COMMITTER_NAME=sentinel", "GIT_COMMITTER_EMAIL=sentinel@example.invalid")
		if out, err := c.CombinedOutput(); err != nil {
			return "", fmt.Errorf("%s: %v: %s", strings.Join(args, " "), err, out)
		}
	}
	gitDir := filepath.Join(main, ".git", "worktrees", "wt")
	if _, err := os.Stat(filepath.Join(gitDir, "index")); err != nil {
		return "", fmt.Errorf("the linked worktree has no git directory where git keeps one: %v", err)
	}
	return gitDir, nil
}

// withoutGit drops every GIT_ variable, so gitsentinel's own git, and the
// command, start from the variables gitsentinel sets and no others, even
// when gitsentinel itself runs from a hook.
func withoutGit(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return out
}
