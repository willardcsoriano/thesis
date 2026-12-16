package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"synapseos/internal/testenv"
	"synapseos/internal/treesnap"
)

func TestMain(m *testing.M) {
	testenv.HermeticGit()
	os.Exit(m.Run())
}

// state is each entry's content, mode and time. The git index is left out: it
// records inode numbers and change times, which no two copies share.
func state(t *testing.T, dir string) (treesnap.Snapshot, map[string]string) {
	t.Helper()
	s, err := treesnap.Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	delete(s, "Projects/recipes/.git/index")
	times := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		info, err := d.Info()
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(dir, p)
		times[rel] = info.ModTime().UTC().String()
		return nil
	})
	return s, times
}

func TestEveryRunIsTheSame(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	if err := generate(a); err != nil {
		t.Fatal(err)
	}
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	t.Setenv("GIT_AUTHOR_NAME", "someone else")
	if err := generate(b); err != nil {
		t.Fatal(err)
	}
	sa, ta := state(t, a)
	sb, tb := state(t, b)
	if d := treesnap.Diff(sa, sb); len(d) != 0 {
		t.Errorf("content or mode differs: %v", d)
	}
	for p, when := range ta {
		if tb[p] != when {
			t.Errorf("%s: time %s and %s", p, when, tb[p])
		}
	}

	repo := filepath.Join(a, "Projects", "recipes")
	out, err := exec.Command("git", "-C", repo, "status", "--porcelain").Output()
	if err != nil || string(out) != " M soup.md\n?? ideas.txt\n" {
		t.Errorf("status %q, %v", out, err)
	}
	out, err = exec.Command("git", "-C", repo, "log", "--format=%an %s").Output()
	if err != nil || string(out) != "study Add bread\nstudy Add soup\n" {
		t.Errorf("log %q, %v", out, err)
	}
}

func TestRefusesAFolderWithFilesInIt(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := generate(dir); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("got %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("wrote into it: %v", entries)
	}
}
