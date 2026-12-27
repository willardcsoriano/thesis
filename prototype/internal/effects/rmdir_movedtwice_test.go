package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A folder moved twice shows nothing under its new name, so a later move out of it
// records no effect and overwrites a file unasked. A line that also removes a
// folder it made reached that state without the ask main gives for any rmdir of a
// folder that is not on disk, so the pair asks, in whichever order the two come
// (#258).
func TestRemovingAMadeFolderAndMovingOneNotYetOnDiskAsks(t *testing.T) {
	wd := t.TempDir()
	for p, body := range map[string]string{"d/a": "a\n", "d/sub/s": "s\n", "e/k": "k\n", "empty/.keep": ""} {
		full := filepath.Join(wd, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, cmd := range []string{
		"mkdir n && mv d n/ && mv n/d k && rmdir n; mv k/a e/k",
		"mkdir n && mv d n/ && mv n/d k && rmdir n; mv e/k k/a",
		"mkdir n && mv d n/ && mv n/d k && mkdir m && rmdir m; mv k/a e/k",
		// the removal first, the move second
		"mkdir m && rmdir m && mkdir n && mv d n/ && mv n/d k; mv k/a e/k",
	} {
		if got := analyze(t, wd, cmd, false).Verdict().Class; got != Unrecoverable {
			t.Errorf("%s: class %v, want Unrecoverable", cmd, got)
		}
	}
	// the neighbours with only one half still run as before
	for _, cmd := range []string{
		"mkdir m && rmdir m",
		"mkdir n && mv d n/ && mv n/d k",
	} {
		for _, is := range analyze(t, wd, cmd, false).Issues {
			if strings.Contains(is.Reason, "removes a folder the line made and moves") {
				t.Errorf("%s: asks for the pair, but has only one half", cmd)
			}
		}
	}
}
