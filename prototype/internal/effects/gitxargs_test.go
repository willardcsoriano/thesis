package effects

import "testing"

// #389: under xargs the git subcommand arrives on stdin, so the words on the
// line alone name none, and a git call with no subcommand reads as read-only.
// Unresolved, it must ask; resolved, the subcommand that arrives is judged.
func TestGitSubcommandFromXargsAsksWhenUnresolved(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"echo reset -q --hard | xargs git",
		"echo stash | xargs git",
		"echo checkout -q -f | xargs git",
		"echo reset -q --hard | xargs git -C .",
		"echo reset -q --hard | xargs -n 1 git",
		"cat subcommands | xargs git",
		"echo . reset -q --hard | xargs git -C",
		"echo user.name=x stash | xargs git -c",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: %v %q, want unrecoverable", cmd, v.Class, v.Reasons)
		}
		if bad, _ := FailClosed(cmd); !bad {
			t.Errorf("%q: fail-closed check lets it through", cmd)
		}
	}
}

func TestGitSubcommandFromXargsIsJudgedWhenResolved(t *testing.T) {
	wd := fixture(t)
	for cmd, want := range map[string]Class{
		"echo status | xargs git":        Recoverable,
		"echo log --oneline | xargs git": Recoverable,
		// A reset --hard or stash that arrives through a pipe is on a line the
		// preview of what it overwrites cannot be trusted for (#393, #420), so it
		// asks, resolved or not.
		"echo reset -q --hard | xargs git": Unrecoverable,
		"echo -q --hard | xargs git reset": Unrecoverable,
		"echo stash | xargs git":           Unrecoverable,
		"echo clean -fdq | xargs git":      Unrecoverable,
	} {
		v := analyze(t, wd, cmd, true).Verdict()
		if v.Class != want {
			t.Errorf("%q: %v %q, want %v", cmd, v.Class, v.Reasons, want)
		}
	}
}

// Nothing is added to a git call whose subcommand is on the line or that has no
// operands added to it.
func TestGitReadsStayReadOnlyUnderXargs(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"echo x | xargs git status",
		"echo x | xargs git log -n1",
		"echo x | xargs -I{} git log {}",
		"git",
		"git --version",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Recoverable {
			t.Errorf("%q: %v %q, want recoverable", cmd, v.Class, v.Reasons)
		}
	}
}
