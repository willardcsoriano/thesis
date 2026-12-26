package effects

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/testenv"
)

func init() { testenv.HermeticGit() }

// #417: git init makes a .git the folder snapshot cannot see, so the undo has to
// be told about it.
func TestGitInitRecordsTheRepositoryItMakes(t *testing.T) {
	wd := t.TempDir()
	if err := os.Mkdir(filepath.Join(wd, "there"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cmd     string
		subject string
		effects []string
	}{
		{"git init", "git:init:" + wd, []string{"create .git"}},
		{"git init newrepo", "git:init:" + wd + "/newrepo", []string{"create newrepo", "create newrepo/.git"}},
		{"git init -q -b main newrepo", "git:init:" + wd + "/newrepo", []string{"create newrepo", "create newrepo/.git"}},
		{"git init --initial-branch=main a/b/c", "git:init:" + wd + "/a/b/c", []string{"create a", "create a/b", "create a/b/c", "create a/b/c/.git"}},
		{"git -C there init", "git:init:" + wd + "/there", []string{"create there/.git"}},
		{"mkdir m && git -C m init", "git:init:" + wd + "/m", []string{"create m", "create m/.git"}},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			a := analyze(t, wd, tc.cmd, false)
			if len(a.Issues) != 0 {
				t.Fatalf("issues: %+v", a.Issues)
			}
			if len(a.States) != 1 || a.States[0].Subject != tc.subject {
				t.Fatalf("states = %+v, want one for %s", a.States, tc.subject)
			}
			got := rel(wd, a)
			if strings.Join(got, "|") != strings.Join(tc.effects, "|") {
				t.Errorf("effects = %v, want %v", got, tc.effects)
			}
		})
	}
}

// git -C names a folder that must exist; git refuses otherwise and makes nothing.
func TestGitInitInAFolderThatIsNotThereRecordsNothing(t *testing.T) {
	wd := t.TempDir()
	a := analyze(t, wd, "git -C nowhere init", false)
	if len(a.States) != 0 || len(a.Effects) != 0 {
		t.Errorf("states %+v effects %+v, want none", a.States, a.Effects)
	}
}

// A folder git init has already been run in is a re-init: it changes nothing the
// undo must reverse.
func TestGitInitOfAnExistingRepositoryRecordsNothing(t *testing.T) {
	wd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wd, "r", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"git init r", "git -C r init", "git init r && git init r"} {
		a := analyze(t, wd, cmd, false)
		if len(a.States) != 0 {
			t.Errorf("%q: states = %+v, want none", cmd, a.States)
		}
	}
	// ...but a second init of a repository this same line made is also one.
	a := analyze(t, wd, "git init n && git init n", false)
	if len(a.States) != 1 {
		t.Errorf("a repeated init: states = %+v, want one", a.States)
	}
}

// A repository somewhere other than a .git in the folder cannot be undone by
// removing .git, so the line is opaque and asks.
func TestGitInitElsewhereIsOpaque(t *testing.T) {
	wd := t.TempDir()
	for _, cmd := range []string{
		"git init --bare r",
		"git init --separate-git-dir=/x r",
		"git --git-dir=/x init",
		"git --work-tree=/x init",
	} {
		a := analyze(t, wd, cmd, false)
		if len(a.Issues) == 0 {
			t.Errorf("%q: no issue raised, want one (states %+v)", cmd, a.States)
		}
	}
}

// The folder this line makes and the .git inside it are both known to a later part
// of the same line, so removing the folder is not mistaken for removing an empty one.
func TestGitInitThenRmdirKnowsTheFolderIsNotEmpty(t *testing.T) {
	wd := t.TempDir()
	a := analyze(t, wd, "git init d && rmdir d", false)
	if len(a.States) != 1 {
		t.Fatalf("states = %+v, want the init", a.States)
	}
}

func runInverse(t *testing.T, argv []string) (string, error) {
	t.Helper()
	out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
	return string(out), err
}

// The inverse runs for real: it removes a repository nothing has been committed in,
// leaves one with a commit alone and says so, and does nothing when there is no .git.
func TestGitInitInverseRemovesOnlyAnUnbornRepository(t *testing.T) {
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	inverseOf := func(dir string) []string { return removeUnbornGitDir(dir) }

	t.Run("unborn repository is removed, read-only objects included", func(t *testing.T) {
		d := t.TempDir()
		git(d, "init", "-q")
		if err := os.WriteFile(filepath.Join(d, "f"), []byte("f"), 0o644); err != nil {
			t.Fatal(err)
		}
		git(d, "add", "f") // a staged file makes a read-only object
		if out, err := runInverse(t, inverseOf(d)); err != nil {
			t.Fatalf("inverse failed: %v\n%s", err, out)
		}
		if _, err := os.Lstat(filepath.Join(d, ".git")); !os.IsNotExist(err) {
			t.Errorf(".git is still there: %v", err)
		}
		if b, err := os.ReadFile(filepath.Join(d, "f")); err != nil || string(b) != "f" {
			t.Errorf("the person's file was touched: %q, %v", b, err)
		}
	})

	t.Run("a repository with a commit is refused and left intact", func(t *testing.T) {
		d := t.TempDir()
		git(d, "init", "-q")
		git(d, "config", "user.email", "t@t")
		git(d, "config", "user.name", "t")
		if err := os.WriteFile(filepath.Join(d, "f"), []byte("f"), 0o644); err != nil {
			t.Fatal(err)
		}
		git(d, "add", "f")
		git(d, "commit", "-qm", "work")
		out, err := runInverse(t, inverseOf(d))
		if err == nil {
			t.Fatalf("inverse succeeded on a repository with a commit:\n%s", out)
		}
		if !strings.Contains(out, "commits") {
			t.Errorf("no reason given: %q", out)
		}
		git(d, "log", "--oneline") // still a working repository
	})

	t.Run("no .git is not an error", func(t *testing.T) {
		d := t.TempDir()
		if out, err := runInverse(t, inverseOf(d)); err != nil {
			t.Fatalf("inverse failed with no .git: %v\n%s", err, out)
		}
	})

	t.Run("a folder name with spaces and a leading dash", func(t *testing.T) {
		parent := t.TempDir()
		d := filepath.Join(parent, "-a b")
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		git(d, "init", "-q")
		if out, err := runInverse(t, inverseOf(d)); err != nil {
			t.Fatalf("inverse failed: %v\n%s", err, out)
		}
		if _, err := os.Lstat(filepath.Join(d, ".git")); !os.IsNotExist(err) {
			t.Errorf(".git is still there: %v", err)
		}
	})
}
