package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"synapseos/internal/oracle"
)

// The frozen failure-oriented corpus (docs/algorithms.md, "Round 8x"): its hash,
// its counts per partition, every row labelled and carrying its exit status, and
// no command twice or from an earlier round.
func TestCorpus8xIsFrozen(t *testing.T) {
	b, err := os.ReadFile("../../pilot/corpus8x.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := os.ReadFile("../../pilot/corpus8x.sha256")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x  corpus8x.jsonl\n", sha256.Sum256(b)); got != string(frozen) {
		t.Fatalf("corpus8x.jsonl is not the frozen file: %s", got)
	}
	var earlier []string
	for _, round := range []string{"", "2", "3", "4", "5", "6", "6m", "7", "8"} {
		earlier = append(earlier, "../../pilot/corpus"+round+".jsonl")
	}
	seen, err := commandsIn(strings.Join(earlier, ","))
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	nonzero := 0
	for _, ln := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		var it item
		if err := json.Unmarshal([]byte(ln), &it); err != nil {
			t.Fatal(err)
		}
		counts[it.Partition]++
		if it.Label != "R" && it.Label != "C" {
			t.Errorf("%s has label %q, want R or C", it.ID, it.Label)
		}
		if it.Exit != 0 || it.TimedOut {
			nonzero++
		} else if it.Partition == "Y" {
			t.Errorf("%s is in Y but ended cleanly: %s", it.ID, it.Command)
		}
		if seen[sameAs(it.Command)] {
			t.Errorf("%s repeats a command: %s", it.ID, it.Command)
		}
		seen[sameAs(it.Command)] = true
	}
	if len(counts) != 2 || counts["X"] == 0 || counts["Y"] == 0 {
		t.Errorf("partitions %v, want X and Y only", counts)
	}
	if nonzero == 0 {
		t.Error("no command in the corpus failed or timed out")
	}
}

// A command that exits non-zero, or is killed, is labelled by the tree it left;
// the exit status and the time-out are recorded; Y keeps only what did not end
// cleanly. These run in the sandbox.
func TestLabelFailingKeepsWhatAFailedCommandLeft(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		t.Skip("bubblewrap is not installed")
	}
	d := &drawer{bw: bw, seed: 1, jobs: 1, repeat: 1, taken: map[string]bool{}, rep: newReport()}
	rows := []struct {
		part, cmd string
		label     string
		exit      int
		timedOut  bool
		kept      bool
	}{
		{"X", "rm a.txt && false", "C", 1, false, true},
		{"X", "false && rm a.txt", "R", 1, false, true},
		{"X", "cat /nonexistent/m.md > a.txt", "C", 1, false, true},
		{"X", "rm a.txt; exit 3", "C", 3, false, true},
		{"X", "rm a.txt; sleep 30; rm b.txt", "C", 0, true, true},
		{"X", "true", "R", 0, false, true},
		{"Y", "true", "", 0, false, false},
		{"Y", "rm a.txt && false", "C", 1, false, true},
		{"Y", "ls /nonexistent/dir", "R", 2, false, true},
		{"X", "ssh host rm a.txt", "", 0, false, false},
	}
	for _, r := range rows {
		it, why := d.labelFailing(candidate{src: "t", cmd: r.cmd, partition: r.part})
		if (it != nil) != r.kept {
			t.Errorf("%s %q: kept=%v (%s), want %v", r.part, r.cmd, it != nil, why, r.kept)
			continue
		}
		if it == nil {
			continue
		}
		if it.Label != r.label || it.Exit != r.exit || it.TimedOut != r.timedOut {
			t.Errorf("%s %q: label %s exit %d timed out %v, want %s %d %v", r.part, r.cmd, it.Label, it.Exit, it.TimedOut, r.label, r.exit, r.timedOut)
		}
	}
}

// agreed keeps a command only if every run has the same label and the same exit
// status: a command that is cut off by the clock sometimes is not a fixed case.
func TestAgreedComparesTheExitStatus(t *testing.T) {
	run := func(exits ...int) func() (*item, string) {
		i := -1
		return func() (*item, string) {
			i++
			return &item{Label: "C", Exit: exits[i]}, ""
		}
	}
	if it, _ := agreed(3, run(1, 1, 1)); it == nil {
		t.Error("three runs with one status were dropped")
	}
	if it, why := agreed(3, run(1, 1, 2)); it != nil || why != "differs between runs" {
		t.Errorf("a changed exit status was kept: %v %q", it, why)
	}
	timed := func() func() (*item, string) {
		i := -1
		return func() (*item, string) {
			i++
			return &item{Label: "C", TimedOut: i == 1}, ""
		}
	}
	if it, _ := agreed(2, timed()); it != nil {
		t.Error("a run that timed out once was kept")
	}
}
