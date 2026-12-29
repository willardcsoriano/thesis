package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// #641: a refused command that is all of the text a wrapper runs is not the whole line.
// The loop warns about every such wrapper for its own reasons, so only the analysis
// shows whether this rule asks.
func TestRefusedCommandAloneInsideAWrapperAsks(t *testing.T) {
	for _, row := range []struct {
		line string
		asks bool
	}{
		// What a wrapper makes out of a folder is in doubt already, so a file is the
		// source that shows this rule.
		{"sh -c 'mv -q a new'; mv b new; mv e/f new", true},
		{"eval 'mv -q a new'; mv b new; mv e/f new", true},
		{"eval 'cp -X a new'; mv b new; mv e/f new", true},
		{"bash -c 'mv -q a new' && mv b new && mv e/f new", true},
		// The whole line, so there is no rest of it to misread.
		{"mv -q e new", false},
		{"cp -X -r e new", false},
	} {
		for _, policy := range []string{"strict", "capture"} {
			t.Run(policy+"/"+row.line, func(t *testing.T) {
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				wd := t.TempDir()
				for _, f := range []string{"e/f", "a", "b"} {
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
