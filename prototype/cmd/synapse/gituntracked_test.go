package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #392: git checkout -f, reset --hard, switch -f, checkout REV -- . and restore
// --source=REV . write the files of another commit over the working tree. A
// file git does not track, but that the other commit does, is overwritten with
// no refusal and no copy. The preview listed only what differs from HEAD, so
// such a file was never saved. Each row runs the loop, then undoes it, and
// the folder must be as it was, or the person must have been asked or told.
// The fixture has a branch "other" that tracks four files whose names the
// working tree holds as untracked or ignored files with other content.
func untrackedInTheWay(t *testing.T) (dir, parent string) {
	t.Helper()
	dir, parent = cleanRepo(t)
	runGit(t, dir, "checkout", "-q", "-b", "other")
	for _, f := range []string{"gone.txt", "deep/x", "ignored.log"} {
		put(t, filepath.Join(dir, f), "from other "+f)
	}
	runGit(t, dir, "add", "-f", "gone.txt", "deep/x", "ignored.log")
	runGit(t, dir, "commit", "-q", "-m", "other")
	runGit(t, dir, "checkout", "-q", "-")
	// Git removed the files when it went back; they are now in the way.
	for _, f := range []string{"gone.txt", "deep/x", "ignored.log"} {
		put(t, filepath.Join(dir, f), "mine "+f)
	}
	return dir, parent
}

var untrackedLines = []string{
	"git checkout -q -f other",
	"git reset -q --hard other",
	"git switch -q -f other",
	"git switch -q --discard-changes other",
	"git checkout -q other -- .",
	"git checkout -q other -- gone.txt",
	"git restore -q --source=other .",
	"git restore -q --source other --worktree .",
	"git restore -q -s other deep",
	"git checkout -q -f other~0",
	"git reset -q --hard refs/heads/other",
	"git checkout -q -f $(git rev-parse other)",
	// A forced branch creation writes the start point's files like a forced switch.
	"git checkout -q -f -b nb other",
	"git switch -q -f -c nb other",
	"git checkout -q -fb nb other",
	"git checkout -q -f -B nb other",
	"git switch -q -f -C nb other",
	"git switch -q --force --create nb other",
	"git switch -q -f --create=nb other",
	"git checkout -q -f -bnb other",
}

// untrackedRow runs the loop on line over the repository setup builds, in each
// analysis mode, undoes the last journal entry, and requires the folder to be as it
// was unless the person was told undo will not bring it back.
func untrackedRow(t *testing.T, line string, setup func(t *testing.T) (dir, parent string)) {
	t.Helper()
	for _, mode := range []string{"strict", "capture"} {
		t.Run(mode+"/"+line, func(t *testing.T) {
			_, parent := setup(t)
			t.Setenv("SYNAPSE_ANALYSIS", mode)
			before := takeTree(t, parent)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { asked = true; return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				return
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
			}
			var lost []string
			for _, p := range treesnap.Diff(before, takeTree(t, parent)) {
				if !strings.Contains(p, "work/.git/") && !strings.HasSuffix(p, "work/.git") {
					lost = append(lost, p)
				}
			}
			if len(lost) != 0 {
				t.Errorf("asked=%v, not warned, and after undo the folder differs: %q\n%s", asked, lost, errOut.String())
			}
		})
	}
}

func TestUntrackedFileInTheWayIsSavedOrAskedAbout(t *testing.T) {
	for _, line := range untrackedLines {
		untrackedRow(t, line, untrackedInTheWay)
	}
}

// A branch named like a file or a folder is still the branch. The check took any
// first operand that exists as a path, so a branch "docs" beside docs/ ran with no
// copy of what it overwrote. Nor is the branch name then a path: read as one, a
// forced switch saved only what lay under it and lost the edit to "kept".
func TestBranchNamedLikeAFileOrFolderIsStillTheCommit(t *testing.T) {
	lines := []string{
		"git checkout -q -f other",
		"git checkout -q -f other --",
		"git checkout -q other -- .",
		"git checkout -q other -- gone.txt",
		"git checkout -q other -- deep",
		"git switch -q -f other",
		"git switch -q -f other --",
	}
	for _, mk := range []func(dir string){
		func(dir string) { put(t, filepath.Join(dir, "other", "f"), "n") }, // a folder named other
		func(dir string) { put(t, filepath.Join(dir, "other"), "n") },      // a file named other
	} {
		for _, line := range lines {
			untrackedRow(t, line, func(t *testing.T) (string, string) {
				dir, parent := untrackedInTheWay(t)
				put(t, filepath.Join(dir, "kept"), "not committed")
				mk(dir)
				return dir, parent
			})
		}
	}
}

