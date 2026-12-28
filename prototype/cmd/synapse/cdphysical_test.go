package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #457: cd -P leaves the shell in the folder a link leads to, so a later ".."
// climbs from there. The analysis kept the path as written, looked for the file
// or the repository in the wrong folder, and ran lines that could not be undone
// without asking. Every line must either be undone exactly or make the line ask.
//
// P stands for the folder that holds the repository: "work" is the repository,
// "L" links to work/sub from outside it, "D" links to plain/deep, a folder in no
// repository.
var cdPhysicalLines = []string{
	"cd -P P/L && cd .. && git reset -q --hard",
	"cd -P P/L && cd .. && git checkout -q -f",
	"cd -P P/L && cd .. && git stash -q",
	"cd -P P/L && cd .. && rm z.txt",
	"cd -P P/L && cd .. && echo n > z.txt",
	"cd -P P/D && cd .. && echo n > x",
	// The last of -L and -P wins.
	"cd -L -P P/L && cd .. && rm z.txt",
	"cd -LP P/L && cd .. && rm z.txt",
	"cd -P -L P/L && cd .. && rm z.txt",
	"cd -PL P/L && cd .. && rm z.txt",
	// The line changes what is on the way, so the disk no longer says where it goes.
	"ln -s work P/L2 && cd -P P/L2 && git reset -q --hard",
	"rm P/L && mkdir P/L && cd -P P/L && cd .. && rm z.txt",
	"mv P/L P/L3 && ln -s work/sub P/L && cd -P P/L && cd .. && rm z.txt",
	"rm P/L && mv P/plain P/L && cd -P P/L/deep && cd .. && rm z.txt",
	"mv P/work/sub P/sub0 && ln -s ../plain P/work/sub && cd -P P/M && echo n >> x",
	// A folder the line makes, below a link.
	"cd P/L && mkdir new && cd -P new && cd ../.. && rm z.txt",
	// The issue's other lines: several -C options, cd -P .. and a link the line
	// made. git takes each -C from the folder the one before it reached.
	"git -C P/work/sub -C .. reset -q --hard",
	"git -C P/work/sub -C .. checkout -q -f",
	"git -C P/L -C .. reset -q --hard",
	"git -C P/L -C ../ stash -q",
	"cd P/L && cd -P .. && git reset -q --hard",
	"ln -s work P/L2 && git -C P/L2 checkout -q -f",
	"ln -s work P/L2 && git -C P/L2 reset -q --hard",
	"git -C P/work -C . reset -q --hard",
	"git -C P/work -C sub reset -q --hard",
	// ".." straight after a link, in the operand itself.
	"cd -P P/L/.. && rm z.txt",
	"cd -P P/L/.. && echo n > z.txt",
	"cd -P P/D/.. && rm z.txt",
	// The folder is made by the line, so the path cannot be followed on disk, and
	// read as text it names a different folder.
	"mkdir P/work/new && cd -P P/L/../new/.. && rm z.txt",
	// A folder moved into place brings a link that is not there to follow yet.
	"mv P/work/sub P/work/moved && cd -P P/work/moved/back/.. && rm z.txt",
	"mv P/work/sub P/work/moved && cd -P P/work/moved/back && cd .. && rm z.txt",
}

func TestCdPhysicalIsWhereTheShellGoes(t *testing.T) {
	for i, line := range cdPhysicalLines {
		// Numbered, since the name becomes part of a path and a line holds && and >.
		t.Run(fmt.Sprintf("line%02d", i), func(t *testing.T) {
			t.Log(line)
			dir, parent := cleanRepo(t)
			put(t, filepath.Join(dir, "kept"), "changed kept")
			put(t, filepath.Join(dir, "sub", "a"), "changed a")
			put(t, filepath.Join(dir, "u"), "untracked")
			// The same name above and below the repository's top, so the wrong folder
			// is a different file.
			put(t, filepath.Join(parent, "z.txt"), "top")
			put(t, filepath.Join(dir, "z.txt"), "in the repository")
			put(t, filepath.Join(parent, "plain", "deep", "x"), "x")
			put(t, filepath.Join(parent, "plain", "z.txt"), "plain")
			// M leads through a link inside sub, and a plain folder of the same name
			// lies elsewhere.
			put(t, filepath.Join(parent, "plain", "back", "x"), "back")
			if err := os.Symlink(filepath.Join(parent, "plain", "deep"), filepath.Join(dir, "sub", "back")); err != nil {
				t.Fatal(err)
			}
			for link, to := range map[string]string{"L": filepath.Join(dir, "sub"), "D": filepath.Join(parent, "plain", "deep"), "M": filepath.Join(dir, "sub", "back")} {
				if err := os.Symlink(to, filepath.Join(parent, link)); err != nil {
					t.Fatal(err)
				}
			}
			line := strings.ReplaceAll(line, "P/", parent+"/")
			t.Setenv("SYNAPSE_ANALYSIS", "strict")
			before := takeTree(t, parent)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
			if strings.Contains(out.String(), "not run:") {
				t.Fatalf("the line did not run, so it proves nothing:\n%s", out.String())
			}
			if strings.Contains(errOut.String(), "undo will NOT") {
				return // the line asked first, which is allowed
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
			}
			var lost []string
			for _, p := range treesnap.Diff(before, takeTree(t, parent)) {
				// A repository's own folder changes as git runs, and undo restores the
				// files, not git's records of them.
				if !strings.Contains(p, "work/.git") {
					lost = append(lost, p)
				}
			}
			if len(lost) != 0 {
				t.Errorf("not warned, and after undo the folder differs: %q\n%s", lost, errOut.String())
			}
		})
	}
}
