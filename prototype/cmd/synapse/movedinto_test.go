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

// #559: a file the line moves into a folder it has renamed, then changed by a
// later part. The move is known under the folder's new name, so the later write
// or removal must be read as destroying what the move put there. Each line is
// confirmed, then undone, and the tree must come back exactly.
var movedIntoRenamedLines = []string{
	// runs without asking and loses the file on 9f2b770b
	"mv other m && mv a.txt m/d ; echo y > m/d",
	"mv other m && mv a.txt m/d ; echo y >> m/d",
	"mv other m && mv a.txt m/d ; mv keep.txt m/d",
	"mv other m && mv a.txt m/d ; cp keep.txt m/d",
	"mv dist dist.old && mv a.txt dist.old/notes ; echo y > dist.old/notes",
	"mv dist dist.old && mv a.txt dist.old/notes && mkdir dist && cp keep.txt dist.old/notes",
	"mv other m && mv a.txt m/d && mkdir other && cp keep.txt m/d",
	"mv other m && mv a.txt m/d && mv b.txt other && echo y >> m/d",
	"mv sub m ; mv m/d/g m/ ; echo y > m/g",
	// asks with no warning and loses the file
	"mv other m && mv a.txt m/d ; rm m/d",
	"mv other m && mv a.txt m/d\nrm m/d",
	"mv other m && mv a.txt m/d || true ; rm m/d",
	"mv other m && mv a.txt m/d ; truncate -s 0 m/d",
	"mv other m && mv a.txt m/d ; sed -i 's/A/x/' m/d",
	"mv other m && mv a.txt m/ ; rm m/a.txt",
	"mv sub/d n && mv keep.txt n/ ; echo done ; rm n/keep.txt",
	"mv sub m ; mv m/d/g m/ ; rm m/g",
	"mv dist dist.old && mv a.txt dist.old/notes && mkdir dist && rm dist.old/notes",
	"mv sub m && mv m/d/g m/ && mkdir sub && rm m/g",
	"mv other m && mv a.txt m/d && mkdir other && rm m/d",
	"mv other m && mv a.txt m/d && mv b.txt other && rm m/d",
	// the same line with && only
	"mv other m && mv a.txt m/d && echo y > m/d",
	"mv other m && mv a.txt m/d && echo y >> m/d",
	"mv other m && mv a.txt m/d && rm m/d",
	"mv sub m && mv m/d/g m/ && rm m/g",
	"mv other m && mv a.txt m/d ; rm -r m",
	// the folder renamed again after the move into it
	"mv other m && mv a.txt m/d && mv m n && echo y > n/d",
	"mv other m && mv a.txt m/d && mv m n ; echo y >> n/d",
	"mv other m && mv a.txt m/d && mv m n && rm n/d",
	"mv other m && mv a.txt m/d && mv m n && rm -r n",
	"mv other m ; mv a.txt m/d ; mv m n ; truncate -s 0 n/d",
	// a moved-in folder, and a folder inside the renamed one
	"mv sub m && mv other m/o ; echo y > m/o/g",
	"mv sub m && mv a.txt m/d/a ; echo y > m/d/a",
	"mv sub m && mv dist m/d/ ; rm m/d/dist/x",
	"mv sub m && mv dist m/d/ ; mv keep.txt m/d/dist/x",
	// the folder removed, or the moved file moved on
	"mv other m && mv a.txt m/d ; rm -rf m ; mkdir m ; echo y > m/d",
	"mv other m && mv a.txt m/d && mv m/d z ; echo y > z",
	"mv other m && mv a.txt m/d ; mv m/d a.txt ; echo y >> a.txt",
	// found by probing the renamed-again shapes
	"mv other m && mv a.txt m/d && mv m n && mv n/d z",
	"mv other m && mv a.txt m/d && mv m n && mv n/d n/e && echo y > n/e",
	"mv other m && mv a.txt m/d && mv m/d m/e && mv m n && echo y > n/e",
	"mv other m && mv a.txt m/d && mv m n && cp n/d z && echo y > n/d",
	"mv other m && mv a.txt m/d && mv keep.txt m/d && mv m n && rm n/d",
	"mv other m && mv a.txt m/d && mv m n && mv n z && rm z/d",
	"mv other m && mv a.txt m/d && mv m n && mv n z && echo y > z/d",
	"mv other m && mv a.txt m/d && mv m n && rm -r n && echo y > b.txt",
	"mv dist m && mv sub n && mv a.txt m/q && mv m n/ && echo y > n/m/q",
	"mv sub m && mv m/d/g m/ && mv m n && rm n/g",
	"mv sub m && mv m/d/g m/ && mv m n && echo y > n/g",
	"mv sub m && mv m/d/g m/ && mv m n ; cp keep.txt n/g",
	"false && mv sub m ; mv a.txt sub/x ; rm sub/x",
	// a folder moved into the renamed folder, and names a move emptied there
	"mv other m && mv sub m/s && mkdir other ; mv a.txt m/s",
	"mv other m && mv sub m/s && mkdir other ; mv a.txt m/s && rm m/s/a.txt",
	"mv other m && mv sub m/s && mkdir other && mv a.txt m/s && echo y > m/s/a.txt",
	"mv other m && mv sub m/s && mkdir other ; cp keep.txt m/s/",
	"mv other m && mv sub m/s && mv m/s z && mv m n && mv a.txt n/s",
	"mv other m && mv sub m/s && mv m/s z && mv m n && mv a.txt n/s && rm n/s",
	"mv other m && mv a.txt m/d && mv m n && mkdir m && touch m/d",
}

