package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// The index copy is of the repository git finds around the folder it runs in. These
// commands run in a folder with no repository around it, or reach one through a
// link, and so change the index of a repository the copy is not of. Each must ask
// (#432, review of 92203afb).
func TestGitIndexOutsideTheRepositoryAround(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "o")
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}} {
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatal(err)
		}
		if out, err := execIn(repo, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(repo, "f"), []byte("f"), 0o644)
	os.WriteFile(filepath.Join(repo, "sub", "f"), []byte("f"), 0o644)
	// base has no repository around it; here is a link to a folder in the one at o.
	if err := os.Symlink(filepath.Join("o", "sub"), filepath.Join(base, "K")); err != nil {
		t.Fatal(err)
	}

	asks := []string{
		"git --git-dir=o/.git --work-tree=o add f",
		"git --git-dir=o/.git --work-tree=o add -A",
		"GIT_DIR=o/.git GIT_WORK_TREE=o git add f",
		"export GIT_DIR=o/.git GIT_WORK_TREE=o; git add f",
		"export GIT_DIR=o/.git GIT_WORK_TREE=o; git rm --cached f",
		"export GIT_DIR=o/.git GIT_WORK_TREE=o; git mv f g",
		// a link that is already there
		"cd K && git add f",
		"git -C K add f",
		"git -C K rm --cached f",
		// a link made on the line itself, which does not exist when it is analysed
		"ln -s o/sub L; cd L && git add f",
		"ln -s o/sub L; git -C L add f",
	}
	for _, cmd := range asks {
		a := analyze(t, base, cmd, true)
		if len(a.Issues) == 0 {
			t.Errorf("%s: no issue, so it reads as safe: %v", cmd, rel(base, a))
		}
	}
	// Control: no repository anywhere, and none named, is git's own error.
	for _, cmd := range []string{"git add f", "git rm --cached f", "git mv f g"} {
		a := analyze(t, base, cmd, true)
		if len(a.Issues) != 0 {
			t.Errorf("%s: asked: %v", cmd, a.Issues)
		}
	}
}

// gitDryRun is true only when nothing on the line may cancel the dry run: git takes
// the last of -n and --no-dry-run, and any unique prefix of a long option.
func TestGitDryRun(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"-n", "f"}, true},
		{[]string{"--dry-run", "f"}, true},
		{[]string{"--dry", "f"}, true},
		{[]string{"-An", "f"}, true},
		{[]string{"-n", "--no-dry-run", "f"}, false},
		{[]string{"--dry-run", "--no-dry-run", "f"}, false},
		{[]string{"-n", "--no-dry", "f"}, false},
		{[]string{"-n", "--no-d", "f"}, false},
		{[]string{"--no-dry-run", "-n", "f"}, false}, // over-asks, which is safe
		{[]string{"f"}, false},
		{[]string{"-A", "f"}, false},
		{[]string{"-n", "--", "--no-dry-run"}, true}, // after -- it is a file name
		{[]string{"--", "-n"}, false},
	} {
		if got := gitDryRun(tc.args); got != tc.want {
			t.Errorf("gitDryRun(%q) = %v, want %v", tc.args, got, tc.want)
		}
	}
}

// A plain git rm removes files from the tree and the index, and the index copy lists
// only what git rm --cached drops. Beside a clean or a hard reset it is one more
// change the line makes, so the line is not one the listing can be trusted for.
func TestPlainGitRmBesideAClean(t *testing.T) {
	work := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}} {
		if out, err := execIn(work, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(work, ".gitignore"), []byte("x\n"), 0o644)
	os.WriteFile(filepath.Join(work, "second.txt"), []byte("s\n"), 0o644)
	os.WriteFile(filepath.Join(work, ".env"), []byte("k\n"), 0o644)
	for _, args := range [][]string{{"add", ".gitignore", "second.txt"}, {"commit", "-qm", "x"}} {
		if out, err := execIn(work, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for _, cmd := range []string{
		"git rm .gitignore && git clean -fd",
		"git rm -f second.txt && git reset --hard",
		"git rm -f second.txt; git reset --hard",
		"cd . && git rm second.txt && git clean -f .env",
		"git rm -q ':/.gitignore' && git clean -fd",
		"git rm -q '.giti*' && git clean -fd",
		"git add -n --no-dry-run second.txt && git clean -fd",
	} {
		a := analyze(t, work, cmd, true)
		if len(a.Issues) == 0 {
			t.Errorf("%s: no issue, so the clean's listing is trusted: %v", cmd, rel(work, a))
		}
	}
}