// An untracked file where the commit has a folder: git replaces it with the folder.
// Undo removes what was made under the folder, and then puts the file back.
func TestFileWhereTheCommitHasAFolderIsPutBack(t *testing.T) {
	for _, line := range []string{
		"git checkout -q -f other",
		"git switch -q -f other",
		"git checkout -q other -- .",
		"git checkout -q other -- deep",
		"git restore -q -s other .",
		"git restore -q -s other deep",
		"git checkout -q -f --detach other",
		"git restore -q -SW -s other .",
	} {
		untrackedRow(t, line, func(t *testing.T) (string, string) {
			dir, parent := untrackedInTheWay(t)
			// the fixture's folder deep/ is gone, and a file stands in its place
			if err := os.RemoveAll(filepath.Join(dir, "deep")); err != nil {
				t.Fatal(err)
			}
			put(t, filepath.Join(dir, "deep"), "precious")
			return dir, parent
		})
	}
}

// The same with folders two and three deep in the commit: git makes each folder
// on the way, and undo must take all of them away before the file or link can go
// back (#533). "git reset --hard" restored it before #392 and must still.
func TestFileWhereTheCommitHasNestedFoldersIsPutBack(t *testing.T) {
	tracked := map[string][]string{
		"one branch":   {"deep/a/b"},
		"two deep":     {"deep/a/b/c"},
		"mixed depths": {"deep/a/b", "deep/a/c", "deep/x", "deep/y/z"},
	}
	inTheWay := map[string]func(t *testing.T, dir string){
		"file": func(t *testing.T, dir string) { put(t, filepath.Join(dir, "deep"), "precious") },
		"link": func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, "keep.txt"), "kept")
			if err := os.Symlink("keep.txt", filepath.Join(dir, "deep")); err != nil {
				t.Fatal(err)
			}
		},
		"tracked file, changed": func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, "deep"), "committed")
			runGit(t, dir, "add", "deep")
			runGit(t, dir, "commit", "-q", "-m", "deep")
			put(t, filepath.Join(dir, "deep"), "precious")
		},
		"link to a folder": func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, "t", "own"), "kept")
			if err := os.Symlink("t", filepath.Join(dir, "deep")); err != nil {
				t.Fatal(err)
			}
		},
	}
	for shape, files := range tracked {
		for kind, mk := range inTheWay {
			t.Run(shape+"/"+kind, func(t *testing.T) {
				for _, line := range []string{
					"git reset -q --hard other",
					"git checkout -q -f other",
					"git switch -q -f other",
					"git checkout -q other -- .",
					"git checkout -q other -- deep",
					"git restore -q -s other deep",
					"git restore -q -SW -s other .",
				} {
					untrackedRow(t, line, func(t *testing.T) (string, string) {
						dir, parent := cleanRepo(t)
						runGit(t, dir, "checkout", "-q", "-b", "other")
						for _, f := range files {
							put(t, filepath.Join(dir, f), "from other "+f)
							runGit(t, dir, "add", f)
						}
						runGit(t, dir, "commit", "-q", "-m", "other")
						runGit(t, dir, "checkout", "-q", "-")
						if err := os.RemoveAll(filepath.Join(dir, "deep")); err != nil {
							t.Fatal(err)
						}
						mk(t, dir)
						return dir, parent
					})
				}
			})
		}
	}
}

