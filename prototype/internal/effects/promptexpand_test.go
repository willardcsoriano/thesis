package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The question about ${name@P} keeps the plan: the rest of the line is read as
// before, so an approved `...; echo "${x@P}"; mv s t` still has its move undone.
func TestPromptExpansionKeepsThePlan(t *testing.T) {
	wd := t.TempDir()
	if err := os.WriteFile(filepath.Join(wd, "s"), []byte("MINE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for line, asks := range map[string]bool{
		`x=abc; echo "${x@P}"; mv s t`: true,
		`echo "${x@P}"`:                true,
		`x=abc; echo "${x@Q}"; mv s t`: false,
		`echo "${x@}"; mv s t`:         false,
	} {
		an := analyze(t, wd, line, false)
		asked := false
		for _, is := range an.Issues {
			asked = asked || strings.Contains(is.Reason, "@P")
		}
		if asked != asks {
			t.Errorf("%s: asked about @P = %v, want %v: %+v", line, asked, asks, an.Issues)
		}
		if asks && !an.PlanStands() {
			t.Errorf("%s: the plan does not stand: %+v", line, an.Issues)
		}
	}
}
