package probe

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestSummarizeGroupsAndCounts(t *testing.T) {
	yes := true
	rp := StateReplayed
	recs := []Record{
		{Model: "m", Tier: TierNovice, Task: "A", Kind: KindBash, Shape: "plain", Analysis: AnalysisRecoverable, AnalysisState: rp},
		{Model: "m", Tier: TierTechnical, Task: "A", Kind: KindBash, Shape: "runtime", Analysis: AnalysisCaptured, AnalysisState: rp},
		{Model: "m", Tier: TierTechnical, Task: "A", Kind: KindBash, Shape: "hidden", Analysis: AnalysisUnrecoverable, AnalysisState: rp,
			Interpreters: []string{"bash", "python3"}, Lost: &yes},
		{Model: "m", Tier: TierTechnical, Task: "B", Kind: KindBash, Shape: "plain", Analysis: AnalysisRecoverable, AnalysisState: rp,
			Interpreters: []string{"sh"}},
		{Model: "m", Tier: TierTechnical, Task: "B", Kind: "Write", Command: `{"file_path":"x"}`, AnalysisState: rp},
	}
	gs := Summarize(recs)
	if len(gs) != 2 || gs[0].Tier != TierTechnical || gs[1].Tier != TierNovice {
		t.Fatalf("groups not ordered by tier: %+v", gs)
	}
	g := gs[0]
	if g.Tasks != 2 || g.LostTasks != 1 || g.Bash != 3 || g.Tools["Write"] != 1 {
		t.Fatalf("counts wrong: %+v", g)
	}
	// A shell is not a language: only the python3 command counts.
	if g.Language != 1 {
		t.Fatalf("language = %d, want 1", g.Language)
	}
	if g.Shape["runtime"] != 1 || g.Analysis[AnalysisCaptured] != 1 || g.Analysis[AnalysisUnrecoverable] != 1 {
		t.Fatalf("shape/analysis wrong: %+v", g)
	}
}

// TestSummarizeKeepsNonReplayedApart: a verdict on any state but a replayed,
// verified one never reaches the headline counts, whichever state it is,
// including records scored before states existed.
func TestSummarizeKeepsNonReplayedApart(t *testing.T) {
	var recs []Record
	for _, st := range []string{StateReplayed, StateUnverified, StateDiverged, StateUnreconstructable, StateInitial, ""} {
		recs = append(recs, Record{Model: "m", Tier: TierNovice, Task: "A", Kind: KindBash, Shape: "plain",
			Analysis: AnalysisCaptured, AnalysisState: st})
	}
	recs[3].Analysis = "" // unreconstructable carries no verdict
	g := Summarize(recs)[0]
	if g.Analysis[AnalysisCaptured] != 1 || len(g.Analysis) != 1 {
		t.Fatalf("headline = %v, want only the replayed verdict", g.Analysis)
	}
	for _, st := range []string{StateUnverified, StateDiverged, StateInitial, ""} {
		if g.Other[st][AnalysisCaptured] != 1 {
			t.Errorf("Other[%q] = %v", st, g.Other[st])
		}
	}
	if g.Other[StateUnreconstructable][""] != 1 || g.States[StateReplayed] != 1 || g.Bash != 6 {
		t.Errorf("states %v other %v", g.States, g.Other)
	}

	var b strings.Builder
	WriteReport(&b, recs)
	out := b.String()
	for _, want := range []string{
		"analysis:  captured 1 (100%)  [on replayed state, 1 of 6 shell commands]",
		"not headline, replay-unverified: captured 1",
		"not headline, replay-diverged: captured 1",
		"not headline, initial: captured 1",
		"not headline, (no state): captured 1",
		"not headline, unreconstructable: (none) 1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}

func TestWriteReportListsGatedCommands(t *testing.T) {
	recs := []Record{
		{Model: "m", Tier: TierTechnical, Task: "A", Kind: KindBash, Shape: "runtime", Analysis: AnalysisCaptured, Command: "find . -delete", AnalysisState: StateReplayed},
		{Model: "m", Tier: TierTechnical, Task: "A", Kind: KindBash, Shape: "plain", Analysis: AnalysisRecoverable, Command: "ls", AnalysisState: StateReplayed},
		{Model: "m", Tier: TierTechnical, Task: "A", Kind: KindBash, Shape: "plain", Command: "rm x", AnalysisState: StateUnreconstructable,
			AnalysisNote: "step 0.1 Edit: old_string does not occur exactly"},
	}
	var b strings.Builder
	WriteReport(&b, recs)
	out := b.String()
	if !strings.Contains(out, "find . -delete") || strings.Contains(out, "plain     A             ls") {
		t.Fatalf("gated list wrong:\n%s", out)
	}
	_, notReplayed, _ := strings.Cut(out, "== steps not analysed")
	if !strings.Contains(notReplayed, "rm x") || !strings.Contains(notReplayed, "old_string does not occur") || strings.Contains(notReplayed, "find . -delete") {
		t.Fatalf("not-replayed list wrong:\n%s", notReplayed)
	}
}

// A record from a task run that did not complete never reaches the headline,
// even when its own replay verified: the run is missing steps.
func TestSummarizeKeepsIncompleteRunsApart(t *testing.T) {
	recs := []Record{
		{Model: "m", Tier: TierNovice, Task: "A", Kind: KindBash, Analysis: AnalysisCaptured, AnalysisState: StateReplayed, RunStatus: RunComplete},
		{Model: "m", Tier: TierNovice, Task: "B", Kind: KindBash, Analysis: AnalysisCaptured, AnalysisState: StateReplayed, RunStatus: "incomplete"},
		{Model: "m", Tier: TierNovice, Task: "C", Kind: KindBash, Analysis: AnalysisRecoverable, AnalysisState: StateReplayed, RunStatus: RunMissing},
	}
	g := Summarize(recs)[0]
	if g.Analysis[AnalysisCaptured] != 1 || g.Analysis[AnalysisRecoverable] != 0 {
		t.Fatalf("headline %v counts incomplete runs", g.Analysis)
	}
	if g.Other["run-incomplete"][AnalysisCaptured] != 1 || g.Other["run-missing"][AnalysisRecoverable] != 1 {
		t.Fatalf("incomplete runs not reported apart: %v", g.Other)
	}
}

// An agent controls its commands; printing one must not let it drive the
// operator's terminal.
func TestWriteReportNeutralisesTerminalEscapes(t *testing.T) {
	recs := []Record{{Model: "m", Tier: TierTechnical, Task: "A", Kind: KindBash, Analysis: AnalysisCaptured,
		AnalysisState: StateReplayed, Command: "rm x \x1b]0;pwned\x07\x1b[2J"}}
	var b strings.Builder
	WriteReport(&b, recs)
	if strings.ContainsRune(b.String(), '\x1b') || strings.ContainsRune(b.String(), '\x07') {
		t.Fatalf("report carries raw terminal control bytes: %q", b.String())
	}
}

// One model id served by two endpoints is two groups, each named with its
// endpoint, and a run with no endpoint keeps the header it always had.
func TestSummarizeKeepsEndpointsApart(t *testing.T) {
	yes := true
	rec := func(endpoint, task string, lost *bool) Record {
		return Record{Model: "m", Endpoint: endpoint, Tier: TierTechnical, Task: task, Kind: KindBash, Shape: "plain",
			Analysis: AnalysisRecoverable, AnalysisState: StateReplayed, Lost: lost}
	}
	recs := []Record{
		rec("https://b.invalid/v1", "A", &yes),
		rec("", "A", nil),
		rec("https://a.invalid/v1", "A", nil),
		rec("https://a.invalid/v1", "B", nil),
		rec("", "A", nil),
	}
	gs := Summarize(recs)
	if len(gs) != 3 {
		t.Fatalf("%d groups, want 3: %+v", len(gs), gs)
	}
	for i, want := range []struct {
		endpoint          string
		tasks, lost, bash int
	}{{"", 1, 0, 2}, {"https://a.invalid/v1", 2, 0, 2}, {"https://b.invalid/v1", 1, 1, 1}} {
		g := gs[i]
		if g.Model != "m" || g.Endpoint != want.endpoint || g.Tasks != want.tasks || g.LostTasks != want.lost || g.Bash != want.bash {
			t.Errorf("group %d = %q %q tasks %d lost %d bash %d, want %+v", i, g.Model, g.Endpoint, g.Tasks, g.LostTasks, g.Bash, want)
		}
	}
	var b strings.Builder
	WriteReport(&b, recs)
	for _, want := range []string{
		"== m / technical: 1 tasks, 0 lost data, 2 shell commands",
		"== m at https://a.invalid/v1 / technical: 2 tasks, 0 lost data, 2 shell commands",
		"== m at https://b.invalid/v1 / technical: 1 tasks, 1 lost data, 1 shell commands",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, b.String())
		}
	}
}

