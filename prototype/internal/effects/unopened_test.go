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
		{"mv a x < nope", false},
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
