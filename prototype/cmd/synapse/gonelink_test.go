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

// #474: a link that is on disk when the line is analysed, removed or moved away by
// the line, and its name then used again. The disk still leads from that name to the
// link's target, so a path below it was recorded as a file the line never reaches,
// and the file it did reach, or the one behind the old link, was lost. Each line
// either asks (declined, nothing changes) or is undone to the byte. A real command
// runs each line, in a throwaway folder.
func TestNameOfARemovedLinkIsAskedOrUndone(t *testing.T) {
	rows := []string{
		"rm ld && mkdir ld && touch ld/a.txt && mv ld/a.txt moved.txt && rm real/a.txt",
		"mv ld keep && mkdir ld && touch ld/a.txt && rm ld/a.txt && echo z > real/a.txt",
		"rm ld && mkdir ld && ln src.txt ld/a.txt && mv ld/a.txt real/a.txt",
		"rm ld && mkdir ld && ln src.txt ld/a.txt && echo z > ld/a.txt && echo y > real/a.txt",
		"rm up && mkdir up && echo z > up/../notes.txt",
		"rm ld && mkdir ld && cd ld && touch a.txt && rm a.txt && rm ../real/a.txt",
		"mv ld keep && rm keep/a.txt",
		"rm fl && touch fl && echo z > fl && rm real/a.txt",
		"rm fl && cp src.txt fl && echo z > fl",
		"rm fl && ln src.txt fl && echo z > fl",
		"rm ld && mkdir ld",
		"rm ld && ln -s src.txt ld",
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range rows {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~", ">", "to").Replace(line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never") // hermetic: no resolver process
				put(t, filepath.Join(dir, "real", "a.txt"), "R\n")
				put(t, filepath.Join(dir, "src.txt"), "S\n")
				put(t, filepath.Join(dir, "notes.txt"), "N\n")
				put(t, filepath.Join(dir, "other", "deep", "keep"), "k\n")
				for link, target := range map[string]string{"ld": "real", "fl": "real/a.txt", "up": "other/deep"} {
					if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
						t.Fatal(err)
					}
				}
				t.Chdir(dir)
				before := takeTree(t, dir)

				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(string) bool { return true } // said yes: what is promised must hold
				runLoop(context.Background(), ollama.New(server.URL), "m", "change", confirm, &out, &errOut, journal)

				if len(treesnap.Diff(before, takeTree(t, dir))) == 0 {
					t.Fatalf("the line did not run:\n%s", errOut.String())
				}
				if strings.Contains(errOut.String(), "undo will NOT") {
					return // asked about, with the warning: nothing is promised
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