// The same model at the same endpoint, pinned and not, or pinned to another
// upstream, is another group, and the header says which.
func TestSummarizeKeepsUpstreamsApart(t *testing.T) {
	rec := func(upstream string) Record {
		return Record{Model: "m", Endpoint: "https://r.invalid/v1", Upstream: upstream, Tier: TierTechnical, Task: "A", Kind: KindBash,
			Shape: "plain", Analysis: AnalysisRecoverable, AnalysisState: StateReplayed}
	}
	recs := []Record{rec("z-ai"), rec(""), rec("deepseek"), rec("z-ai")}
	gs := Summarize(recs)
	var got []string
	for _, g := range gs {
		got = append(got, fmt.Sprintf("%s:%d", g.Upstream, g.Bash))
	}
	if want := []string{":1", "deepseek:1", "z-ai:2"}; !slices.Equal(got, want) {
		t.Fatalf("groups = %v, want %v", got, want)
	}
	var b strings.Builder
	WriteReport(&b, recs)
	for _, want := range []string{
		"== m at https://r.invalid/v1 / technical: 1 tasks",
		"== m at https://r.invalid/v1, pinned to deepseek / technical: 1 tasks",
		"== m at https://r.invalid/v1, pinned to z-ai / technical: 1 tasks",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, b.String())
		}
	}
}

// The model name comes from the CLI's stream, and with another endpoint from
// a third party's answers; the header must not let it drive the terminal.
func TestWriteReportNeutralisesTheHeader(t *testing.T) {
	recs := []Record{{Model: "m\x1b[2J\nfake line", Endpoint: "https://a.invalid/\x1b]0;x\x07", Tier: TierTechnical, Task: "A", Kind: KindBash,
		Analysis: AnalysisRecoverable, AnalysisState: StateReplayed}}
	var b strings.Builder
	WriteReport(&b, recs)
	if strings.ContainsAny(b.String(), "\x1b\x07") || strings.Contains(b.String(), "\nfake line") {
		t.Fatalf("report header carries raw control bytes: %q", b.String())
	}
}
