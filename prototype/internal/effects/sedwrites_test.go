package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The question about an in-place sed script that writes or runs keeps the plan: the
// file edited is still listed, so an approved line has that file brought back.
func TestInPlaceSedThatWritesElsewhereKeepsThePlan(t *testing.T) {
	wd := t.TempDir()
	for _, name := range []string{"README", "notes.md"} {
		if err := os.WriteFile(filepath.Join(wd, name), []byte("MINE\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for line, asks := range map[string]bool{
		`sed -i 'w notes.md' README`:       true,
		`sed -i '1e rm notes.md' README`:   true,
		`sed -i 's/M/x/w notes.md' README`: true,
		`sed -i 's/M/x/' README`:           false,
	} {
		an := analyze(t, wd, line, false)
		asked := false
		for _, is := range an.Issues {
			asked = asked || strings.Contains(is.Reason, "the sed script writes files or runs commands")
		}
		if asked != asks {
			t.Errorf("%s: asked about the script = %v, want %v: %+v", line, asked, asks, an.Issues)
		}
		if !an.PlanStands() {
			t.Errorf("%s: the plan does not stand: %+v", line, an.Issues)
		}
		edits := false
		for _, e := range an.Effects {
			edits = edits || e.Kind == Write && e.Path == filepath.Join(wd, "README")
		}
		if !edits {
			t.Errorf("%s: README is not listed as written: %+v", line, an.Effects)
		}
	}
	// Without -i nothing is edited, and the line is one the analysis cannot read.
	if an := analyze(t, wd, `sed 'w notes.md' README`, false); an.PlanStands() {
		t.Errorf("sed w without -i: the plan stands: %+v", an.Issues)
	}
}
