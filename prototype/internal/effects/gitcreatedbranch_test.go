package effects

import "testing"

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
