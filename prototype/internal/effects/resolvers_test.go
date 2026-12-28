package effects

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The resolvers are the riskiest part of the analysis: they are where it runs other
// commands, and where all three defects found on 2026-10-09 were. These tests cover
// their option handling and their fail-closed exits.

func TestXargsOptions(t *testing.T) {
	runRuleCases(t, []ruleCase{
		{"printf 'a.txt b.txt' | xargs -r rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt b.txt' | xargs --no-run-if-empty --verbose rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt\\nb.txt\\n' | xargs -I % rm %", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt\\nb.txt\\n' | xargs -i rm {}", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt\\nb.txt\\n' | xargs --replace=X rm X", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt,b.txt' | xargs -d , rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt,b.txt' | xargs --delimiter=, rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt\\nb.txt\\n' | xargs -d '\\n' rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt b.txt' | xargs --max-args=1 rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt b.txt' | xargs -P 4 rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt b.txt' | xargs -- rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		// clusters of short flags, each letter read in turn
		{"printf 'a.txt\\0b.txt\\0' | xargs -0r rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt\\0b.txt\\0' | xargs -0n1 rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt\\0b.txt\\0' | xargs -0I% rm %", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt\\nb.txt\\n' | xargs -rI {} rm {}", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt\\nb.txt\\n' | xargs -ri rm {}", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt\\nb.txt\\n' | xargs -ri% rm %", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt\\nb.txt\\n' | xargs -rL1 rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt b.txt' | xargs -rn 1 rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt,b.txt' | xargs -rd, rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt,b.txt' | xargs -rd , rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		{"printf 'a.txt b.txt' | xargs -rP4 rm", true, RecoverableWithCapture, []string{"remove a.txt", "remove b.txt"}, nil},
		// GNU xargs without -0 cuts each line at its first NUL: only the first name survives
		{"printf 'a.txt\\0b.txt\\0' | xargs rm", true, RecoverableWithCapture, []string{"remove a.txt"}, []string{"remove b.txt"}},
		// a read-only command run by xargs needs no resolution
		{"ls | xargs echo", false, Recoverable, nil, nil},
		// fail-closed exits
		{"rm b.txt | xargs rm", true, Unrecoverable, nil, nil}, // the producer is not read-only
		{"ls | xargs rm", false, Unrecoverable, nil, nil},      // no resolver
		{"cd -; ls | xargs rm", true, Unrecoverable, nil, nil}, // unknown directory
		{"ls | xargs rm $UNSET_VARIABLE_XYZ", true, Unrecoverable, nil, nil},
		{"xargs -a nothing-here.txt rm", true, Unrecoverable, nil, nil},
	})
}

func TestXargsArgumentFileAndBounds(t *testing.T) {
	wd := fixture(t)
	if err := os.WriteFile(filepath.Join(wd, "list.txt"), []byte("a.txt\nb.txt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"xargs -a list.txt rm", "xargs --arg-file list.txt rm", "xargs -ra list.txt rm"} {
		a := analyze(t, wd, cmd, true)
		if got := rel(wd, a); len(got) != 2 || a.Verdict().Class != RecoverableWithCapture {
			t.Errorf("%s: %v %+v", cmd, got, a.Issues)
		}
	}
	an := New(wd)
	an.Run = DefaultRunner(defaultTestTimeout)
	an.MaxItems = 1
	if v := an.Analyze(context.Background(), "printf 'a.txt b.txt' | xargs rm").Verdict(); v.Class != Unrecoverable {
		t.Errorf("over the item bound: %s", v.Class)
	}
	failing := New(wd)
	failing.Run = func(context.Context, string, []string) ([]byte, error) { return nil, errors.New("timed out") }
	if v := failing.Analyze(context.Background(), "ls | xargs rm").Verdict(); v.Class != Unrecoverable {
		t.Errorf("a resolver that fails: %s", v.Class)
	}
}

func TestRsyncResolvesThroughItsDryRun(t *testing.T) {
	if _, err := exec.LookPath("rsync"); err != nil {
		t.Skip("rsync is not installed")
	}
	wd := fixture(t)
	// backup/ starts with old.txt; give it a stale x.log for logs/ to overwrite.
	if err := os.WriteFile(filepath.Join(wd, "backup/x.log"), []byte("stale, longer than the source\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runRuleCasesIn(t, wd, []ruleCase{
		{"rsync -a src/ backup/", true, Recoverable, []string{"create backup/main.go"}, []string{"remove backup/old.txt"}},
		{"rsync -a --delete src/ backup/", true, RecoverableWithCapture, []string{"create backup/main.go", "remove backup/old.txt"}, nil},
		{"rsync -a src backup/", true, Recoverable, []string{"create backup/src", "create backup/src/main.go"}, nil},
		{"rsync -a logs/ backup/", true, RecoverableWithCapture, []string{"write backup/x.log", "create backup/y.log"}, nil},
		{"rsync -a src", true, Recoverable, nil, nil},
		{"rsync -a -e ssh src/ dest/", true, Unrecoverable, nil, nil},
		{"rsync -a --remove-source-files src/ dest/", true, Unrecoverable, nil, nil},
		{"rsync -a --remove-sent-files src/ dest/", true, Unrecoverable, nil, nil},
		{"rsync -a src/ backup/", false, Unrecoverable, nil, nil}, // no resolver
		{"rsync -a $UNSET_VARIABLE_XYZ backup/", true, Unrecoverable, nil, nil},
		{"rename 's/a/b/' $UNSET_VARIABLE_XYZ", true, Unrecoverable, nil, nil},
	})
}

func TestGitWorkingTreeCommands(t *testing.T) {
	wd := fixture(t)
	for _, c := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"}} {
		if out, err := execIn(wd, "git", c...); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(wd, "a.txt"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runRuleCasesIn(t, wd, []ruleCase{
		// commands that put tracked files back to HEAD overwrite the edit, so it is captured
		{"git checkout -- a.txt", true, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"git checkout a.txt", true, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"git restore a.txt", true, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"git checkout -f", true, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"git switch --discard-changes main", true, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"git -C . reset --hard", true, RecoverableWithCapture, []string{"write a.txt"}, nil},
		// restoring the index leaves the working tree alone, and the index is copied
		{"git restore --staged a.txt", true, RecoverableWithCapture, []string{"write .git/index"}, nil},
		// ones that leave the working tree alone
		{"git switch main", true, Recoverable, nil, nil},
		{"git checkout main", true, Recoverable, nil, nil},
		{"git reset --soft HEAD", true, Recoverable, nil, nil},
		// adding to the index, or taking a file out of it, changes the index: copied
		{"git add .", true, RecoverableWithCapture, []string{"write .git/index"}, nil},
		{"git stage a.txt", true, RecoverableWithCapture, []string{"write .git/index"}, nil},
		{"git rm --cached a.txt", true, RecoverableWithCapture, []string{"write .git/index"}, nil},
		// a dry run changes nothing
		{"git add -n .", true, Recoverable, nil, nil},
		{"git rm --cached --dry-run a.txt", true, Recoverable, nil, nil},
		// file operations through git
		{"git rm b.txt", true, RecoverableWithCapture, []string{"remove b.txt"}, nil},
		{"git mv a.txt c.txt", true, RecoverableWithCapture, []string{"create c.txt", "write .git/index"}, nil},
		{"git clean --force -d -- logs", true, Recoverable, nil, nil}, // nothing untracked there
		// discarding saved work or history asks
		{"git stash drop", true, Unrecoverable, nil, nil},
		{"git stash -u", true, Unrecoverable, nil, nil},
		{"git stash pop", true, Unrecoverable, nil, nil},
		{"git branch -D feature", true, Unrecoverable, nil, nil},
		{"git tag -d v1", true, Unrecoverable, nil, nil},
		{"git remote remove origin", true, Unrecoverable, nil, nil},
		// fail-closed exits
		{"git clean -fd", false, Unrecoverable, nil, nil}, // no resolver
		{"git clean $UNSET_VARIABLE_XYZ", true, Unrecoverable, nil, nil},
	})
	// Outside a repository, checkout has no tracked files to overwrite.
	outside := fixture(t)
	if v := analyze(t, outside, "git checkout -- a.txt", true).Verdict(); v.Class != Recoverable {
		t.Errorf("outside a repository: %s", v.Class)
	}
}

// #328: from a subfolder a whole-tree form lists the whole tree, and a form with
// paths lists only what they name, read from that folder.
func TestGitDirtyFilesFromASubfolder(t *testing.T) {
	wd := fixture(t)
	for _, c := range [][]string{{"init", "-q", "-b", "main"}, {"config", "diff.relative", "true"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"}} {
		if out, err := execIn(wd, "git", c...); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	for _, f := range []string{"a.txt", "src/main.go"} {
		if err := os.WriteFile(filepath.Join(wd, f), []byte("edited\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	all := []string{"write a.txt", "write src/main.go"}
	runRuleCasesIn(t, wd, []ruleCase{
		{"cd src && git checkout -f", true, RecoverableWithCapture, all, nil},
		{"git -C src checkout -f", true, RecoverableWithCapture, all, nil},
		{"git -C src switch --discard-changes main", true, RecoverableWithCapture, all, nil},
		{"git -C src stash", true, RecoverableWithCapture, all, nil},
		{"cd src && git checkout -- main.go", true, RecoverableWithCapture, []string{"write src/main.go"}, nil},
		{"git -C src restore .", true, RecoverableWithCapture, []string{"write src/main.go"}, nil},
		{"cd src && git checkout -f -- ../a.txt", true, RecoverableWithCapture, []string{"write a.txt"}, nil},
	})
}

// #335: the repository is found where git finds it, through every link, and a
// pathspec that names no file that exists (a glob, ":/") is still a pathspec.
func TestGitThroughALinkAndAPathspec(t *testing.T) {
	base := t.TempDir()
	if r, err := filepath.EvalSymlinks(base); err == nil {
		base = r
	}
	wd := filepath.Join(base, "repo")
	other := filepath.Join(base, "other")
	put := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for dir, files := range map[string][]string{wd: {"a.txt", "src/main.go"}, other: {"o.txt"}} {
		for _, f := range files {
			put(filepath.Join(dir, f), "x\n")
		}
		for _, c := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"}} {
			if out, err := execIn(dir, "git", c...); err != nil {
				t.Fatalf("git %v: %v %s", c, err, out)
			}
		}
	}
	for _, f := range []string{filepath.Join(wd, "a.txt"), filepath.Join(wd, "src/main.go"), filepath.Join(other, "o.txt")} {
		put(f, "edited\n")
	}
	put(filepath.Join(wd, "untracked.txt"), "u\n")
	put(filepath.Join(wd, "src/new.txt"), "n\n")
	// L leads from outside the repository into a folder in it, and repo/o leads
	// from inside it to the other repository.
	for link, to := range map[string]string{filepath.Join(base, "L"): filepath.Join(wd, "src"), filepath.Join(wd, "o"): other} {
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
	}
	L, O := filepath.Join(base, "L"), filepath.Join(wd, "o")
	inRepo := []string{"write a.txt", "write src/main.go"}
	runRuleCasesIn(t, wd, []ruleCase{
		{"git -C " + L + " checkout -f", true, RecoverableWithCapture, nil, nil},
		{"git -C " + L + " reset --hard", true, RecoverableWithCapture, nil, nil},
		{"git -C " + L + " stash", true, RecoverableWithCapture, nil, nil},
		{"cd " + L + " && git checkout -f", true, RecoverableWithCapture, nil, nil},
		{"cd " + L + " && git reset --hard", true, RecoverableWithCapture, nil, nil},
		// A ".." after a link is read from where the link leads, as git does, not
		// from the folder that holds the link (#402).
		{"git -C " + L + "/.. checkout -f", true, RecoverableWithCapture, inRepo, nil},
		{"git -C " + L + "/.. reset --hard", true, RecoverableWithCapture, inRepo, nil},
		{"git -C " + L + "/../.. stash", true, Recoverable, nil, nil},
		// git clean joins -C the same way: through L/.. it is the repository's root.
		{"git -C " + L + "/.. clean -f", true, RecoverableWithCapture, []string{"remove untracked.txt", "remove src/new.txt"}, nil},
		{"git -C " + L + "/.. clean -fd", true, RecoverableWithCapture, []string{"remove untracked.txt"}, nil},
		{"git -C " + L + " clean -f", true, RecoverableWithCapture, []string{"remove src/new.txt"}, nil},
		{"git -C " + L + "/../src/.. stash", true, RecoverableWithCapture, inRepo, nil},
		{"git -C " + O + " checkout -f", true, RecoverableWithCapture, nil, nil},
		{"git -C " + O + " stash", true, RecoverableWithCapture, nil, nil},
		{"git checkout ':/'", true, RecoverableWithCapture, inRepo, nil},
		{"git checkout '*.go'", true, RecoverableWithCapture, []string{"write src/main.go"}, nil},
		{"git checkout 'a.*'", true, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"git checkout 'src/*'", true, RecoverableWithCapture, []string{"write src/main.go"}, nil},
		{"git checkout ':(top)a.txt'", true, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"git checkout main '*.go'", true, RecoverableWithCapture, []string{"write src/main.go"}, nil},
		// A name that may be a branch overwrites nothing without -f.
		{"git checkout main", true, Recoverable, nil, nil},
		{"git checkout feature/x", true, Recoverable, nil, nil},
	})
	// The folder where the links lead is what the paths are, whatever name reached it.
	for _, tc := range []struct {
		cmd  string
		want []string
	}{
		{"git -C " + L + " checkout -f", inRepo},
		{"git -C " + L + " reset --hard", inRepo},
		{"git -C " + L + " stash", inRepo},
		{"git -C " + L + "/.. checkout -f", inRepo},
		{"git -C " + L + "/.. reset --hard", inRepo},
		{"git -C " + O + " checkout -f", []string{filepath.Join(other, "o.txt")}},
		{"git -C " + O + " stash", []string{filepath.Join(other, "o.txt")}},
	} {
		t.Run("paths "+tc.cmd, func(t *testing.T) {
			got := map[string]bool{}
			for _, e := range analyze(t, wd, tc.cmd, true).Effects {
				if e.Kind == Write {
					got[e.Path] = true
				}
			}
			for _, w := range tc.want {
				if !filepath.IsAbs(w) {
					w = filepath.Join(wd, strings.TrimPrefix(w, "write "))
				}
				if !got[w] {
					t.Errorf("no write of %s; effects: %v", w, got)
				}
			}
		})
	}
}

func TestAptUnmodelledForms(t *testing.T) {
	runRuleCases(t, []ruleCase{
		{"apt", false, Unrecoverable, nil, nil},
		{"apt frobnicate", false, Unrecoverable, nil, nil},
		{"apt install $UNSET_VARIABLE_XYZ", false, Unrecoverable, nil, nil},
		{"apt-get update", false, Recoverable, nil, nil},
	})
}

// runRuleCasesIn is runRuleCases against one prepared directory instead of a fresh fixture.
func runRuleCasesIn(t *testing.T, wd string, cases []ruleCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.cmd, func(t *testing.T) {
			a := analyze(t, wd, tc.cmd, tc.resolve)
			checkRuleCase(t, wd, a, tc)
		})
	}
}
