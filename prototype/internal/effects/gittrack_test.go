package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const untrackableWhy = "fail to set up tracking"

// trackRepo is a repository on main with a branch side whose file differs, and
// refs/remotes/origin/rside at side. No remote is configured until the test adds one.
func trackRepo(t *testing.T) string {
	t.Helper()
	wd := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := execIn(wd, "git", append([]string{"-c", "user.email=t@t", "-c", "user.name=t"}, args...)...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(wd, "f"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	write("main\n")
	git("add", "f")
	git("commit", "-qm", "c1")
	git("checkout", "-qb", "side")
	write("side\n")
	git("commit", "-qam", "c2")
	git("checkout", "-q", "main")
	git("update-ref", "refs/remotes/origin/rside", "side")
	return wd
}

func asksAsUntrackable(a *Analysis) bool {
	for _, i := range a.Issues {
		if strings.Contains(i.Reason, untrackableWhy) {
			return true
		}
	}
	return false
}

// #535: git moves the tree to the start point and only then finds that it cannot
// set up tracking, when no remote or more than one fetches a ref under refs/remotes/.
// The remotes are not read, so any such line asks, however they are configured.
func TestTrackingAStartPointThatIsNotALocalBranchAsks(t *testing.T) {
	wd := trackRepo(t)
	ask := func(t *testing.T) {
		t.Helper()
		for _, line := range []string{
			"git checkout -t origin/rside",
			"git switch -t origin/rside",
			"git checkout --track origin/rside",
			"git checkout --track=direct origin/rside",
			"git checkout -qt origin/rside",
			"git checkout -t refs/remotes/origin/rside",
			"git checkout -t -b nb origin/rside",
			"git checkout -tbnb origin/rside",
			"git switch -t -c nb origin/rside",
			"git switch --create=nb --track origin/rside",
			// git tracks a new branch at a remote-tracking ref without being told to.
			"git checkout -b nb origin/rside",
			"git switch -c nb origin/rside",
		} {
			a := analyze(t, wd, line, true)
			if a.Verdict().Class != Unrecoverable || !asksAsUntrackable(a) {
				t.Errorf("%s: want the tracking question, got %s %+v", line, a.Verdict().Class, a.Issues)
			}
		}
	}
	t.Run("no remote", ask)
	if out, err := execIn(wd, "git", "remote", "add", "origin", "../nowhere"); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	t.Run("remote configured", ask)

	// Without a runner nothing tells what the start point is.
	t.Run("unresolved", func(t *testing.T) {
		if a := analyze(t, wd, "git checkout -t -b nb side", false); !asksAsUntrackable(a) {
			t.Errorf("want the tracking question, got %+v", a.Issues)
		}
	})
}

func TestTrackingALocalBranchOrNotTrackingDoesNotAsk(t *testing.T) {
	wd := trackRepo(t)
	for _, line := range []string{
		"git checkout -t -b nb side",
		"git switch -t -c nb side",
		"git checkout -t -b nb heads/side",
		"git checkout -t -b nb refs/heads/side",
		"git checkout -b nb side",
		"git checkout -b nb",
		// No new branch, or none tracked, so there is nothing to fail at.
		"git checkout origin/rside",
		"git checkout --no-track -b nb origin/rside",
		"git checkout -t --no-track -b nb origin/rside",
	} {
		a := analyze(t, wd, line, true)
		if len(a.Issues) != 0 {
			t.Errorf("%s: want no question, got %s %+v", line, a.Verdict().Class, a.Issues)
		}
	}
}
