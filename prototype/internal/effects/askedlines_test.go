package effects

import (
	"os"
	"path/filepath"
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
// name lands in the file that was there.
func TestWriteAfterARemovalThatAsks(t *testing.T) {
	for flags, want := range map[string]Class{
		"-i":                    Unrecoverable,
		"-I":                    Unrecoverable,
		"-ri":                   Unrecoverable,
		"-f -i":                 Unrecoverable,
		"--interactive":         Unrecoverable,
		"--interactive=always":  Unrecoverable,
		"--interactive=once":    Unrecoverable,
		"--inter":               Unrecoverable,
		"":                      RecoverableWithCapture,
		"-f":                    RecoverableWithCapture,
		"-i -f":                 RecoverableWithCapture,
		"--interactive=never":   RecoverableWithCapture,
		"--interactive=no":      RecoverableWithCapture,
		"-I --force":            RecoverableWithCapture,
		"--force --interactive": Unrecoverable,
	} {
		line := "rm " + flags + " a.txt; echo x > a.txt"
		t.Run(line, func(t *testing.T) {
			a := analyze(t, askedFixture(t), line, false)
			if v := a.Verdict(); v.Class != want {
				t.Fatalf("class = %s, want %s; issues: %+v", v.Class, want, a.Issues)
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
