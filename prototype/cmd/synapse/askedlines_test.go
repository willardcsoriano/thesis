package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// Each line is run for real and undone: it must ask, and either undo brings back
// every file or the question said that undo would not.
func TestAskedLinesWarnWhereUndoFails(t *testing.T) {
	moves := map[string]string{"a.txt": "A\n", "other/g": "G\n"}
	linked := map[string]string{"real/a.txt": "A\n", "other/a.txt": "O\n", "src.txt": "S\n"}
	cds := map[string]string{"important": "I\n", "a": "A\n", "sub/a": "SA\n", "sub/important": "SI\n"}
	for _, g := range []struct {
		files map[string]string
		link  string // "ld" points here
		modes []string
		lines []string
	}{
		{moves, "", []string{"strict", "capture"}, []string{
			"mv a.txt new && rm -i new && echo x > new",
			"mv a.txt n.txt && false && mv n.txt c ; rm n.txt",
			"mv other m && mv a.txt m/d && false && mv m n ; rm m/d",
			"mv other m && mv a.txt m/d && false && mv m n ; rm -r m",
			"mv other m && mv m/g x && echo n > x",
			"mv other m && mv m/g x && false && mv m n ; rm x",
		}},
		{linked, "real", []string{"strict"}, []string{
			"mv real k && ln -s other real && mv -t ld src.txt",
			"cd ld && mv ../real ../k && ln -s other ../real && echo n > a.txt",
			"cd ld && mv ../real ../k && mkdir ../real && echo n > a.txt",
			"cd ld && mv ../real ../k && mv ../other ../real && echo n > a.txt",
			"cd real && mv ../real ../k && ln -s other ../real && echo n > a.txt",
		}},
		{cds, "", []string{"off", "strict"}, []string{
			"x=$(cd sub; cp a important); rm a",
			"cd sub; x=$(cp a important); rm a",
			"if true; then cd sub; fi; x=$(cp a important)",
			"{ cd sub && x=$(cp a important); }; rm a",
			"x=$(mv a new); echo n > new",
		}},
	} {
		for _, mode := range g.modes {
			for _, line := range g.lines {
				t.Run(mode+" "+line, func(t *testing.T) {
					t.Setenv("HOME", t.TempDir())
					t.Setenv("SYNAPSE_ANALYSIS", mode)
					dir := filepath.Join(t.TempDir(), "work")
					for p, b := range g.files {
						put(t, filepath.Join(dir, p), b)
					}
					if g.link != "" {
						if err := os.Symlink(g.link, filepath.Join(dir, "ld")); err != nil {
							t.Fatal(err)
						}
					}
					t.Chdir(dir)
					before := fileContents(t, dir)
					journal := filepath.Join(t.TempDir(), "undo.log")
					server := scriptedOllamaServer(t, []string{line, "DONE"})
					defer server.Close()
					var out, errOut bytes.Buffer
					asked := false
					confirm := func(string) bool { asked = true; return true }
					runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", confirm, &out, &errOut, journal)
					if !asked {
						t.Fatalf("ran without asking\n%s", errOut.String())
					}
					if strings.Contains(errOut.String(), "undo will NOT") {
						return
					}
					if entry, ok, _ := undo.PeekLastJournal(journal); ok {
						undo.Apply(entry)
					}
					after := fileContents(t, dir)
					for name, want := range before {
						if got, ok := after[name]; !ok || got != want {
							t.Errorf("undo left %s = %q (present: %v), and nothing warned", name, got, ok)
						}
					}
				})
			}
		}
	}
}
