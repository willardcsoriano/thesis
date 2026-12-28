package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// #621: a folder a line removes and writes again is saved whole. A content capture
// copies a file, so one planned for a folder saves nothing.
func TestAFolderRemovedAndWrittenIsSavedWhole(t *testing.T) {
	for _, line := range []string{
		"mv d e && rm -r e/in && mkdir e/in",
		"rm -r d/in && mv d e && mkdir e/in",
		"mv d e && rm -r e/in && mkdir -p e/in/new",
		"mv d e && rm -r e/in && mv src e/in",
		"mv d e && rm -r e/in && cp -r src e/in",
		"mv d e && rm -r e/in && touch e/in",
		"rm -r d/in && cp -r src d/in",
		"rm -r d/in && mv src d/in",
	} {
		t.Run(line, func(t *testing.T) {
			wd := t.TempDir()
			in := filepath.Join(wd, "d", "in")
			for _, dir := range []string{in, filepath.Join(wd, "src")} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "f"), []byte("precious\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			a := analyze(t, wd, line, true)
			if !capturedAt(a, in, Trash) {
				t.Errorf("d/in is not saved whole: %+v", a.Plan().Captures)
			}
			for _, c := range a.Plan().Captures {
				if fi, err := os.Lstat(c.Path); err == nil && fi.IsDir() && c.Mechanism == Content {
					t.Errorf("a folder is captured as file content, which saves nothing: %s", c.Path)
				}
			}
		})
	}
}
