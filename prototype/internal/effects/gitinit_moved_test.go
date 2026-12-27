package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #469: git init that makes its repository where an earlier part of the line moved
// or removed one cannot be undone, since the new repository's files are not
// recorded as made, so it must ask. Any other git init, and moving .git alone,
// are unchanged.
func TestGitInitWhereAnEarlierPartMovedARepositoryAway(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(work, ".git", "HEAD"), []byte("ref: refs/heads/other\n"), 0o644)
	os.MkdirAll(filepath.Join(work, "sub", ".git"), 0o755)

	asks := []string{
		"mv .git old.git && git init -q",
		"mv .git old.git; git init -q",
		"mv .git ../old.git && git init -q",
		"mv -T .git old.git && git init -q",
		"rm -rf .git && git init -q",
		"mv .git old.git && git init -q -b main",
		"mv .git old.git && git init -q --initial-branch=main",
		"mv .git old.git && git init -q .",
		"mv .git old.git && git -C . init -q",
		"mv sub/.git old.git && git init -q sub",
		"mv .git old.git && git init -q --template=/usr/share/git-core/templates",
		"mv .git old.git && git init -q && git add -A",
		// The value of an option comes before the directory, and git takes any
		// unique prefix of a long option (#436).
		"mv .git old.git && git init --initial-br dev .",
		"mv .git old.git && git init --initial-branch dev .",
		"mv .git old.git && git init -b dev .",
		"mv .git old.git && git init --templ /usr/share/git-core/templates .",
		"mv .git old.git && git init --obj sha1 .",
		"mv .git old.git && git init --ref-f files .",
	}
	for _, cmd := range asks {
		if a := analyze(t, work, cmd, false); len(a.Issues) == 0 {
			t.Errorf("%s: no issue, so it reads as safe", cmd)
		}
	}

	quiet := []string{
		"mv .git old.git",
		"git init -q",
		"git init -q fresh",
		"mv a.txt b.txt && git init -q",
		"mv sub/.git old.git && git init -q",
	}
	for _, cmd := range quiet {
		a := analyze(t, work, cmd, false)
		for _, is := range a.Issues {
			if strings.Contains(is.Reason, "git init makes a new repository") {
				t.Errorf("%s: git init asked where no repository was moved: %+v", cmd, is)
			}
		}
	}
}
