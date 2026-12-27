package effects

import "testing"

// A folder an earlier part of the line made is not on disk yet, so rmdir cannot
// read it. Whether it is empty is known from what the line put there, so none of
// these asks (#437); before, each said "cannot tell whether d is empty".
func TestRmdirOfAFolderTheLineMadeDoesNotAsk(t *testing.T) {
	wd := t.TempDir()
	for _, cmd := range []string{
		"mkdir d && rmdir d",
		"mkdir d && touch d/f && rmdir d",
		"mkdir d && touch d/f && rm d/f && rmdir d",
		"mkdir -p d/e && rmdir d",
		"mkdir -p d/e && rmdir d/e && rmdir d",
		"git init d && rmdir d",
	} {
		t.Run(cmd, func(t *testing.T) {
			if a := analyze(t, wd, cmd, false); len(a.Issues) != 0 {
				t.Fatalf("issues: %+v", a.Issues)
			}
		})
	}
}
