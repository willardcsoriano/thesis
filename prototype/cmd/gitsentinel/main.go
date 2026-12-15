// Command gitsentinel runs a command as git runs one from rebase --exec or a
// hook: with GIT_DIR, GIT_WORK_TREE and GIT_INDEX_FILE exported. They point at
// a throwaway sentinel repository, and gitsentinel fails if the command
// changed a byte of it. A test that builds a throwaway repository with an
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
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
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
	repo := filepath.Join(tmp, "sentinel")
	if err := build(repo); err != nil {
		fmt.Fprintln(stderr, "gitsentinel: building the sentinel:", err)
		return 2
	}
	before, err := snapshot(repo)
	if err != nil {
		fmt.Fprintln(stderr, "gitsentinel:", err)
		return 2
	}

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, stdout, stderr
	cmd.Env = append(withoutGit(os.Environ()),
		"GIT_DIR="+filepath.Join(repo, ".git"),
		"GIT_WORK_TREE="+repo,
		"GIT_INDEX_FILE="+filepath.Join(repo, ".git", "index"))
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

	after, err := snapshot(repo)
	if err != nil {
		fmt.Fprintln(stderr, "gitsentinel:", err)
		return 1
	}
	if changed := diff(before, after); len(changed) > 0 {
		fmt.Fprintf(stderr, "gitsentinel: the command changed the repository GIT_DIR named, so something it ran used an inherited GIT_DIR (see testenv.HermeticGit):\n")
		for _, c := range changed {
			fmt.Fprintln(stderr, "  "+c)
		}
		return 1
	}
	return code
}

// build makes the sentinel: one commit, a tracked file, a written index, and
// a branch and a tag, so a commit, reset, add, checkout, config write or ref
// change in it each shows in its bytes.
func build(repo string) error {
	if err := os.MkdirAll(repo, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("sentinel\n"), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"git", "init", "-q", "-b", "main"},
		{"git", "add", "tracked.txt"},
		{"git", "commit", "-q", "-m", "sentinel"},
		{"git", "branch", "other"},
		{"git", "tag", "t"},
	} {
		c := exec.Command(args[0], args[1:]...)
		c.Dir = repo
		c.Env = append(withoutGit(os.Environ()),
			"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=sentinel", "GIT_AUTHOR_EMAIL=sentinel@example.invalid",
			"GIT_COMMITTER_NAME=sentinel", "GIT_COMMITTER_EMAIL=sentinel@example.invalid")
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %v: %s", strings.Join(args, " "), err, out)
		}
	}
	return nil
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

// snapshot maps every path under root, the work tree and the git directory
// alike, to its type, mode and content hash (a symlink's to its target).
func snapshot(root string) (map[string]string, error) {
	s := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			t, err := os.Readlink(p)
			if err != nil {
				return err
			}
			s[rel] = "symlink " + t
		case d.IsDir():
			s[rel] = fmt.Sprintf("dir %v", info.Mode())
		default:
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			s[rel] = fmt.Sprintf("file %v %x", info.Mode(), sha256.Sum256(b))
		}
		return nil
	})
	return s, err
}

// diff names each path added, removed or changed between two snapshots.
func diff(before, after map[string]string) []string {
	var out []string
	for p, b := range before {
		a, ok := after[p]
		switch {
		case !ok:
			out = append(out, "removed "+p)
		case a != b:
			out = append(out, "changed "+p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, "added "+p)
		}
	}
	sort.Strings(out)
	return out
}
