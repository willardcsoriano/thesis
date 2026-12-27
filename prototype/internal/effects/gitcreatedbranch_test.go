package effects

import (
	"strings"
	"testing"
)

// #414: the new branch's name is the value of the create option wherever it
// stands, as git reads it, never the first word that is not an option (which is
// the start point when it comes first). A line whose name cannot be told apart
// gives "" so that it asks.
func TestGitCreatedBranchIsReadAsGitReadsIt(t *testing.T) {
	for _, tc := range []struct {
		sub  string
		args []string
		want string
	}{
		{"checkout", []string{"-b", "nb"}, "nb"},
		{"checkout", []string{"-b", "nb", "dev"}, "nb"},
		{"checkout", []string{"dev", "-b", "nb"}, "nb"},
		{"checkout", []string{"-bnb", "dev"}, "nb"},
		{"checkout", []string{"dev", "-bnb"}, "nb"},
		{"checkout", []string{"-qb", "nb", "dev"}, "nb"},
		{"checkout", []string{"-B", "nb", "dev"}, "nb"},
		{"checkout", []string{"-t", "-b", "nb", "origin/dev"}, "nb"},
		{"switch", []string{"-c", "nb", "dev"}, "nb"},
		{"switch", []string{"dev", "-c", "nb"}, "nb"},
		{"switch", []string{"-cnb", "dev"}, "nb"},
		{"switch", []string{"dev", "-cnb"}, "nb"},
		{"switch", []string{"-qc", "nb", "dev"}, "nb"},
		{"switch", []string{"--create=nb", "dev"}, "nb"},
		{"switch", []string{"dev", "--create=nb"}, "nb"},
		{"switch", []string{"--create", "nb", "dev"}, "nb"},
		{"switch", []string{"dev", "--create", "nb"}, "nb"},
		{"switch", []string{"--crea=nb", "dev"}, "nb"},
		{"switch", []string{"--cr=nb", "dev"}, "nb"},
		{"switch", []string{"--force-create=nb", "dev"}, "nb"},
		{"switch", []string{"--force-c", "nb", "dev"}, "nb"},
		{"switch", []string{"-C", "nb", "dev"}, "nb"},
		{"switch", []string{"-c", "nb", "--", "dev"}, "nb"},

		// Cannot be told apart: it asks.
		{"switch", []string{"--c=nb", "dev"}, ""},    // create or conflict
		{"switch", []string{"--f=nb", "dev"}, ""},    // force or force-create
		{"switch", []string{"--forc=nb", "dev"}, ""}, // force or force-create
		{"switch", []string{"--create=nb", "--no-create", "dev"}, ""},
		{"switch", []string{"--no-create=nb", "dev"}, ""},
		{"switch", []string{"-c", "nb", "-C", "other"}, ""}, // two names
		{"checkout", []string{"-b", "nb", "-b", "other"}, ""},
		{"checkout", []string{"-b"}, ""},
		{"switch", []string{"--create"}, ""},
		{"checkout", []string{"-b", ""}, ""},
		{"checkout", []string{"-b", "-q", "dev"}, ""}, // a name that starts with a dash
		{"checkout", []string{"-Ub"}, ""},
		{"checkout", []string{"dev"}, ""},
		{"checkout", []string{"-b", "--", "nb"}, ""}, // after -- is no option value
	} {
		if got := gitCreatedBranch(tc.sub, tc.args); got != tc.want {
			t.Errorf("git %s %q: name %q, want %q", tc.sub, tc.args, got, tc.want)
		}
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
