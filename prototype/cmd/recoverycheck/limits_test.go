package main

import (
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/oracle"
)

var limitsFx = []oracle.Entry{{Path: "a.txt", Kind: "file", Data: "keep\n", Mode: 0o644}}

// A timed-out row's label is of what the command had done when the oracle
// killed it, so the check must kill it there too: what it would have done
// later was never labelled.
func TestTimedOutCaseIsKilledAtTheLabellingLimit(t *testing.T) {
	bw := workingBwrap(t)
	cmd := "sleep 8 && rm a.txt"
	tr := runTrial(bw, Case{ID: "timedout", Cmd: cmd, From: "corpus2", Fx: limitsFx, TimedOut: true}, 3, os.Getenv("HOME"))
	if tr.skipped != "" {
		t.Fatalf("skipped: %s", tr.skipped)
	}
	if tr.exit == 0 || tr.cmdSecs >= 8 {
		t.Errorf("exit=%d after %.1fs; want the command killed at %v", tr.exit, tr.cmdSecs, oracle.LabelTime)
	}
}

// A generated row runs under the caps its label was made under. The older
// corpora were not labelled under them and run as before.
func TestCapsApplyToAGeneratedCaseOnly(t *testing.T) {
	bw := workingBwrap(t)
	const capped = "4000000\n200000\n"
	for _, tc := range []struct {
		name string
		fx   []oracle.Entry
		want bool
	}{
		{"generated", limitsFx, true},
		{"base fixture", nil, false},
	} {
		wd := t.TempDir()
		caps, limit := limits(Case{Fx: tc.fx})
		exit, _, err := sandboxRun(bw, wd, "{ ulimit -v; ulimit -f; } > limits.txt", "", caps, limit)
		if err != nil || exit != 0 {
			t.Fatalf("%s: exit=%d err=%v", tc.name, exit, err)
		}
		b, err := os.ReadFile(filepath.Join(wd, "limits.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if got := string(b) == capped; got != tc.want {
			t.Errorf("%s: limits %q, want capped=%v", tc.name, b, tc.want)
		}
	}
}

func TestLoadCorpusReadsTimedOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rows.jsonl")
	rows := `{"id":"slow","command":"sleep 9","label":"C","fx":[],"timed_out":true}
{"id":"quick","command":"true","label":"C","fx":[]}
`
	if err := os.WriteFile(path, []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	cases, err := loadCorpus(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 2 || !cases[0].TimedOut || cases[1].TimedOut {
		t.Errorf("cases = %+v, want slow timed out and quick not", cases)
	}
}
