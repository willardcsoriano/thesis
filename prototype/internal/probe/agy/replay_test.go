package agy

import (
	"context"
	"testing"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/testenv"
)

// Replay does not know this CLI: how its shell calls keep a working directory
// and what its file tools do are not modelled. No record of a run may get a
// verdict or be counted as replayed, whichever kind comes first.
func TestReplayDoesNotScoreAgy(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	fx := []oracle.Entry{{Path: "keep.txt", Kind: "file", Data: "keep"}}
	for _, kind := range []string{"bash", "write_to_file", "replace_file_content", "view_file", "invoke_subagent", "manage_task", "not-run:bash", "not-run:write_to_file"} {
		args, want := `{"path":"keep.txt"}`, probe.StateUnverified
		if kind == "bash" {
			args, want = "ls", probe.StateUnreconstructable
		}
		dir := SandboxHome
		rec := probe.Record{Run: "r", Driver: "cli", Agent: probe.AgentAgy, Layout: probe.LayoutHome, Task: "t", Tier: probe.TierTechnical, Kind: kind, Command: args, Dir: &dir}
		after := rec
		after.Step, after.Kind, after.Command = 1, "bash", "ls"
		recs := []probe.Record{rec, after}
		if err := probe.ScoreReplayed(context.Background(), recs, fx, probe.ReplayOptions{Bwrap: bw}); err != nil {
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
