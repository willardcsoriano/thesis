package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// #459: checkout -m / --merge and switch -m / --merge merge a local edit into the
// target, so a dirty tracked file is rewritten. The preview must list it, as it
// does for -f.
func TestCheckoutMergeListsTheDirtyTrackedFile(t *testing.T) {
	work := filepath.Join(t.TempDir(), "work")
	os.MkdirAll(work, 0o755)
	step := func(args ...string) {
		t.Helper()
		if out, err := execIn(work, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "master"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}} {
		step(args...)
	}
	os.WriteFile(filepath.Join(work, "kept"), []byte("one\n"), 0o644)
	step("add", ".")
	step("commit", "-qm", "first")
	os.WriteFile(filepath.Join(work, "kept"), []byte("two\n"), 0o644)
	step("commit", "-qam", "second")
	os.WriteFile(filepath.Join(work, "kept"), []byte("my edit\n"), 0o644)

	for _, cmd := range []string{
		"git checkout -m HEAD~1",
		"git checkout --merge HEAD~1",
		"git checkout -qm HEAD~1",
		"git checkout HEAD~1 -m",
		"git switch -m --detach HEAD~1",
		"git switch --merge --detach HEAD~1",
	} {
		a := analyze(t, work, cmd, true)
		got := rel(work, a)
		if len(got) != 1 || got[0] != "write kept" {
			t.Errorf("%s: want the dirty file listed, got %v (issues %v)", cmd, got, a.Issues)
		}
	}

	// Without -m the switch refuses to carry the edit along, so nothing is listed.
	for _, cmd := range []string{"git checkout HEAD~1", "git switch --detach HEAD~1"} {
		if got := rel(work, analyze(t, work, cmd, true)); len(got) != 0 {
			t.Errorf("%s: want nothing listed, got %v", cmd, got)
		}
	}
}
