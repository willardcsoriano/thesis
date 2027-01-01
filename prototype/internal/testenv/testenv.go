// Package testenv decides what a test does when the host lacks something the
// test needs from it: bubblewrap, pasta and the isolated network, strace,
// prlimit. On a developer's machine that is a skip. Where the environment is
// known to have them (CI sets RequireEnv=1), it is a failure, so a broken
// sandbox cannot turn the sandbox tests into a green run that ran nothing.
//
// Every test that skips for a missing sandbox tool goes through Unavailable.
// It imports nothing from the repository (its own tests use internal/treesnap),
// so any package's tests can use it.
package testenv

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// RequireEnv, set to 1, turns every Unavailable into a failure.
const RequireEnv = "SYNAPSE_REQUIRE_SANDBOX"

// Required reports whether the sandbox tools must be present.
func Required() bool { return os.Getenv(RequireEnv) == "1" }

// Unavailable ends the test because the host lacks what it needs: a skip,
// or with RequireEnv=1 a failure naming the variable.
func Unavailable(t testing.TB, format string, args ...any) {
	t.Helper()
	msg := fmt.Sprintf(format, args...)
	if Required() {
		t.Fatalf("%s, and %s=1 says this host must have it", msg, RequireEnv)
	}
	t.Skip(msg)
}

// NoRunOfSecret fails t where a file under dir holds any n bytes in a row of
// secret, and where dir holds no file, so that nothing was looked at.
func NoRunOfSecret(t testing.TB, dir, secret string, n int) {
	t.Helper()
	files := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		files++
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i := 0; i+n <= len(secret); i++ {
			if at := bytes.Index(b, []byte(secret[i:i+n])); at >= 0 {
				t.Errorf("%s holds %d bytes of the secret, from its byte %d (at byte %d of the file)", p, n, i, at)
				break
			}
		}
		return nil
	})
	if err != nil || files == 0 {
		t.Errorf("%s: %d files looked at: %v", dir, files, err)
	}
}

// HermeticGit makes every git command the test process runs act only on the
// repository it is pointed at, ignore the developer's global and system git
// config, and commit with a fixed identity. It drops every inherited GIT_
// variable first: git exports GIT_DIR, GIT_WORK_TREE and GIT_INDEX_FILE to
// what it runs (rebase --exec, hooks), and a throwaway repository's init,
// commit and reset would otherwise act on the enclosing repository (#270).
// Dropping the whole GIT_ family, not only what git rev-parse --local-env-vars
// lists, also drops GIT_CONFIG_PARAMETERS-style config and editors, needs no
// list kept in step with git, and matches oracle.Setup.
// A test that builds a throwaway repository otherwise depends on the machine:
// a personal commit hook refuses "git commit -m init", and a machine with no
// user.email cannot commit at all. Call it from an init in each test package
// that runs git; it changes the process environment, which children inherit.
//
// It also turns off the maintenance git starts after a commit: that runs in the
// background and changes .git while a test is comparing the folder. It goes in
// GIT_CONFIG_COUNT variables, which outrank every config file; gc.auto covers a
// git that runs gc without maintenance.
func HermeticGit() {
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "GIT_") {
			os.Unsetenv(k)
		}
	}
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME":     "test",
		"GIT_AUTHOR_EMAIL":    "test@example.invalid",
		"GIT_COMMITTER_NAME":  "test",
		"GIT_COMMITTER_EMAIL": "test@example.invalid",
		"GIT_CONFIG_COUNT":    "2",
		"GIT_CONFIG_KEY_0":    "maintenance.auto",
		"GIT_CONFIG_VALUE_0":  "false",
		"GIT_CONFIG_KEY_1":    "gc.auto",
		"GIT_CONFIG_VALUE_1":  "0",
	} {
		os.Setenv(k, v)
	}
}
