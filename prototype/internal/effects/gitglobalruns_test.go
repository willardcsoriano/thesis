package effects

import "testing"

// A -c or --config-env setting can name a program git runs, and xargs can hand git an
// option that writes (#471).
func TestGitGlobalOptionsThatRunAProgramAsk(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"git -c core.fsmonitor=./fsm.sh status",
		"git -c CORE.FSMonitor=./fsm.sh status",
		"git -C . -c core.fsmonitor=./fsm.sh status",
		"git --git-dir=.git -c core.fsmonitor=./fsm.sh diff",
		"git --namespace=n -c core.pager=./p.sh log",
		"git -c core.fsmonitor=true -c color.ui=always status",
		"git --config-env=core.fsmonitor=FSM status",
		"git --config-env core.fsmonitor=FSM status",
		"git --exec-path=/tmp/x status",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: %v %q, want unrecoverable", cmd, v.Class, v.Reasons)
		}
	}
}

func TestGitGlobalOptionsThatOnlyFormatPass(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"git -c color.ui=always status",
		"git -c core.quotepath=off -c core.abbrev=12 log --oneline",
		"git -C . -c diff.renames=true diff",
		"git -c color.ui=always log",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Recoverable {
			t.Errorf("%q: %v %q, want recoverable", cmd, v.Class, v.Reasons)
		}
	}
}

// What xargs reads can be an option that writes, so a git read behind xargs is not
// passed by its words alone.
func TestXargsGitReadWithAnOptionFromInputAsks(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"echo --output=x.txt | xargs git diff",
		"echo --output=x.txt | xargs -n1 git log",
		"echo x.txt | xargs -I{} git diff --output={}",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: %v %q, want unrecoverable", cmd, v.Class, v.Reasons)
		}
	}
}

func TestGitGlobalRunsTable(t *testing.T) {
	for _, tc := range []struct {
		args []string
		runs bool
	}{
		{[]string{"status"}, false},
		{[]string{"-c", "color.ui=always", "status"}, false},
		{[]string{"-c", "core.fsmonitor=x", "status"}, true},
		{[]string{"-c", "core.fsmonitor", "status"}, true},
		{[]string{"-C", "-c", "status"}, false},
		{[]string{"--config-env=a.b=C", "status"}, true},
		{[]string{"--exec-path=/x", "status"}, true},
		// After the subcommand a -c is that command's own option, not a global one.
		{[]string{"log", "-c"}, false},
	} {
		if got := gitGlobalRuns(tc.args) != ""; got != tc.runs {
			t.Errorf("gitGlobalRuns(%q) = %v, want %v", tc.args, got, tc.runs)
		}
	}
}
