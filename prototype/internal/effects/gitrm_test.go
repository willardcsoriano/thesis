package effects

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitRmRepo is the fixture committed, then a.txt staged as another version and
// edited again, so its index entry holds a blob the commit and the file do not.
func gitRmRepo(t *testing.T) (wd, stagedOID string) {
	t.Helper()
	wd = fixture(t)
	git := func(args ...string) string {
		t.Helper()
		out, err := execIn(wd, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i")
	os.WriteFile(filepath.Join(wd, "a.txt"), []byte("staged\n"), 0o644)
	git("add", "a.txt")
	os.WriteFile(filepath.Join(wd, "a.txt"), []byte("edited after\n"), 0o644)
	return wd, git("rev-parse", ":a.txt")
}

func TestGitRmSavesTheFileAndItsIndexEntry(t *testing.T) {
	wd, oid := gitRmRepo(t)
	entry := "update-index --add --cacheinfo 100644," + oid + ",a.txt"
	for _, cmd := range []string{
		"git rm -f a.txt",
		"git rm -f 'a*'",
		"git rm -f ':/a.txt'",
		"cd src && git rm -f ':/a.txt'",
		"cd src && git rm -f ../a.txt",
	} {
		t.Run(cmd, func(t *testing.T) {
			a := analyze(t, wd, cmd, true)
			if v := a.Verdict(); v.Class != RecoverableWithCapture {
				t.Fatalf("class = %s, issues %+v", v.Class, a.Issues)
			}
			found := false
			for _, e := range rel(wd, a) {
				found = found || e == "remove a.txt"
			}
			if !found {
				t.Errorf("a.txt is not recorded as removed: %v", rel(wd, a))
			}
			ok := false
			for _, inv := range inverses(a) {
				ok = ok || strings.HasSuffix(inv, entry)
			}
			if !ok {
				t.Errorf("no inverse puts the staged entry back (want ...%s): %v", entry, inverses(a))
			}
		})
	}
}

func TestGitRmOfAFolderNamesEachFileOnce(t *testing.T) {
	wd, _ := gitRmRepo(t)
	a := analyze(t, wd, "git rm -rq src", true)
	if v := a.Verdict(); v.Class != RecoverableWithCapture {
		t.Fatalf("class = %s, issues %+v", v.Class, a.Issues)
	}
	got := rel(wd, a)
	has := func(e string) bool {
		for _, g := range got {
			if g == e {
				return true
			}
		}
		return false
	}
	if !has("remove src") || has("remove src/main.go") {
		t.Errorf("the folder should be saved whole, not file by file too: %v", got)
	}
	entries := 0
	for _, inv := range inverses(a) {
		if strings.Contains(inv, "update-index --add --cacheinfo") && strings.HasSuffix(inv, ",src/main.go") {
			entries++
		}
	}
	if entries != 1 {
		t.Errorf("src/main.go's index entry should be put back once, got %d: %v", entries, inverses(a))
	}
}

func TestGitRmWhatItCannotPutBackAsks(t *testing.T) {
	wd, _ := gitRmRepo(t)
	// Resolution is off: which files a pathspec names, and what the index holds, is unknown.
	if v := analyze(t, wd, "git rm -f ':/a.txt'", false).Verdict(); v.Class != Unrecoverable {
		t.Errorf("an unresolved pathspec: %s", v.Class)
	}
	// An unmerged path keeps three blobs, and a single entry cannot restore them.
	run := func(stdin string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = wd
		cmd.Stdin = strings.NewReader(stdin)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("", "update-index", "--force-remove", "b.txt")
	oid, err := execIn(wd, "git", "rev-parse", "HEAD:a.txt")
	if err != nil {
		t.Fatal(err)
	}
	o := strings.TrimSpace(string(oid))
	run("100644 "+o+" 1\tb.txt\n100644 "+o+" 2\tb.txt\n100644 "+o+" 3\tb.txt\n", "update-index", "--index-info")
	if v := analyze(t, wd, "git rm -f b.txt", true).Verdict(); v.Class != Unrecoverable {
		t.Errorf("an unmerged path: %s", v.Class)
	}
}

func TestGitRmCachedAndOutsideARepositoryAreUnchanged(t *testing.T) {
	wd := fixture(t)
	if a := analyze(t, wd, "git rm -f a.txt", true); len(inverses(a)) != 0 {
		t.Errorf("no repository, so no index entry to put back: %v", inverses(a))
	}
	wd, _ = gitRmRepo(t)
	a := analyze(t, wd, "git rm -q --cached a.txt", true)
	for _, e := range rel(wd, a) {
		if e == "remove a.txt" {
			t.Errorf("--cached keeps the file: %v", rel(wd, a))
		}
	}
}
