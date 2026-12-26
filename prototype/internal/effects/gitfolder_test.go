package effects

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// -C may be given more than once, and each one is applied from the folder the one
// before it led to. gitSplit kept only the last (#457).
func TestGitSplitKeepsEveryDashC(t *testing.T) {
	for args, want := range map[string][]string{
		"status":                                    nil,
		"-C a status":                               {"a"},
		"-C a -C b status":                          {"a", "b"},
		"-C a -c x=y -C .. reset --hard":            {"a", ".."},
		"-C a --no-pager -C b -C c checkout -f":     {"a", "b", "c"},
		"--git-dir x -C a --work-tree y -C b stash": {"a", "b"},
	} {
		dirs, _, _ := gitSplit(strings.Fields(args))
		if !reflect.DeepEqual(dirs, want) {
			t.Errorf("gitSplit(%q) folders = %q, want %q", args, dirs, want)
		}
	}
}

// gitFolderRepo builds parent/work, a repository with tracked changes in kept and
// sub/a, and parent/L, a link to work/sub, so that "L/.." is work only if the link
// is followed first. The line runs from parent.
func gitFolderRepo(t *testing.T) (parent string) {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(parent, "work")
	for p, body := range map[string]string{"kept": "k", "sub/a": "a"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(work, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}, {"add", "."}, {"commit", "-qm", "x"}} {
		if out, err := execIn(work, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for p, body := range map[string]string{"kept": "changed", "sub/a": "changed"} {
		if err := os.WriteFile(filepath.Join(work, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(work, "sub"), filepath.Join(parent, "L")); err != nil {
		t.Fatal(err)
	}
	return parent
}

// Every route to the repository's top names the tracked files a hard reset would
// overwrite, so undo captures them: the folder is resolved through links and every
// -C, not read as text.
func TestGitFolderIsResolvedThroughLinksAndEveryDashC(t *testing.T) {
	parent := gitFolderRepo(t)
	want := []string{"write work/kept", "write work/sub/a"}
	for _, cmd := range []string{
		"git -C work/sub -C .. reset -q --hard",
		"git -C L -C .. reset -q --hard",
		"git -C L -C ../ reset -q --hard",
		"git -C work -C sub -C .. reset -q --hard",
		"git -C work -C . reset -q --hard",
		"git -C work -C sub reset -q --hard",
		"cd -P L && cd .. && git reset -q --hard",
		"cd L && cd -P .. && git reset -q --hard",
		"cd -P L/.. && git reset -q --hard",
		"cd -P " + filepath.Join(parent, "L") + " && cd .. && git reset -q --hard",
		"git -C L -C .. checkout -q -f",
		"cd -P L && cd .. && git stash -q",
	} {
		a := analyze(t, parent, cmd, true)
		got := rel(parent, a)
		var writes []string
		for _, g := range got {
			if strings.HasPrefix(g, "write ") {
				writes = append(writes, g)
			}
		}
		if !reflect.DeepEqual(writes, want) {
			t.Errorf("%s: writes %q, want %q (issues %v)", cmd, writes, want, a.Issues)
		}
	}
}

// A link the line made is not on disk, so where it leads is not known: a git
// folder named through it, or a cd -P into it, makes the line ask.
func TestGitFolderThroughALinkTheLineMadeAsks(t *testing.T) {
	parent := gitFolderRepo(t)
	for _, cmd := range []string{
		"ln -s work L2 && git -C L2 checkout -q -f",
		"ln -s work L2 && git -C L2 reset -q --hard",
		"ln -s work L2 && git -C L2 stash -q",
		"ln -s work L2 && git -C . -C L2 reset -q --hard",
		"ln -s work L2 && git -C L2 -C sub reset -q --hard",
		"ln -s work L2 && cd -P L2 && git reset -q --hard",
		"ln -s work/sub L2 && cd -P L2 && cd .. && git reset -q --hard",
	} {
		if got := analyze(t, parent, cmd, true).Verdict().Class; got != Unrecoverable {
			t.Errorf("%s: class %v, want Unrecoverable", cmd, got)
		}
	}
}

// cd -P resolves every link in its operand, not only one that holds "..": the
// shell then stands in the real folder, and so does what follows it.
func TestCdPhysicalLeavesTheShellInTheRealFolder(t *testing.T) {
	parent := gitFolderRepo(t)
	for p, body := range map[string]string{"z.txt": "top", "work/z.txt": "work"} {
		if err := os.WriteFile(filepath.Join(parent, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(parent, "work", "sub", "z.txt"), []byte("sub"), 0o644); err != nil {
		t.Fatal(err)
	}
	for cmd, want := range map[string]string{
		"cd -P L && rm z.txt":           "remove work/sub/z.txt",
		"cd -P L/.. && rm z.txt":        "remove work/z.txt",
		"cd -P L && cd .. && rm z.txt":  "remove work/z.txt",
		"cd L && cd -P .. && rm z.txt":  "remove work/z.txt",
		"cd L && cd .. && rm z.txt":     "remove z.txt",
		"cd -P work/sub/.. && rm z.txt": "remove work/z.txt",
	} {
		a := analyze(t, parent, cmd, false)
		found := false
		for _, g := range rel(parent, a) {
			if g == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: effects %v, want %q among them", cmd, rel(parent, a), want)
		}
	}
}
