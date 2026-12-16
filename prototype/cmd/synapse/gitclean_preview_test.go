package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #306: saving copies before a confirmed git clean line must preview git clean
// alone. These look at the folder, not at what the code reports.

// cleanLines are confirmed lines that hold git clean. covered says undo must
// put the folder back without the question warning that it could not.
var cleanLines = []struct {
	line    string
	covered bool
}{
	{"git clean -f", true},
	{"git clean -fdx", true},
	{"git clean -fq", true},
	{"git clean -qfd", true},
	{"git clean -f --quiet", true},
	{"git clean -q -f -d -q", true},
	{"rm important; git clean -fdq", true},
	{"cd sub; git clean -f ..", true},
	{"git clean -f -- *.log u", true},
	{"rm newdir/x.log; git clean -fd", true},
	{"rm -r sub; cd sub; git clean -f", false},
	{"rm -r newdir; cd newdir; git clean -fd", false},
	{"git clean -fd; cd newdir; rm important", false},
	{"rm -r sub; cd sub/..; git clean -f", false},
	{"cd nx/..; git clean -f", false},
	{"cd locked; git clean -f", false},
	{"cd link; rm ../u; git clean -f", false},
	{"rm -rf link/; git clean -f", false},
	{"rm [!k]*; git clean -f", false},
	{"rm u; git clean -f *.log", false},
	{"git clean -f *", false},
	{"rm important; git clean -fd", true},
	{"cd sub && rm a && git clean -fdx", true},
	{"rm 'has space' && git clean -f -- u", true},
	{"rm important; python3 -c pass; git clean -f", false},
	{"rm important; eval true; git clean -f", false},
	{"rm important; bash -c true; git clean -fd", false},
	{"git clean -f && git clean -fdx", false},
	{"echo x >> ../outside; git clean -f", false},
	{"echo new > important; git clean -f", false},
	{"rm .gitignore && git clean -f", false},
	{"mv important moved; git clean -f", false},
	{"git rm -q --cached kept && git clean -f", false},
}

func put(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, p, content)
}

// cleanRepo makes a repository in a new folder, moves the test into it, and
// returns it with its parent, where a line can write outside the folder.
func cleanRepo(t *testing.T) (dir, parent string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in this environment")
	}
	t.Setenv("HOME", t.TempDir())
	parent = t.TempDir()
	dir = filepath.Join(parent, "work")
	for name, content := range map[string]string{".gitignore": "*.log\n", "kept": "kept", "sub/a": "tracked a"} {
		put(t, filepath.Join(dir, name), content)
	}
	// An empty folder the person may not enter, and a symlink to a folder.
	// git keeps neither a mode nor an empty folder, so status stays quiet.
	if err := os.Mkdir(filepath.Join(dir, "locked"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(dir, "locked"), 0o755) })
	if err := os.Symlink("sub", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "init")
	for _, name := range []string{"important", "u", "has space", "ignored.log", "sub/b", "sub/c.log", "newdir/d", "newdir/x.log"} {
		put(t, filepath.Join(dir, name), "content of "+name)
	}
	put(t, filepath.Join(parent, "outside"), "outside\n")
	t.Chdir(dir)
	return dir, parent
}

func takeTree(t *testing.T, root string) treesnap.Snapshot {
	t.Helper()
	s, err := treesnap.Take(root)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	return s
}

// digest is one hash over every path, mode and content in s outside .git,
// which git rewrites itself. It is logged for -v runs.
func digest(s treesnap.Snapshot) string {
	var lines []string
	for p, v := range s {
		if p != ".git" && p != "work/.git" && !strings.Contains("/"+p, "/.git/") {
			lines = append(lines, p+" "+v)
		}
	}
	slices.Sort(lines)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(lines, "\n"))))[:12]
}

func TestBackupAloneLeavesTheFolderAsItWas(t *testing.T) {
	for _, c := range cleanLines {
		t.Run(c.line, func(t *testing.T) {
			dir, parent := cleanRepo(t)
			before := takeTree(t, parent)
			var errOut bytes.Buffer
			backupBeforeIrreversible(context.Background(), c.line, dir, &errOut)
			after := takeTree(t, parent)
			t.Logf("folder before %s, after Backup alone %s", digest(before), digest(after))
			if d := treesnap.Diff(before, after); len(d) != 0 {
				t.Errorf("Backup alone changed the folder: %v", d)
			}
		})
	}
}

func TestConfirmedGitCleanLineIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, c := range cleanLines {
		t.Run(c.line, func(t *testing.T) {
			dir, parent := cleanRepo(t)
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			before := takeTree(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{c.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)

			warned := strings.Contains(errOut.String(), "undo will NOT")
			if c.covered == warned {
				t.Errorf("warned = %v, want %v:\n%s", warned, !c.covered, errOut.String())
			}
			if strings.Contains(c.line, ">>") {
				if got := readFile(t, filepath.Join(parent, "outside")); got != "outside\nx\n" {
					t.Errorf("outside = %q, want the line to have run exactly once", got)
				}
			}
			// #306: a file the line overwrites and git clean then removes came
			// back with the new content. Its content is compared even though
			// the line is warned about.
			overwrites := strings.HasPrefix(c.line, "echo new > ")
			if warned && !overwrites {
				return
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			after := takeTree(t, dir)
			t.Logf("folder before %s, after undo %s", digest(before), digest(after))
			if d := treesnap.Diff(before, after); len(d) != 0 {
				// .git/index is rewritten by git itself, never the person's work.
				for _, p := range d {
					if !strings.Contains(p, " .git") || strings.Contains(p, ".gitignore") {
						t.Errorf("after undo the folder differs: %v", d)
						break
					}
				}
			}
		})
	}
}
