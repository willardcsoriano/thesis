package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #419: git takes the first argument as the stash subcommand only when it does
// not begin with a dash. A leading option makes the call a push, and -m takes the
// next word as the message, so a message named like a subcommand is still a push.
func TestStashMessageNamedLikeASubcommandIsAPush(t *testing.T) {
	wd := fixture(t)
	for _, c := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"}} {
		if out, err := execIn(wd, "git", c...); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	os.WriteFile(filepath.Join(wd, "loose.txt"), []byte("untracked\n"), 0o644)
	for _, line := range []string{
		"git stash -m list --include-untracked",
		"git stash -m show -u",
		"git stash -m pop --all",
		"git stash -m drop --include-untracked",
		"git stash -m push -u",
		"git stash --message list -u",
		"git stash --message=list -u",
		"git stash -um list",
		"git stash -u -m list",
		"git stash -q -u",
		"git stash --include-untracked list", // git refuses this; asking is the safe side
		"git -C . stash -m list --include-untracked",
	} {
		if v := analyze(t, wd, line, true).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: class %v, want Unrecoverable", line, v.Class)
		}
	}
}

// A message named like a subcommand is a push that saves the tracked changes, so it
// has the inverse a push has, and is never taken as a read.
func TestStashMessageIsNotAReadOnlyForm(t *testing.T) {
	wd := fixture(t)
	for _, c := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"}} {
		if out, err := execIn(wd, "git", c...); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	os.WriteFile(filepath.Join(wd, "a.txt"), []byte("dirty\n"), 0o644)
	for _, line := range []string{"git stash -m list", "git stash -m show", "git stash -q", "git stash --message=pop"} {
		if readOnlyForm("git", strings.Fields(line)[1:], true) {
			t.Errorf("%q read as read-only", line)
		}
		if got := inverses(analyze(t, wd, line, true)); len(got) != 1 || !strings.HasSuffix(got[0], "stash drop") {
			t.Errorf("%q: inverses %v, want the stash drop of a push", line, got)
		}
	}
}

// The real subcommands keep the meaning they had.
func TestStashSubcommandsStillRead(t *testing.T) {
	wd := fixture(t)
	for _, line := range []string{"git stash list", "git stash show", "git stash show -p", "git stash list --oneline"} {
		if v := analyze(t, wd, line, true).Verdict(); v.Class != Recoverable {
			t.Errorf("%q: class %v, want read-only", line, v.Class)
		}
	}
	for _, line := range []string{"git stash drop", "git stash clear", "git stash push -m list --include-untracked", "git stash push --include-untracked", "git stash save -u"} {
		if v := analyze(t, wd, line, true).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: class %v, want Unrecoverable", line, v.Class)
		}
	}
}
