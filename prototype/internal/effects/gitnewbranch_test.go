package effects

import (
	"os/exec"
	"strings"
	"testing"
)

func newBranchRepo(t *testing.T) string {
	t.Helper()
	wd := fixture(t)
	for _, c := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"}, {"branch", "other"}} {
		if out, err := execIn(wd, "git", c...); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	return wd
}

// #409: a create that git refuses (the branch is there, or the start point is not a
// branch to track) changes nothing, so its inverse must not delete a branch it did
// not make.
func TestARefusedBranchCreateLeavesNoInverseThatDeletesABranch(t *testing.T) {
	wd := newBranchRepo(t)
	for _, line := range []string{"git checkout -b other", "git switch -c other", "git switch -c other HEAD", "git checkout -q -b other"} {
		a := analyze(t, wd, line, true)
		if got := inverses(a); len(got) != 0 {
			t.Errorf("%s: the branch is already there, but the inverse is %v", line, got)
		}
	}
	// A new name still has its inverse.
	if got := inverses(analyze(t, wd, "git checkout -b fresh", true)); len(got) != 2 {
		t.Errorf("a new branch lost its inverse: %v", got)
	}
}

// The inverse is run for real: when the create was refused for a reason this cannot
// tell beforehand, there is no branch and it must do nothing and succeed; when the
// branch is there it deletes it; and a branch it did not create is left alone by an
// inverse for another name.
func TestTheBranchInverseDeletesOnlyWhatIsThere(t *testing.T) {
	wd := newBranchRepo(t)
	run := func(name string) {
		t.Helper()
		argv := deleteBranchIfThere(wd, name)
		if out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("inverse for %s: %v %s", name, err, out)
		}
	}
	has := func(name string) bool {
		out, err := execIn(wd, "git", "branch", "--list", name)
		return err == nil && strings.TrimSpace(string(out)) != ""
	}
	run("nb") // not there: nothing to do, and no error
	if !has("other") {
		t.Fatal("an inverse for another name deleted the existing branch")
	}
	if out, err := execIn(wd, "git", "branch", "nb"); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	run("nb")
	if has("nb") {
		t.Error("the branch was there, and the inverse left it")
	}
	if !has("other") {
		t.Error("the existing branch was deleted")
	}
}

// A create of a name that is already a branch records no deletion, since git
// refuses it and the branch is not the line's to delete (#409), but it still asks:
// the branch is looked for in the repository read before the line runs, and the
// line may run in another one or remove the branch first (#414, review of #423).
func TestACreateOfAnExistingBranchAsksAndRecordsNoDeletion(t *testing.T) {
	wd := fixture(t)
	for _, c := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"}, {"branch", "other"}} {
		if out, err := execIn(wd, "git", c...); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	for _, line := range []string{
		"git checkout -b other",
		"git switch -c other",
		"git switch dev -c other",
		"git switch --crea=other HEAD",
	} {
		a := analyze(t, wd, line, true)
		if v := a.Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: class %v, want Unrecoverable (asks)", line, v.Class)
		}
		for _, inv := range inverses(a) {
			if strings.Contains(inv, "branch -D") {
				t.Errorf("%s: records a deletion of a branch it did not create: %s", line, inv)
			}
		}
	}
}
