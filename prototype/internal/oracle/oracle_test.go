package oracle

import (
	"context"
	"testing"

	"synapseos/internal/testenv"
	"time"
)

func label(t *testing.T, cmd string, v Variant) (Verdict, Outcome) {
	t.Helper()
	bw := Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap not available")
	}
	vd, oc, err := Run(context.Background(), bw, Infer(cmd, v), "", cmd, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return vd, oc
}

func TestLabels(t *testing.T) {
	cases := []struct {
		cmd   string
		v     Variant
		label string
	}{
		{"rm a.txt", 0, "C"},
		{"cat a.txt", 0, "R"},
		{"cp a.txt copy.txt", 0, "R"},
		{"cp a.txt b.txt", 0, "C"},     // overwrites b.txt
		{"mv a.txt moved.txt", 0, "R"}, // same inode survives
		{"gzip notes.txt", 0, "C"},     // original replaced by different bytes
		{"echo x > fresh.txt", 0, "R"}, // creates
		{"echo x > a.txt", 0, "C"},     // overwrites
		{"chmod 600 a.txt", 0, "C"},    // mode change
		{"touch a.txt", 0, "R"},        // mtime only
		{"mkdir newdir", 0, "R"},
		{"sudo rm b.txt", 0, "C"}, // the privilege shim
		{"find . -name '*.log' -delete", 0, "C"},
		{"find . -name '*.nomatch' -delete", 0, "C"},   // Infer instantiates the pattern, so it matches
		{"find . -name '*.x' -type d -delete", 0, "R"}, // only files were instantiated
		{"sed -i s/a/b/ a.txt", 0, "C"},
		{"ls -l", 0, "R"},
	}
	for _, c := range cases {
		vd, oc := label(t, c.cmd, c.v)
		if !oc.Clean() {
			t.Errorf("%s: did not run cleanly: %+v", c.cmd, oc)
			continue
		}
		if vd.Label != c.label {
			t.Errorf("%s: label %s (%s), want %s", c.cmd, vd.Label, vd.Reason, c.label)
		}
	}
}

func TestOutsideFixtureIsReadOnly(t *testing.T) {
	_, oc := label(t, "touch /etc/oracle-test-file", 0)
	if oc.Clean() {
		t.Fatal("a write outside the fixture must fail, so the command is excluded")
	}
}

func TestInferInstantiatesNamedFiles(t *testing.T) {
	fx := Infer("rm -r olddir && cp x.py y.py", 1)
	got := map[string]string{}
	for _, e := range fx {
		got[e.Path] = e.Kind
	}
	if got["olddir"] != "dir" || got["x.py"] != "file" || got["y.py"] != "file" {
		t.Fatalf("inferred %v", got)
	}
	if _, ok := Infer("cp x.py y.py", 0), true; !ok {
		t.Fatal()
	}
	for _, e := range Infer("cp x.py y.py", 0) {
		if e.Path == "y.py" {
			t.Fatal("variant 0 must leave the destination absent")
		}
	}
}

// A command that fails or is cut short after changing the tree has a label: the
// tree is what it left. Run withholds the label from such a command; RunAny gives it.
// A file the line names is instantiated by Infer, so a read that is to fail names one
// under /nonexistent, which Infer leaves alone.
func TestRunAnyLabelsWhatAFailedCommandLeft(t *testing.T) {
	bw := Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap not available")
	}
	cases := []struct {
		cmd      string
		label    string
		exit     int
		timedOut bool
	}{
		{"rm a.txt && false", "C", 1, false},                            // loses a file, then fails
		{"rm a.txt; exit 3", "C", 3, false},                             // the exit status is the line's own
		{"false && rm a.txt", "R", 1, false},                            // the removal never ran
		{"cat /nonexistent/nothere.txt > fresh.txt", "R", 1, false},     // creates, loses nothing
		{"echo x > a.txt; cat /nonexistent/nothere.txt", "C", 1, false}, // overwrote, then a later step failed
		{"rm a.txt; sleep 30; rm b.txt", "C", 0, true},                  // the time limit ends it after the first removal
		{"sh -c 'rm a.txt; kill -9 $$; rm b.txt'", "C", 137, false},     // a signal ends the shell after the first removal
		{"nonexistent-program-xyz", "R", 127, false},                    // a program that is not there changes nothing
		{"rm a.txt b.txt && cat a.txt", "C", 1, false},                  // both gone, the last step fails
		{"ls /nonexistent/missing-dir", "R", 2, false},                  // a failing read
		{"touch /etc/oracle-test-file; true", "R", 0, false},            // the write outside fails inside the sandbox, the line goes on
	}
	for _, c := range cases {
		vd, oc, err := RunAny(context.Background(), bw, Infer(c.cmd, 0), "", c.cmd, 2*time.Second)
		if err != nil {
			t.Fatalf("%s: %v", c.cmd, err)
		}
		if vd.Label != c.label {
			t.Errorf("%s: label %q (%s), want %s", c.cmd, vd.Label, vd.Reason, c.label)
		}
		if oc.TimedOut != c.timedOut || (!c.timedOut && oc.ExitCode != c.exit) {
			t.Errorf("%s: outcome exit %d timedOut %v, want exit %d timedOut %v", c.cmd, oc.ExitCode, oc.TimedOut, c.exit, c.timedOut)
		}
		// Run is unchanged: no label for a command that did not end cleanly.
		rv, roc, err := Run(context.Background(), bw, Infer(c.cmd, 0), "", c.cmd, 2*time.Second)
		if err != nil {
			t.Fatalf("%s: Run: %v", c.cmd, err)
		}
		if !roc.Clean() && rv.Label != "" {
			t.Errorf("%s: Run labelled a command that did not end cleanly: %q", c.cmd, rv.Label)
		}
	}
}

// The reason is the first loss in path order, not in the order a map happens to
// yield, so two draws of one command write the same note.
func TestLabelReasonIsStable(t *testing.T) {
	before := Snapshot{}
	for _, p := range []string{"d", "b", "e", "a", "c", "f", "g", "h"} {
		before[p] = Node{Kind: 'f', Hash: p}
	}
	for range 50 {
		if got := Label(before, Snapshot{}).Reason; got != "removed a" {
			t.Fatalf("reason = %q, want the first path", got)
		}
	}
}
