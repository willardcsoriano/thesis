package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// unmadeFolderLines each move files into a folder the line is to make. In the
// first group the command that makes it is refused, for a reason the analysis
// does not model, so the first move renames its file to the folder's name and
// the next writes over it. In the second the folder is made.
var unmadeFolderLines = []struct {
	line   string
	unmade bool
}{
	// cp refuses the value of an option
	{"cp -r --sparse=zzz logs new; mv a.txt new; mv b.txt new", true},
	{"cp -r --no-preserve=zzz logs new; mv a.txt new; mv b.txt new", true},
	// a wrapper refuses its own arguments
	{"env -u A=B mkdir new; mv a.txt new; mv b.txt new", true},
	{"timeout '5 ' mkdir new; mv a.txt new; mv b.txt new", true},
	{"stdbuf -o 99999999999999999999G mkdir new; mv a.txt new; mv b.txt new", true},
	// the file a redirect reads was to be made by a command that is refused
	{"touch -X s2; mkdir new < s2; mv a.txt new; mv b.txt new", true},
	{"sort -o s2 nope; mkdir new < s2; mv a.txt new; mv b.txt new", true},
	// a connection that is refused: bash's own name, which is not a file to look for
	{"mkdir new < /dev/tcp/127.0.0.1/9; mv a.txt new; mv b.txt new", true},
	// a parent that is not there, written so that it reads as there
	{"mkdir -p /proc/zz/../..$PWD/new; mv a.txt new; mv b.txt new", true},
	// three moves, a folder moved first, and a copy in place of the last move
	{"env -u A=B mkdir new; mv a.txt new; mv b.txt new; mv notes.txt new", true},
	{"env -u A=B mkdir new; mv logs new; mv a.txt new; mv b.txt new", true},
	{"env -u A=B mkdir new; mv a.txt new; cp b.txt new", true},
	{"env -u A=B mkdir new; mv a.txt new; cp b.txt new; rm b.txt", true},

	{"mkdir new; mv a.txt new; mv b.txt new", false},
	{"mkdir new && mv a.txt new && mv b.txt new", false},
	{"mkdir -p new/in; mv a.txt new/in; mv b.txt new/in", false},
	{"mkdir new; mv a.txt new; cp b.txt new", false},
	{"mkdir new; mv logs new; mv a.txt new/logs", false},
	{"mkdir new; mv a.txt new/z; mv new/z new/y", false},
}

// TestMovesIntoAFolderThatWasNotMadeAreUndone runs each line and undoes it. The
// line asks nothing, and every file is back whether or not the folder was made.
// Where it was made, undo moves the files back and sets none of them aside.
func TestMovesIntoAFolderThatWasNotMadeAreUndone(t *testing.T) {
	for _, policy := range []string{"strict", "capture"} {
		for _, tc := range unmadeFolderLines {
			t.Run(policy+"/"+tc.line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				dir := filepath.Join(t.TempDir(), "work")
				for name, content := range map[string]string{"a.txt": "A\n", "b.txt": "B\n", "notes.txt": "N\n", "logs/x": "L\n"} {
					put(t, filepath.Join(dir, name), content)
				}
				t.Chdir(dir)
				t.Setenv("PWD", dir)
				before := treeWithModes(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{tc.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

				ran := treeWithModes(t, dir)
				if treeEqual(before, ran) {
					t.Fatalf("the line did nothing:\n%s", errOut.String())
				}
				// logs, moved first, takes the name where nothing made the folder.
				folder := !tc.unmade || strings.Contains(tc.line, "mv logs new;")
				if got := strings.HasPrefix(ran["new"], "d"); got != folder {
					t.Fatalf("new is a folder: %v, want %v:\n%s", got, folder, errOut.String())
				}
				if strings.Contains(errOut.String(), "undo will NOT") {
					t.Fatalf("asked with the warning:\n%s", errOut.String())
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("the tree changed and there is no journal entry: %v\n%s", err, errOut.String())
				}
				res := undo.ApplySafely(entry)
				if res.Aborted || len(res.Errs) > 0 {
					t.Fatalf("undo: aborted %v, errors %v", res.Aborted, res.Errs)
				}
				after := treeWithModes(t, dir)
				for name, want := range before {
					if got, ok := after[name]; !ok || got != want {
						t.Errorf("%s after undo: %q (there: %v), want %q", name, got, ok, want)
					}
				}
				for name := range after {
					if _, ok := before[name]; !ok {
						t.Errorf("%s is left over after undo", name)
					}
				}
				if tc.unmade {
					return
				}
				// What cp made is set aside as before; what mv carried is not.
				for _, k := range res.Kept {
					name := filepath.Base(k.Path)
					if name == "a.txt" || name == "y" || name == "b.txt" && strings.Contains(tc.line, "mv b.txt") {
						t.Errorf("undo set aside %s, a file it only had to move back", k.Path)
					}
				}
			})
		}
	}
}