// movedIntoAskedLines are the lines that ask and warn that undo cannot restore
// them; every other line runs and is undone exactly.
var movedIntoAskedLines = map[string]bool{
	"mv other m && mv sub m/s && mv m/s z && mv m n && mv a.txt n/s":           true,
	"mv other m && mv sub m/s && mv m/s z && mv m n && mv a.txt n/s && rm n/s": true,
	"mv other m && mv a.txt m/d && mv m n && mkdir m && touch m/d":             true,
}

func TestMovedIntoRenamedFolderIsUndone(t *testing.T) {
	for _, policy := range []string{"strict", "capture"} {
		for _, line := range movedIntoRenamedLines {
			t.Run(policy+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				dir := filepath.Join(t.TempDir(), "work")
				for name, content := range map[string]string{"a.txt": "A\n", "keep.txt": "K\n", "b.txt": "B\n", "sub/f": "SF\n", "sub/d/g": "SDG\n", "other/g": "OG\n", "other/f": "OF\n", "dist/x": "D\n"} {
					put(t, filepath.Join(dir, name), content)
				}
				t.Chdir(dir)
				before := treeWithModes(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

				if treeEqual(before, treeWithModes(t, dir)) {
					t.Fatalf("the line did nothing:\n%s", errOut.String())
				}
				asked := strings.Contains(errOut.String(), "undo will NOT")
				if want := movedIntoAskedLines[line] || movedIntoRemadeLines[line]; asked != want {
					t.Fatalf("asked with the warning: %v, want %v:\n%s", asked, want, errOut.String())
				}
				if asked && !movedIntoRemadeLines[line] {
					return
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("the tree changed and there is no journal entry: %v\n%s", err, errOut.String())
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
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
			})
		}
	}
}

// movedIntoRemadeLines ask because they make again a name they removed or moved
// away (#552). The plan is still captured, so an approved one is undone exactly.
var movedIntoRemadeLines = map[string]bool{
	"mv dist dist.old && mv a.txt dist.old/notes && mkdir dist && cp keep.txt dist.old/notes": true,
	"mv other m && mv a.txt m/d && mkdir other && cp keep.txt m/d":                            true,
	"mv other m && mv a.txt m/d && mv b.txt other && echo y >> m/d":                           true,
	"mv dist dist.old && mv a.txt dist.old/notes && mkdir dist && rm dist.old/notes":          true,
	"mv sub m && mv m/d/g m/ && mkdir sub && rm m/g":                                          true,
	"mv other m && mv a.txt m/d && mkdir other && rm m/d":                                     true,
	"mv other m && mv a.txt m/d && mv b.txt other && rm m/d":                                  true,
	"mv other m && mv a.txt m/d ; rm -rf m ; mkdir m ; echo y > m/d":                          true,
	"mv other m && mv a.txt m/d ; mv m/d a.txt ; echo y >> a.txt":                             true,
	"false && mv sub m ; mv a.txt sub/x ; rm sub/x":                                           true,
	"mv other m && mv sub m/s && mkdir other ; mv a.txt m/s":                                  true,
	"mv other m && mv sub m/s && mkdir other ; mv a.txt m/s && rm m/s/a.txt":                  true,
	"mv other m && mv sub m/s && mkdir other && mv a.txt m/s && echo y > m/s/a.txt":           true,
	"mv other m && mv sub m/s && mkdir other ; cp keep.txt m/s/":                              true,
}
