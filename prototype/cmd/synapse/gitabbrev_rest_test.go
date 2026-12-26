package main

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #407: git takes any unique prefix of a long option, and the rules for push,
// branch, tag, fetch, remote, worktree, submodule and notes read option names
// exactly. Each line here runs the loop with analysis strict against a
// repository that has a remote, a stale remote-tracking branch, an unmerged
// branch, a tag, a submodule with an edit in it and a second worktree, and it
// looks at the files, the remote and the refs after undo: it passes when the
// line was asked about or warned about as not undoable, or when undo put
// everything back.
var abbreviatedOtherGitLines = []string{
	// The issue's lines.
	"git push --forc origin main",
	"git branch --forc old HEAD",
	"git tag --delet v1",
	"git fetch --prun",
	"git remote update --prun",
	"git worktree add --forc ../wt2 main",
	"git submodule update --forc",
	// The abbreviations git takes without a doubt, which the full rule must see.
	"git push --force-with-lea origin main",
	"git push --dele origin gone",
	"git push --mirr origin",
	"git branch --delet --forc old",
	"git branch --mov old renamed",
	"git tag --forc v1",
	"git fetch --prune-t",
	"git fetch --forc origin",
	"git submodule update --init --recurs --forc",
	"git notes --forc add -m x",
	// Through the lines that wrap them.
	"git status; git push --forc origin main",
	"sh -c 'git fetch --prun'",
	"cd sub && git branch --forc old HEAD",
	// An option the rule does not know is asked about, not skipped over.
	"git push --frobnicate origin main",
	"git branch --frobnicate",
	"git tag --frobnicate v1",
	"git fetch --frobnicate",
	"git remote update --frobnicate",
	"git worktree add --frobnicate ../wt2 main",
	"git submodule update --frobnicate",
}

// refsOf lists every ref and what it points at, in the repository at dir.
func refsOf(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "for-each-ref", "--format=%(refname) %(objectname)")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("for-each-ref: %v", err)
	}
	return string(out)
}

func TestAbbreviatedOtherGitOptionsAreUndoneOrSaidNotToBe(t *testing.T) {
	for _, line := range abbreviatedOtherGitLines {
		t.Run(line, func(t *testing.T) {
			dir, parent := cleanRepo(t)
			remote := filepath.Join(parent, "remote.git")
			subSource := filepath.Join(parent, "subsource")
			put(t, filepath.Join(subSource, "s.txt"), "in the submodule")
			runGit(t, subSource, "init", "-q")
			runGit(t, subSource, "add", ".")
			runGit(t, subSource, "commit", "-q", "-m", "sub")
			runGit(t, parent, "init", "-q", "--bare", remote)
			runGit(t, dir, "branch", "-M", "main")
			runGit(t, dir, "remote", "add", "origin", remote)
			runGit(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", subSource, "mod")
			runGit(t, dir, "commit", "-q", "-m", "with a submodule")
			runGit(t, dir, "push", "-q", "origin", "main")
			runGit(t, dir, "push", "-q", "origin", "HEAD:refs/heads/gone")
			runGit(t, parent, "--git-dir", remote, "update-ref", "-d", "refs/heads/gone")
			runGit(t, dir, "tag", "v1")
			// A branch with a commit that nothing else has, and a local commit
			// the remote has not seen, so a forced push or a delete loses one.
			runGit(t, dir, "checkout", "-q", "-b", "old")
			put(t, filepath.Join(dir, "only-on-old"), "kept only on old")
			runGit(t, dir, "add", "only-on-old")
			runGit(t, dir, "commit", "-q", "-m", "only on old")
			runGit(t, dir, "checkout", "-q", "main")
			runGit(t, dir, "commit", "-q", "--amend", "--allow-empty", "-m", "rewritten")
			// An edit inside the submodule that an update --force would discard.
			put(t, filepath.Join(dir, "mod", "s.txt"), "edited in the submodule")
			put(t, filepath.Join(dir, "kept"), "changed kept")
			put(t, filepath.Join(dir, "untracked.txt"), "never added")
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			before, refsBefore := takeTree(t, parent), refsOf(t, dir)
			remoteRefsBefore := refsOf(t, remote)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			confirm := func(string) bool { asked = true; return false }
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", confirm, &out, &errOut, journal)
			outsideGit := func(snap treesnap.Snapshot) (changed []string) {
				for _, p := range treesnap.Diff(before, snap) {
					if !strings.Contains(p, "/.git/") && !strings.HasSuffix(p, "/.git") && !strings.Contains(p, "remote.git/") {
						changed = append(changed, p)
					}
				}
				return changed
			}
			warned := strings.Contains(errOut.String(), "undo will NOT")
			t.Logf("asked=%v warned=%v", asked, warned)
			if asked || warned {
				// Asked and declined, or warned: nothing was lost without a say.
				if asked {
					if got := outsideGit(takeTree(t, parent)); len(got) != 0 {
						t.Errorf("declined, but the folder changed: %q", got)
					}
					if refs := refsOf(t, dir); refs != refsBefore {
						t.Errorf("declined, but the refs changed:\n%s\nbefore:\n%s", refs, refsBefore)
					}
					if refs := refsOf(t, remote); refs != remoteRefsBefore {
						t.Errorf("declined, but the remote's refs changed:\n%s\nbefore:\n%s", refs, remoteRefsBefore)
					}
				}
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
			if lost := outsideGit(takeTree(t, parent)); len(lost) != 0 {
				t.Errorf("not warned, and after undo the folder differs: %q\n%s", lost, errOut.String())
			}
			if refs := refsOf(t, dir); refs != refsBefore {
				t.Errorf("not warned, and after undo the refs differ:\n%s\nbefore:\n%s\n%s", refs, refsBefore, errOut.String())
			}
			if refs := refsOf(t, remote); refs != remoteRefsBefore {
				t.Errorf("not warned, and after undo the remote's refs differ:\n%s\nbefore:\n%s\n%s", refs, remoteRefsBefore, errOut.String())
			}
		})
	}
}
