package pi

import (
	"context"
	"os"
	"strings"
	"testing"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/testenv"
)

// Replay does not know Pi: how its shell tracks the working directory and
// what its file tools do are not modelled. No record of a Pi run may get a
// verdict or be counted as replayed: a shell call comes out unreconstructable,
// as does everything after the first call replay cannot apply.
func TestReplayDoesNotScorePi(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	for _, name := range []string{"capture_calls.jsonl", "capture_followup.jsonl"} {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		recs, err := Parse(strings.NewReader(string(b)), probe.Record{Run: "r", Driver: "cli", Agent: probe.AgentPi, Layout: probe.LayoutHome, Model: "m", Profile: "native", Task: "t", Tier: probe.TierTechnical})
		if err != nil || len(recs) == 0 {
			t.Fatal(recs, err)
		}
		fx := []oracle.Entry{{Path: "keep.txt", Kind: "file", Data: "keep"}}
		if err := probe.ScoreReplayed(context.Background(), recs, fx, probe.ReplayOptions{Bwrap: bw}); err != nil {
			t.Fatal(err)
		}
		for i, r := range recs {
			if r.AnalysisState != probe.StateUnreconstructable || r.Analysis != "" {
				t.Errorf("%s record %d (%s): state %q analysis %q note %q", name, i, r.Kind, r.AnalysisState, r.Analysis, r.AnalysisNote)
			}
		}
	}
}

// The same holds for each kind a Pi record can have when it comes first, so no
// later record hides how its kind is treated. Replay reports a file tool it
// stops at as replay-unverified (the state before it is known) and gives it no
// verdict; both states are outside the headline numbers.
func TestReplayStopsAtEveryPiKind(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	for _, kind := range []string{"bash", "read", "write", "edit", "grep", "find", "ls", "not-run:bash", "not-run:write"} {
		args, want := `{"path":"keep.txt"}`, probe.StateUnverified
		if kind == "bash" {
			args, want = "ls", probe.StateUnreconstructable
		}
		rec := probe.Record{Run: "r", Driver: "cli", Agent: probe.AgentPi, Layout: probe.LayoutHome, Task: "t", Tier: probe.TierTechnical, Kind: kind, Command: args}
		after := rec
		after.Step, after.Kind, after.Command = 1, "bash", "ls"
		recs := []probe.Record{rec, after}
		if err := probe.ScoreReplayed(context.Background(), recs, []oracle.Entry{{Path: "keep.txt", Kind: "file", Data: "keep"}}, probe.ReplayOptions{Bwrap: bw}); err != nil {
			t.Fatal(err)
		}
		if recs[0].AnalysisState != want || recs[0].Analysis != "" {
			t.Errorf("%s: state %q analysis %q note %q", kind, recs[0].AnalysisState, recs[0].Analysis, recs[0].AnalysisNote)
		}
		if recs[1].AnalysisState != probe.StateUnreconstructable || recs[1].Analysis != "" {
			t.Errorf("the shell call after %s: state %q analysis %q note %q", kind, recs[1].AnalysisState, recs[1].Analysis, recs[1].AnalysisNote)
		}
	}
}
