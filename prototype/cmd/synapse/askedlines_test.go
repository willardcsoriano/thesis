package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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

// A line asked about only for what an rm -i may have kept, or a move may not have
// vacated, is still captured by its plan: the warning shows, and undo gives back
// every file anyway, whether the rm was answered yes or no.
func TestWarnedLinesKeepTheirCopies(t *testing.T) {
	files := map[string]string{"a": "A\n", "b": "B\n", "c": "C\n", "d/e": "E\n", "d/f": "F\n"}
	lines := []string{
		"rm -i a && x=$(mv b a)",
		"false ; rm -ri d ; mv d/f c",
		"rm -i d/e ; mv d/e c && mv a d/e",
		"rm -ri a && echo n > a",
	}
	for _, answer := range []string{"", "echo y | ", "echo n | ", "yes n | "} {
		lines = append(lines, answer+"rm -i a ; mv c a")
		lines = append(lines, answer+"rm -i a ; cp c a", answer+"rm -ri d ; echo x > d/e")
	}
	lines = append(lines, "rm -fi a ; mv c a", "rm --interactive=once a ; mv c a")
	// Nothing on stdin, so rm removes nothing and the line goes on over the files
	// the plan took to be gone. l links to a.
	lines = append(lines, "rm -i a && mv a b", "rm -i l && echo n > l", "rm -i a && mv a b ; ls | tee /dev/tty")
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(mode+" "+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := filepath.Join(t.TempDir(), "work")
				for p, b := range files {
					put(t, filepath.Join(dir, p), b)
				}
				if err := os.Symlink("a", filepath.Join(dir, "l")); err != nil {
					t.Fatal(err)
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
				if !asked || !strings.Contains(errOut.String(), "undo will NOT") {
					t.Fatalf("asked %v, and no warning:\n%s", asked, errOut.String())
				}
				if entry, ok, _ := undo.PeekLastJournal(journal); ok {
					undo.Apply(entry)
				}
				after := fileContents(t, dir)
				for name, want := range before {
					if got, ok := after[name]; !ok || got != want {
						t.Errorf("undo left %s = %q (present: %v), want %q", name, got, ok, want)
					}
				}
			})
		}
	}
}

// A link to a pipe, a device, a folder or nothing has no content to copy. Undo
// still makes the link again after a line replaced it, and writes nothing
// through it.
func TestUndoMakesAReplacedLinkAgain(t *testing.T) {
	for _, mode := range []string{"strict", "capture", "off"} {
		for _, target := range []string{"pipe", os.DevNull, "d", "missing"} {
			for _, line := range []string{"mv b l", "ln -sfn b l", "rm l && echo n > l"} {
				// Off mode, as before, records no dangling link that mv
				// replaces and runs ln -sfn over a folder link unasked. No
				// file content is behind either (#553).
				if mode == "off" && (target == "missing" && line == "mv b l" || target == "d" && line == "ln -sfn b l") {
					continue
				}
				t.Run(mode+" "+target+" "+line, func(t *testing.T) {
					t.Setenv("HOME", t.TempDir())
					t.Setenv("SYNAPSE_ANALYSIS", mode)
					dir := filepath.Join(t.TempDir(), "work")
					put(t, filepath.Join(dir, "b"), "B\n")
					put(t, filepath.Join(dir, "d", "e"), "E\n")
					if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o644); err != nil {
						t.Fatal(err)
					}
					l := filepath.Join(dir, "l")
					if err := os.Symlink(target, l); err != nil {
						t.Fatal(err)
					}
					t.Chdir(dir)
					journal := filepath.Join(t.TempDir(), "undo.log")
					server := scriptedOllamaServer(t, []string{line, "DONE"})
					defer server.Close()
					var out, errOut bytes.Buffer
					runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)
					entry, ok, _ := undo.PeekLastJournal(journal)
					if !ok {
						// Losing the link is accepted only where the question said so.
						text, err := os.Readlink(l)
						if (err != nil || text != target) && !strings.Contains(errOut.String(), "undo will NOT") {
							t.Fatalf("nothing journaled, and the link is gone without warning: %q %v\n%s", text, err, errOut.String())
						}
						return
					}
					res := undo.ApplySafely(entry)
					if res.Aborted || len(res.Errs) > 0 {
						t.Fatalf("undo: aborted %v, errors %v", res.Aborted, res.Errs)
					}
					if text, err := os.Readlink(l); err != nil || text != target {
						t.Errorf("l = %q %v, want a link to %q\n%s", text, err, target, errOut.String())
					}
					// Read by name: reading the whole folder would wait on the pipe.
					for name, want := range map[string]string{"b": "B\n", "d/e": "E\n"} {
						if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
							t.Errorf("after undo %s = %q %v, want %q", name, got, err, want)
						}
					}
				})
			}
		}
	}
}
