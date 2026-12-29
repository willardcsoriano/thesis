package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// #618: a command with a redirect that cannot be opened is not the whole line when it
// is all of the text a wrapper runs. The loop warns about every such wrapper for its
// own reasons, so only the analysis shows whether this rule asks.
func TestUnopenedRedirectInsideAWrapperAsks(t *testing.T) {
	for _, row := range []struct {
		line string
		asks bool
	}{
		// What a wrapper makes out of a folder is in doubt already, so a file is the
		// source that shows this rule.
		{"sh -c 'mv a x < nope'; mv b x; mv s x", true},
		{"eval 'mv a x < nope'; mv b x; mv s x", true},
		{"bash -c 'touch x > nope/f' && mv b x && mv s x", true},
		{"sh -c 'mv a x; echo y > nope/log'; mv b x; mv s x", true},
		{"mv a x < nope", false},
		{"mv a x; echo y > nope/log", false},
	} {
		for _, policy := range []string{"strict", "capture"} {
			t.Run(policy+"/"+row.line, func(t *testing.T) {
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				wd := t.TempDir()
				for _, f := range []string{"a", "b", "s"} {
					p := filepath.Join(wd, f)
					if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, []byte("MINE\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				v := analyze(t, wd, row.line, false).Verdict()
				asked := v.Class != Recoverable && v.Class != RecoverableWithCapture
				if asked != row.asks {
					t.Errorf("asked = %v, want %v: %+v", asked, row.asks, v)
				}
			})
		}
	}
}

// A folder or file the line removes and then makes again is there when a later
// redirect opens it. The line asks for making the name again, and its plan must still
// stand: a question that dropped the plan would take undo with it.
func TestRedirectIntoAFolderMadeAgainKeepsThePlan(t *testing.T) {
	wd := t.TempDir()
	for _, f := range []string{"d/keep", "s", "a"} {
		p := filepath.Join(wd, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("MINE\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, line := range []string{
		"rm -r d; mkdir d; sort s > d/out; mv a d",
		"rm -r d; mkdir d; sort < s > d/out; mv a d",
		"rm s; sort a > s; sort < s > t; mv a d",
	} {
		an := analyze(t, wd, line, false)
		if !an.PlanStands() {
			t.Errorf("%s: the plan does not stand: %+v", line, an.Issues)
		}
	}
}