// An untracked link to a folder that already holds what the commit has under the
// link's name: every path reads as there, through the link, and git replaces the
// link with a folder. The link was not saved, and undo said nothing. It asks (#533).
func TestLinkWhereTheCommitHasAFolderIsPutBackOrSaidNotToBe(t *testing.T) {
	both := []string{"a/b", "x"}
	shapes := map[string]struct{ committed, inTarget []string }{
		"all there":    {both, []string{"a/b"}},
		"one missing":  {both, both},
		"one deep":     {both, []string{"x"}},
		"folders only": {[]string{"a/b"}, []string{"a/b"}}, // no file directly under the link
	}
	for shape, sh := range shapes {
		t.Run(shape, func(t *testing.T) {
			for _, line := range []string{
				"git reset -q --hard other",
				"git checkout -q -f other",
				"git switch -q -f other",
				"git checkout -q other -- .",
				"git checkout -q other -- deep",
				"git restore -q -s other deep",
				"git restore -q -SW -s other .",
			} {
				untrackedRow(t, line, func(t *testing.T) (string, string) {
					dir, parent := cleanRepo(t)
					top := "deep"
					if shape == "one deep" {
						top = "deep/in" // the link is a level below the top
					}
					runGit(t, dir, "checkout", "-q", "-b", "other")
					for _, f := range sh.committed {
						put(t, filepath.Join(dir, top, f), "from other "+f)
						runGit(t, dir, "add", filepath.Join(top, f))
					}
					runGit(t, dir, "commit", "-q", "-m", "other")
					runGit(t, dir, "checkout", "-q", "-")
					if err := os.RemoveAll(filepath.Join(dir, "deep")); err != nil {
						t.Fatal(err)
					}
					for _, f := range sh.inTarget {
						put(t, filepath.Join(dir, "t", f), "mine "+f)
					}
					if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, top)), 0o755); err != nil {
						t.Fatal(err)
					}
					target, err := filepath.Rel(filepath.Dir(filepath.Join(dir, top)), filepath.Join(dir, "t"))
					if err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(target, filepath.Join(dir, top)); err != nil {
						t.Fatal(err)
					}
					return dir, parent
				})
			}
		})
	}
}

