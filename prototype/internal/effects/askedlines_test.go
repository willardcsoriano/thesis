package effects

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func askedFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{"a.txt": "A\n", "other/g": "G\n"} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// An rm that asks first exits 0 when the answer is no, so a later write to the
// name lands in the file that was there. The line asks either way, since it
// makes a removed name again (#552); only an asking rm gives this reason too.
func TestWriteAfterARemovalThatAsks(t *testing.T) {
	for flags, asks := range map[string]bool{
		"-i":                    true,
		"-I":                    true,
		"-ri":                   true,
		"-f -i":                 true,
		"--interactive":         true,
		"--interactive=always":  true,
		"--interactive=once":    true,
		"--inter":               true,
		"":                      false,
		"-f":                    false,
		"-i -f":                 false,
		"--interactive=never":   false,
		"--interactive=no":      false,
		"-I --force":            false,
		"--force --interactive": true,
	} {
		line := "rm " + flags + " a.txt; echo x > a.txt"
		t.Run(line, func(t *testing.T) {
			a := analyze(t, askedFixture(t), line, false)
			if v := a.Verdict(); v.Class != Unrecoverable {
				t.Fatalf("class = %s, want %s; issues: %+v", v.Class, Unrecoverable, a.Issues)
			}
			got := slices.ContainsFunc(a.Issues, func(i Issue) bool { return i.Reason == whyDeclinable })
			if got != asks {
				t.Fatalf("declinable reason given = %v, want %v; issues: %+v", got, asks, a.Issues)
			}
		})
	}
}

// A move may not happen, so a name it vacated cannot be read as empty, and a name
// an rm -i removed cannot be read as gone.
func TestMoveLinesThatCannotBePutBack(t *testing.T) {
	for _, line := range []string{
		"mv a.txt new && rm -i new && echo x > new",
		"mv a.txt n.txt && false && mv n.txt c ; rm n.txt",
		"mv other m && mv a.txt m/d && false && mv m n ; rm m/d",
		"mv other m && mv a.txt m/d && false && mv m n ; rm -r m",
	} {
		t.Run(line, func(t *testing.T) {
			a := analyze(t, askedFixture(t), line, false)
			if v := a.Verdict(); v.Class != Unrecoverable {
				t.Fatalf("class = %s, want %s; issues: %+v", v.Class, Unrecoverable, a.Issues)
			}
		})
	}
}
