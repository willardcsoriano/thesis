package main

import (
	"os"
	"path/filepath"
	"testing"
)

// #470: six ways to write the same checkout, restore or switch that the check of
// #392 did not read as it is read by git, so an untracked file git replaces was
// neither saved nor asked about. Each row runs the loop, undoes it, and the
// folder must be as it was, or the person must have been told undo will not bring
// it back. The base fixture is untrackedInTheWay: branch "other" tracks gone.txt,
// deep/x and ignored.log, which the working tree holds as untracked files.

// Clustered short flags: -qs other is -q -s other.
func TestRestoreSourceInAClusterOfFlags(t *testing.T) {
	for _, line := range []string{
		"git restore -qs other .",
		"git restore -Ws other .",
		"git restore -qWs other gone.txt",
		"git restore -qsother .",
		"git restore -q -Ws other deep",
	} {
		untrackedRow(t, line, untrackedInTheWay)
	}
}

// An absolute path names the same file as the relative one.
func TestAbsolutePathOperandsAreReadAsPaths(t *testing.T) {
	for _, line := range []string{
		`git restore -q -s other "$PWD/gone.txt"`,
		`git checkout -q other -- "$PWD/gone.txt"`,
		`git restore -q -s other -- "$PWD"/deep`,
		`git checkout -q other -- $PWD`,
		`git restore -q -s other "$PWD"`,
		`git checkout -q other -- "$PWD/deep/x"`,
	} {
		untrackedRow(t, line, untrackedInTheWay)
	}
}

// A tag and a branch of one name: checkout takes the branch, rev-parse the tag.
func TestTagAndBranchOfOneName(t *testing.T) {
	setup := func(t *testing.T) (string, string) {
		dir, parent := untrackedInTheWay(t)
		runGit(t, dir, "tag", "other", "HEAD")
		return dir, parent
	}
	for _, line := range []string{
		"git checkout -q -f other",
		"git switch -q -f other",
	} {
		untrackedRow(t, line, setup)
	}
}

// An untracked link in the place of a file or a folder of the commit. git unlinks
// the link and writes the commit's entry; undo has no copy of a link.
func TestUntrackedLinkInTheWay(t *testing.T) {
	folderLink := func(t *testing.T) (string, string) {
		dir, parent := untrackedInTheWay(t)
		if err := os.RemoveAll(filepath.Join(dir, "deep")); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(dir, "real", "x"), "precious")
		if err := os.Symlink("real", filepath.Join(dir, "deep")); err != nil {
			t.Fatal(err)
		}
		return dir, parent
	}
	dangling := func(t *testing.T) (string, string) {
		dir, parent := untrackedInTheWay(t)
		if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/nonexistent-zz", filepath.Join(dir, "gone.txt")); err != nil {
			t.Fatal(err)
		}
		return dir, parent
	}
	fileLink := func(t *testing.T) (string, string) {
		dir, parent := untrackedInTheWay(t)
		if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(dir, "target"), "precious")
		if err := os.Symlink("target", filepath.Join(dir, "gone.txt")); err != nil {
			t.Fatal(err)
		}
		return dir, parent
	}
	for name, setup := range map[string]func(*testing.T) (string, string){"folder": folderLink, "dangling": dangling, "file": fileLink} {
		for _, line := range []string{
			"git checkout -q -f other",
			"git reset -q --hard other",
			"git restore -q -s other .",
			"git checkout -q other -- .",
		} {
			t.Run(name, func(t *testing.T) { untrackedRow(t, line, setup) })
		}
	}
}

// A start point written A...B is the merge base of the two.
func TestThreeDotStartPoint(t *testing.T) {
	setup := func(t *testing.T) (string, string) {
		dir, parent := cleanRepo(t)
		runGit(t, dir, "checkout", "-q", "-b", "other")
		put(t, filepath.Join(dir, "gone.txt"), "from other gone.txt")
		runGit(t, dir, "add", "gone.txt")
		runGit(t, dir, "commit", "-q", "-m", "other")
		runGit(t, dir, "checkout", "-q", "-b", "third")
		put(t, filepath.Join(dir, "t.txt"), "third")
		runGit(t, dir, "add", "t.txt")
		runGit(t, dir, "commit", "-q", "-m", "third")
		runGit(t, dir, "checkout", "-q", "@{-2}")
		put(t, filepath.Join(dir, "gone.txt"), "mine gone.txt")
		return dir, parent
	}
	for _, line := range []string{
		"git checkout -q -f other...third",
		"git switch -q -f --detach other...third",
		"git checkout -q -f -b nb other...third",
		"git switch -q -f -c nb other...third",
		"git reset -q --hard other...third",
		"git restore -q -s other...third .",
	} {
		untrackedRow(t, line, setup)
	}
}

// A forced creation with the start point written before -b: the two names are
// read by option, not by position.
func TestForcedCreateWithTheStartPointFirst(t *testing.T) {
	setup := func(t *testing.T) (string, string) {
		dir, parent := untrackedInTheWay(t)
		runGit(t, dir, "tag", "nb")
		return dir, parent
	}
	for _, line := range []string{
		"git checkout -q -f other -b nb",
		"git switch -q -f other -c nb",
		"git checkout -q -f other -B nb",
		"git switch -q -f other -C nb",
	} {
		untrackedRow(t, line, setup)
	}
}