// #467: git checkout and git switch without a force still overwrite an ignored
// file that the other branch tracks. Git refuses only for an untracked file that
// is not ignored. The fixture is #392's with the files git would refuse over
// taken away, so each line runs, and only ignored.log is in its way.
func ignoredInTheWay(t *testing.T) (dir, parent string) {
	t.Helper()
	dir, parent = untrackedInTheWay(t)
	for _, f := range []string{"gone.txt", "deep"} {
		if err := os.RemoveAll(filepath.Join(dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	return dir, parent
}

// ignoredRow runs the loop on line over ignoredInTheWay in each analysis mode and
// undoes the last journal entry. Moving between branches is not undone by undo, so
// the whole folder is not compared; the ignored file the other branch overwrites
// must hold what it held, unless the person was told undo will not bring it back.
func ignoredRow(t *testing.T, line string) {
	t.Helper()
	ignoredRowOn(t, line, ignoredInTheWay)
}

// ignoredRowOn is ignoredRow over another repository.
func ignoredRowOn(t *testing.T, line string, setup func(t *testing.T) (dir, parent string)) {
	t.Helper()
	for _, mode := range []string{"strict", "capture"} {
		t.Run(mode+"/"+line, func(t *testing.T) {
			dir, _ := setup(t)
			t.Setenv("SYNAPSE_ANALYSIS", mode)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { asked = true; return true }, &out, &errOut, journal)
			if strings.Contains(errOut.String(), "undo will NOT") {
				return
			}
			if got, err := os.ReadFile(filepath.Join(dir, "ignored.log")); err != nil || string(got) != "from other ignored.log" {
				t.Fatalf("the line did not overwrite ignored.log as the test needs: %q %v\n%s", got, err, errOut.String())
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
			}
			got, err := os.ReadFile(filepath.Join(dir, "ignored.log"))
			if err != nil || string(got) != "mine ignored.log" {
				t.Errorf("asked=%v, not warned, and after undo ignored.log is %q (%v)\n%s", asked, got, err, errOut.String())
			}
		})
	}
}

func TestIgnoredFileInTheWayOfAnUnforcedSwitchIsSavedOrAskedAbout(t *testing.T) {
	for _, line := range []string{
		"git checkout -q other",
		"git switch -q other",
		"git switch -q -c nb other",
		"git checkout -q -b nb other",
		"git switch -q --detach other",
		"git checkout -q --detach other",
		"git checkout -q other~0",
		"git checkout -q $(git rev-parse other)",
		"git switch -q --create nb other",
		"git checkout -q -B nb other",
		"git switch -q --cre=nb other",
		// #548: the create option after the start point.
		"git switch -q -m other -c nb",
		"git checkout -q -m other -b nb",
	} {
		ignoredRow(t, line)
	}
}

// A branch that exists only on a remote is made and switched to by the same two
// lines, and writes over an ignored file just as a local one does.
func TestIgnoredFileInTheWayOfABranchMadeFromARemoteIsSavedOrAskedAbout(t *testing.T) {
	remoteOnly := func(t *testing.T) (string, string) {
		dir, parent := ignoredInTheWay(t)
		up := filepath.Join(parent, "up.git")
		runGit(t, parent, "clone", "-q", "--bare", dir, up)
		runGit(t, dir, "remote", "add", "origin", up)
		runGit(t, dir, "fetch", "-q", "origin")
		runGit(t, dir, "update-ref", "refs/remotes/origin/far/dev", "refs/remotes/origin/other")
		return dir, parent
	}
	for _, line := range []string{
		"git checkout -q far/dev",
		"git switch -q far/dev",
		"git checkout -q -m far/dev",
	} {
		ignoredRowOn(t, line, remoteOnly)
	}
}

// A folder that git ignores only in part is in the way too: git removes the whole
// folder to put a file of its name there, and the ignored folder inside goes with
// it. dev tracks a file d where this branch tracks d/a.
func TestIgnoredFolderInsideAFolderWhereTheCommitHasAFile(t *testing.T) {
	for _, inside := range []string{"d/build/data", "d/s/build/data"} {
		for _, mode := range []string{"strict", "capture"} {
			for _, line := range []string{"git checkout -q dev", "git switch -q dev", "git switch -q -c nb dev"} {
				t.Run(mode+"/"+inside+"/"+line, func(t *testing.T) {
					dir, _ := cleanRepo(t)
					put(t, filepath.Join(dir, ".git", "info", "exclude"), "build/\n")
					put(t, filepath.Join(dir, "d", "a"), "tracked")
					runGit(t, dir, "add", "d/a")
					runGit(t, dir, "commit", "-q", "-m", "a folder")
					runGit(t, dir, "checkout", "-q", "-b", "dev")
					runGit(t, dir, "rm", "-q", "-r", "d")
					put(t, filepath.Join(dir, "d"), "a file")
					runGit(t, dir, "add", "d")
					runGit(t, dir, "commit", "-q", "-m", "a file")
					runGit(t, dir, "checkout", "-q", "-")
					data := filepath.Join(dir, filepath.FromSlash(inside))
					put(t, data, "mine")
					t.Setenv("SYNAPSE_ANALYSIS", mode)
					journal := filepath.Join(t.TempDir(), "undo.log")
					server := scriptedOllamaServer(t, []string{line, "DONE"})
					defer server.Close()
					var out, errOut bytes.Buffer
					asked := false
					runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { asked = true; return true }, &out, &errOut, journal)
					if asked && strings.Contains(errOut.String(), "undo will NOT") {
						return
					}
					entry, ok, err := undo.PeekLastJournal(journal)
					if err != nil {
						t.Fatal(err)
					}
					if ok {
						if errs := undo.Apply(entry); len(errs) != 0 {
							t.Errorf("undo errors: %v", errs)
						}
					}
					if got, err := os.ReadFile(data); err != nil || string(got) != "mine" {
						t.Errorf("asked=%v, not warned, and after undo %s is %q (%v)\n%s", asked, inside, got, err, errOut.String())
					}
				})
			}
		}
	}
}

// A rename pair hides one of its two names: git diff --name-only prints only the
// new name. When a staged file has the content the other commit holds under the
// path of an untracked file, git pairs the two, the untracked name is never
// listed, and the commit overwrote it with no copy. The preview turns rename
// detection off, whatever diff.renames says.
const renameBody = "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\n"

func renamePairedWithOther(t *testing.T) (dir, parent string) {
	t.Helper()
	dir, parent = cleanRepo(t)
	runGit(t, dir, "checkout", "-q", "-b", "other")
	put(t, filepath.Join(dir, "gone.txt"), renameBody)
	runGit(t, dir, "add", "gone.txt")
	runGit(t, dir, "commit", "-q", "-m", "other")
	runGit(t, dir, "checkout", "-q", "-")
	put(t, filepath.Join(dir, "renamed.txt"), renameBody)
	runGit(t, dir, "add", "renamed.txt")
	put(t, filepath.Join(dir, "gone.txt"), "mine gone.txt")
	return dir, parent
}

func renamePairedWithHead(t *testing.T) (dir, parent string) {
	t.Helper()
	dir, parent = cleanRepo(t)
	put(t, filepath.Join(dir, "gone.txt"), renameBody)
	runGit(t, dir, "add", "gone.txt")
	runGit(t, dir, "commit", "-q", "-m", "gone")
	runGit(t, dir, "mv", "gone.txt", "old.txt")
	put(t, filepath.Join(dir, "gone.txt"), "mine gone.txt")
	return dir, parent
}

func TestRenamePairDoesNotHideTheFileTheCommitWrites(t *testing.T) {
	for _, line := range []string{
		"git checkout -q other -- .",
		"git checkout -q other .",
		"git restore -q --source=other .",
	} {
		untrackedRow(t, line, renamePairedWithOther)
	}
	for _, line := range []string{
		"git checkout -q HEAD -- .",
		"git restore -q --source=HEAD .",
		"git reset -q --hard",
		"git checkout -q -f",
	} {
		untrackedRow(t, line, renamePairedWithHead)
	}
}

// A start point written A...B names the merge base's side, and rev-parse prints
// two lines for it while exiting non-zero. Any output was read as "it resolves",
// so the check was skipped. One name is one line.
func threeDotRepo(t *testing.T) (dir, parent string) {
	t.Helper()
	dir, parent = cleanRepo(t)
	runGit(t, dir, "branch", "work")
	runGit(t, dir, "checkout", "-q", "-b", "other")
	put(t, filepath.Join(dir, "gone.txt"), "from other gone.txt")
	runGit(t, dir, "add", "gone.txt")
	runGit(t, dir, "commit", "-q", "-m", "other")
	runGit(t, dir, "checkout", "-q", "-b", "top")
	put(t, filepath.Join(dir, "top.txt"), "top")
	runGit(t, dir, "add", "top.txt")
	runGit(t, dir, "commit", "-q", "-m", "top")
	runGit(t, dir, "checkout", "-q", "work")
	put(t, filepath.Join(dir, "gone.txt"), "mine gone.txt")
	return dir, parent
}

func TestThreeDotStartPointIsStillChecked(t *testing.T) {
	for _, line := range []string{
		"git checkout -q -f other...top",
		"git checkout -q --force other...top",
		"git switch -q -f --detach other...top",
		"git checkout -q other...top -- .",
		"git checkout -q other...top gone.txt",
		"git restore -q --source=other...top .",
		"git restore -q -s other...top -- gone.txt",
	} {
		untrackedRow(t, line, threeDotRepo)
	}
}

// A forced branch creation from a three-dot start point writes the merge base's
// files over what is in the way, like one from a plain name.
func TestForcedCreationFromAThreeDotStartPointIsStillChecked(t *testing.T) {
	withTop := func(t *testing.T) (dir, parent string) {
		dir, parent = untrackedInTheWay(t)
		runGit(t, dir, "branch", "top", "other")
		return dir, parent
	}
	for _, line := range []string{
		"git checkout -q -f -b nb other...top",
		"git switch -q -f -c nb other...top",
		"git checkout -q -f -B nb top...other",
		"git switch -q -f -C nb other...other",
	} {
		untrackedRow(t, line, withTop)
	}
}

// An unforced line overwrites an ignored file that is in the way, and the files of
// a merge base written A...B are not read, so it asks there too (#470). Nothing
// untracked is left to make git refuse.
func TestUnforcedThreeDotStartPointAsks(t *testing.T) {
	ignoredInTheWay := func(t *testing.T) (dir, parent string) {
		dir, parent = untrackedInTheWay(t)
		runGit(t, dir, "branch", "top", "other")
		for _, p := range []string{"gone.txt", "deep"} {
			if err := os.RemoveAll(filepath.Join(dir, p)); err != nil {
				t.Fatal(err)
			}
		}
		return dir, parent
	}
	for _, line := range []string{
		"git checkout -q other...top",
		"git checkout -q other...other",
		"git switch -q --detach other...top",
		"git checkout -q -b nb other...top",
		"git switch -q -c nb other...top",
	} {
		untrackedRow(t, line, ignoredInTheWay)
	}
}

// git restore takes the source named last, whichever way each one is written, so
// that is the commit whose files are read (#470).
func TestLastRestoreSourceWins(t *testing.T) {
	for _, line := range []string{
		"git restore -q -s HEAD --source=other .",
		"git restore -q --source=HEAD -s other .",
		"git restore -q --source HEAD -Wsother .",
		"git restore -q -sHEAD --source other .",
		"git restore -q -s other --source=other .",
	} {
		untrackedRow(t, line, untrackedInTheWay)
	}
}
