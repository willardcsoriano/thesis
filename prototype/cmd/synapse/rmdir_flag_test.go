package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #505: `rm -d dir` removes an empty folder, and the analysis recorded no removal for
// it, so the line read as harmless and undo could not bring the folder back. Each line
// is run once approved and undone to the byte, the folder's mode included, with no
// warning that it could not be. A real command runs each line, in a throwaway folder.
func TestRmDirOfAnEmptyFolderIsUndoneOrAsked(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the folder modes this test sets")
	}
	lines := []string{
		"rm -d dir_w",
		"rm --dir dir_w",
		"rm --di dir_w",
		"rm -fd dir_w",
		"rm -df dir_w",
		"rm -rd dir_w",
		"rm -d ./dir_w",
		"rm -d -- dir_w",
		"rm -d dir_w && echo done > note.txt",
		"rm -d dir_w full_w", // full_w is not empty: it asks, and says undo may not cover it
	}
	for _, mode := range []string{"755", "555", "500"} {
		for _, policy := range []string{"strict", "capture"} {
			for _, line := range lines {
				name := policy + "/" + mode + "/" + strings.NewReplacer(" ", "_", "/", "~", "&&", "then", ">", "to").Replace(line)
				t.Run(name, func(t *testing.T) {
					dir := t.TempDir()
					t.Setenv("HOME", t.TempDir())
					t.Setenv("SYNAPSE_ANALYSIS", policy)
					t.Setenv("SYNAPSE_RESOLVE", "never")
					put(t, filepath.Join(dir, "keep", "item.txt"), "keep\n")
					put(t, filepath.Join(dir, "full_w", "inner"), "in\n")
					if err := os.Mkdir(filepath.Join(dir, "dir_w"), 0o755); err != nil {
						t.Fatal(err)
					}
					var perm os.FileMode
					switch mode {
					case "755":
						perm = 0o755
					case "555":
						perm = 0o555
					case "500":
						perm = 0o500
					}
					if err := os.Chmod(filepath.Join(dir, "dir_w"), perm); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { os.Chmod(filepath.Join(dir, "dir_w"), 0o755) })
					t.Chdir(dir)
					before := takeTree(t, dir)

					server := scriptedOllamaServer(t, []string{line, "DONE"})
					defer server.Close()
					var out, errOut bytes.Buffer
					journal := filepath.Join(t.TempDir(), "undo.log")
					// rm always asks; the person says yes, so the line runs and undo is tested.
					runLoop(context.Background(), ollama.New(server.URL), "m", "change", func(string) bool { return true }, &out, &errOut, journal)

					warned := strings.Contains(errOut.String(), "undo will NOT")
					if warned && line == "rm -d dir_w full_w" {
						return // asked, and said so: the person was told before saying yes
					}
					if warned {
						t.Fatalf("the question said undo could not bring the folder back:\n%s", errOut.String())
					}
					if len(treesnap.Diff(before, takeTree(t, dir))) == 0 {
						t.Fatalf("the line did not run:\n%s", errOut.String())
					}
					entry, ok, err := undo.PeekLastJournal(journal)
					if err != nil || !ok {
						t.Fatalf("no journal entry: ok=%v err=%v\nout=%s\nerr=%s", ok, err, out.String(), errOut.String())
					}
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
					if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
						t.Errorf("after undo the folder differs: %q\n%s", d, errOut.String())
					}
				})
			}
		}
	}
}
