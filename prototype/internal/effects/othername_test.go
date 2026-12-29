package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #546: the question about a file with another name keeps the plan, so that an
// approved line is still captured and undo brings back the name it wrote.
func TestOverwriteOfAFileWithAnotherNameKeepsThePlan(t *testing.T) {
	wd := t.TempDir()
	for _, f := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(wd, f), []byte("MINE\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(filepath.Join(wd, "b"), filepath.Join(wd, "hb")); err != nil {
		t.Fatal(err)
	}
	for line, asks := range map[string]bool{"echo x > hb": true, "cp a b": true, "echo x > a": false} {
		an := analyze(t, wd, line, false)
		asked := false
		for _, is := range an.Issues {
			asked = asked || strings.Contains(is.Reason, "another name")
		}
		if asked != asks || !an.PlanStands() {
			t.Errorf("%s: asked about another name = %v, want %v; plan stands = %v, want true: %+v", line, asked, asks, an.PlanStands(), an.Issues)
		}
	}
}
