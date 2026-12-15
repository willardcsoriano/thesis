package testenv

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The cases run in a child process, because a skip or a failure ends the
// test that calls Unavailable; the parent reads how the child ended.
func TestUnavailable(t *testing.T) {
	if os.Getenv("TESTENV_CHILD") == "1" {
		Unavailable(t, "bubblewrap unavailable")
		t.Fatal("Unavailable returned")
	}
	for _, c := range []struct {
		require string
		want    string // in the child's -test.v output
		fails   bool
	}{
		{"", "--- SKIP: TestUnavailable", false},
		{"0", "--- SKIP: TestUnavailable", false},
		{"1", "--- FAIL: TestUnavailable", true},
	} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestUnavailable$", "-test.v")
		cmd.Env = append(os.Environ(), "TESTENV_CHILD=1", RequireEnv+"="+c.require)
		out, err := cmd.CombinedOutput()
		if (err != nil) != c.fails || !strings.Contains(string(out), c.want) || !strings.Contains(string(out), "bubblewrap unavailable") {
			t.Errorf("%s=%q: err %v, output:\n%s", RequireEnv, c.require, err, out)
		}
		if c.fails && !strings.Contains(string(out), RequireEnv+"=1") {
			t.Errorf("the failure does not name %s:\n%s", RequireEnv, out)
		}
	}
}

// TestHermeticGit checks git itself sees no global config and can commit with
// the fixed identity, whatever the developer's own config holds.
func TestHermeticGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	HermeticGit()
	dir := t.TempDir()
	run := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	if out, err := run("config", "--global", "--list"); err == nil && out != "" {
		t.Fatalf("global config still visible:\n%s", out)
	}
	if out, err := run("init", "-q", "-b", "main"); err != nil {
		t.Fatal(out)
	}
	for _, msg := range []string{"init", "second commit on main"} {
		if out, err := run("commit", "-q", "--allow-empty", "-m", msg); err != nil {
			t.Fatalf("commit %q refused: %s", msg, out)
		}
	}
}

// Every variable git itself names as repository-local (rev-parse
// --local-env-vars, read from the installed git, not a copy of its list) is
// gone after HermeticGit, and so is any other GIT_ variable.
func TestHermeticGitDropsTheRepositoryVariables(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	out, err := exec.Command("git", "rev-parse", "--local-env-vars").Output()
	if err != nil {
		t.Fatalf("git rev-parse --local-env-vars: %v", err)
	}
	vars := append(strings.Fields(string(out)), "GIT_EDITOR", "GIT_SEQUENCE_EDITOR")
	if len(vars) < 10 || !slices.Contains(vars, "GIT_DIR") || !slices.Contains(vars, "GIT_INDEX_FILE") {
		t.Fatalf("git listed too few repository variables to show anything: %v", vars)
	}
	for _, v := range vars {
		t.Setenv(v, "/nonexistent/enclosing")
	}
	HermeticGit()
	for _, v := range vars {
		if got, ok := os.LookupEnv(v); ok {
			t.Errorf("%s is still set (%q)", v, got)
		}
	}
	if os.Getenv("GIT_CONFIG_GLOBAL") != os.DevNull || os.Getenv("GIT_AUTHOR_NAME") != "test" {
		t.Error("HermeticGit no longer sets the config and identity it isolates")
	}
}

// TestHermeticGit, run as git runs a command from rebase --exec or a hook
// (GIT_DIR, GIT_WORK_TREE and GIT_INDEX_FILE naming another repository), must
// build its throwaway repository and leave that other one byte for byte as it
// was: no commit on its HEAD, no ref, config or index write (#270).
func TestHermeticGitLeavesTheEnclosingRepositoryAlone(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	if os.Getenv("TESTENV_CHILD") == "1" {
		t.Skip("child process")
	}
	enclosing := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", enclosing, "-c", "core.hooksPath=/dev/null", "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
		c.Env = append(withoutGitVars(os.Environ()), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(enclosing, "f.txt"), []byte("f\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "f.txt")
	git("commit", "-q", "-m", "enclosing")
	before := treeBytes(t, enclosing)

	cmd := exec.Command(os.Args[0], "-test.run=^TestHermeticGit$", "-test.v", "-test.count=1")
	cmd.Dir = t.TempDir()
	cmd.Env = append(withoutGitVars(os.Environ()), "TESTENV_CHILD=1",
		"GIT_DIR="+filepath.Join(enclosing, ".git"),
		"GIT_WORK_TREE="+enclosing,
		"GIT_INDEX_FILE="+filepath.Join(enclosing, ".git", "index"))
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: TestHermeticGit ") {
		t.Fatalf("the throwaway-repository test did not pass under an inherited GIT_DIR: %v\n%s", err, out)
	}
	after := treeBytes(t, enclosing)
	for p, b := range before {
		if a, ok := after[p]; !ok {
			t.Errorf("the enclosing repository lost %s", p)
		} else if a != b {
			t.Errorf("the enclosing repository's %s changed", p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Errorf("the enclosing repository gained %s", p)
		}
	}
}

func withoutGitVars(env []string) []string {
	var out []string
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return out
}

// treeBytes maps every file under root, the git directory included, to its
// contents.
func treeBytes(t *testing.T, root string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		m[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}
