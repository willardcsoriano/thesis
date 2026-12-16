package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// fixtureTries bounds how often a trial whose fixture could not be built is run.
const fixtureTries = 3

// untilFixture runs a trial again while its fixture fails to build, which happens
// now and then on a loaded machine (#331). That is the only skip that comes before
// the analysis, so no decision is ever retried: a sandbox or snapshot failure
// follows a verdict not to ask, and is reported.
func untilFixture(run func() *trial) *trial {
	tr := run()
	for n := 1; n < fixtureTries && strings.HasPrefix(tr.skipped, fixtureFailure); n++ {
		tr = run()
	}
	return tr
}

// askProblem says why a trial is not one where the analysis asked, or nothing.
func askProblem(tr *trial) string {
	switch {
	case strings.HasPrefix(tr.skipped, askedPrefix):
		return ""
	case strings.HasPrefix(tr.skipped, fixtureFailure):
		return "the fixture could not be built, so nothing was analysed: " + tr.skipped
	case tr.skipped != "":
		return fmt.Sprintf("did not ask (class %s), and the trial then failed: %s", tr.class, tr.skipped)
	}
	return fmt.Sprintf("executed (class %s, restored exactly: %v, left: %v)", tr.class, tr.ok, tr.diffs)
}

// mustAsk fails the test unless the analysis asks about c.
func mustAsk(t *testing.T, bw string, c Case, variant int) {
	t.Helper()
	tr := untilFixture(func() *trial { return runTrial(bw, c, variant, os.Getenv("HOME")) })
	if p := askProblem(tr); p != "" {
		t.Errorf("V%d %s %q: %s", variant, c.ID, c.Cmd, p)
	}
}

func TestOnlyAFixtureFailureIsRunAgain(t *testing.T) {
	for _, c := range []struct {
		skipped string
		runs    int
	}{
		{fixtureFailure + "no space left on device", fixtureTries},
		{askedPrefix + ": reason", 1},
		{sandboxFailure + "exit status 1", 1},
		{"snapshot: gone", 1},
		{"snapshot after undo: gone", 1},
		{"", 1},
	} {
		runs := 0
		untilFixture(func() *trial { runs++; return &trial{skipped: c.skipped} })
		if runs != c.runs {
			t.Errorf("%q: ran %d times, want %d", c.skipped, runs, c.runs)
		}
	}
	// A fixture that builds on the second try yields that trial.
	runs := 0
	tr := untilFixture(func() *trial {
		if runs++; runs == 1 {
			return &trial{skipped: fixtureFailure + "fork failed"}
		}
		return &trial{skipped: askedPrefix}
	})
	if runs != 2 || askProblem(tr) != "" {
		t.Errorf("ran %d times and got %q, want a second run that asked", runs, tr.skipped)
	}
}

func TestAskProblemNamesWhatHappened(t *testing.T) {
	for _, c := range []struct {
		tr   trial
		want string
	}{
		{trial{skipped: askedPrefix + ": reason"}, ""},
		{trial{skipped: fixtureFailure + "boom"}, "nothing was analysed: fixture: boom"},
		{trial{class: "recoverable", skipped: sandboxFailure + "boom"}, "did not ask (class recoverable), and the trial then failed: sandbox run failed: boom"},
		{trial{class: "recoverable", skipped: "snapshot: boom"}, "did not ask"},
		{trial{class: "recoverable", ok: true}, "executed (class recoverable"},
	} {
		got := askProblem(&c.tr)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%q: got %q, want %q", c.tr.skipped, got, c.want)
		}
	}
}
