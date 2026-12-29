package main

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #604: a move onto a name whose mkdir is behind a condition that did not hold takes
// that name, and undo removed the moved data. A real shell runs each line.
func TestMoveOntoFolderNeverMadeIsUndoneOrSaidNotToBe(t *testing.T) {
	lines := []string{
		"false && mkdir new; mv e new",
		"test -e nope && mkdir new; mv e new",
		"false && mkdir new; mv e/keep new",
		"true || mkdir new; mv e new",
		"if false; then mkdir new; fi; mv e new",
		"while false; do mkdir new; done; mv e new",
		"case x in y) mkdir new;; esac; mv e new",
		"false && mkdir new; ln e/keep new",
		"mkdir -q new; mv e/keep new",
		"mkdir -m zzz new; mv e/keep new",
		"mkdir --help new; mv e new",
		"mkdir a/new; mkdir a; mv e a/new",
		"mkdir -m 755 new; mv e/keep new",
		"false && touch new; mv e new",
		"mkdir new && mv e new",
		"false && mkdir new; mkdir -p new && mv e new",
		"[ -d out ] || mkdir out; mv e/keep out/",
		"(false || exit 1; mkdir new); mv e new",
		"(cd nope || exit; mkdir new); mv e/keep new",
		"x=$(false || exit 1; mkdir new); mv e new",
		"(set -e; false; mkdir new); mv e new",
		"false && mkdir new; mkdir -p new < nope; mv e new",
		"false && mkdir new; (false || exit; mkdir -p new); mv e new",
		// #620: what can leave a child shell's folder unmade.
		"(exit 0; mkdir new); mv e new",
		"(mkdir new) < nope; mv e new",
		"(mkdir new > nope/x); mv e new",
		"(mkdir new < nope); mv e new",
		"(echo ${nope?}; mkdir new); mv e new",
		"(echo $((1/0)); mkdir new); mv e new",
		"set -u; (echo $nope; mkdir new); mv e new",
		"set -u; (echo \"$nope\"; mkdir new); mv e new",
		"set -u; (x=$nope cp a.txt b; mkdir new); mv e new",
		"set -u; (echo x > $nope; mkdir new); mv e new",
		"set -u; (cat <<EOF\n$nope\nEOF\nmkdir new); mv e new",
		"cp() { exit; }; (cp a.txt e/keep; mkdir new); mv e new",
		"set -e; (false; mkdir new) | cat; mv e new",
		"set -e; { (false; mkdir new); echo; } | cat; mv e new",
		"false && (mkdir new); mv e new",
		// #620 review: more ways a child shell ends before its mkdir.
		"(echo x > e/keep; mkdir new); mv e new",
		"(printf -v 'a[1/0]' x; mkdir new); mv e new",
		"(printf -v 'a[1/0]' x; mkdir new); mv a.txt new",
		"(printf -v'a[1/0]' x; mkdir new); mv a.txt new",
		"(printf -v 'a[1/0]' x; mkdir new); cp b new; mv a.txt new",
		"set -u; (printf -v 'a[nope]' x; mkdir new); mv a.txt new",
		"shopt -s failglob; (echo nomatch*; mkdir new); mv e new",
		"shopt -s failglob; (true nomatch*; mkdir new); mv a.txt new",
		"{ (printf %100000s x; mkdir new); } > >(true); mv a.txt new",
		"exec > >(true); sleep 0.2; (echo x; mkdir new); mv a.txt new",
		"ulimit -f 0; (echo x > y; mkdir new); mv a.txt new",
		"(cp ${nope?} b; mkdir new); mv e new",
		"(cp \"${nope?}\" b; mkdir new); mv e new",
		"(x=${nope?} cp a.txt b; mkdir new); mv e new",
		"(true ${nope?}; mkdir new); mv e new",
		"(true \"${nope?}\"; mkdir new); mv e new",
		// #620 review: a cp or mv that refuses or fails never makes the folder.
		"(mv .. new); mv a.txt new; mv b new",
		"(mv e e/new); mv a.txt e/new; mv b e/new",
		"(cp {-q,-r} e new); mv a.txt new; mv b new",
		"(cp e new); mv a.txt new; mv b new",
		"(cp -r -q e new); mv a.txt new; mv b new",
		"(cp -X -r e new); mv a.txt new; mv b new",
		"(cp -r --preserve=zz e new); mv a.txt new; mv b new",
		"(cp -r '-q' e new); mv a.txt new; mv b new",
		"(mv -q e new); mv a.txt new; mv b new",
		"(mv --help e new); mv a.txt new; mv b new",
		"( (mv \"--version\" e new) ); mv a.txt new; mv b new",
		// #620 review: a mkdir refused as a whole, or through a "..", makes nothing.
		"(mkdir --parents=x new); mv a.txt new; mv b new",
		"(mkdir --verbose=1 new); mv a.txt new; mv b new",
		"(mkdir --parents= new); mv a.txt new; mv b new",
		"(mkdir new --verbose=x); mv a.txt new; mv b new",
		"(mkdir x/../new); mv a.txt new; mv b new",
		"(mkdir a.txt/../new); mv a.txt new; mv b new",
		"(mkdir -v x/y/../../new); mv a.txt new; mv b new",
		"(mkdir -p a.txt/../new); mv a.txt new; mv b new",
		"(mkdir new/.); mv a.txt new; mv b new",
		"(mkdir ./new/./); mv a.txt new; mv b new",
		"(mv e x/y); mkdir x; mv a.txt x/y; mv b x/y",
		"(mv nope e new); mv a.txt new; mv b new",
		"(mv a.txt b new); mv a.txt new; mv b new",
		"(mv nope new); mv a.txt new; mv b new",
	}
	// Restored whatever the run said: these warn about the rm, and undo still has to
	// bring back what the move took into the remade folder.
	restored := []string{
		// #620: a child shell that nothing in it can end early made the folder.
		"(cp a.txt e/keep; mkdir new); mv e new",
		"(cp 'a.txt' \"e/keep\"; mkdir new); mv e new",
		"(mkdir new); mv e new",
		"( (mkdir new) ); mv e new",
		"rm -r there && mkdir there; mv e there",
		"rm -r there && mkdir -p there; mv e there",
	}
	for _, policy := range []string{"strict", "capture"} {
		for _, line := range append(lines, restored...) {
			t.Run(policy+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", policy)
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "e", "keep"), "MINE\n")
				put(t, filepath.Join(dir, "there", "x"), "MINE\n")
				put(t, filepath.Join(dir, "e", "more"), "MORE\n")
				put(t, filepath.Join(dir, "a.txt"), "A\n")
				put(t, filepath.Join(dir, "b"), "B\n")
				t.Chdir(dir)
				before := treeShape(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)

				if strings.Contains(errOut.String(), "undo will NOT") && !slices.Contains(restored, line) {
					return // asked about, with the warning: nothing is promised
				}
				changed := strings.Join(treeShape(t, dir), "\n") != strings.Join(before, "\n")
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || (!ok && changed) {
					t.Fatalf("the line changed the tree and left no journal entry: %v\n%s", err, errOut.String())
				}
				if ok {
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
				}
				if got, want := strings.Join(treeShape(t, dir), "\n"), strings.Join(before, "\n"); got != want {
					t.Errorf("tree after undo differs\nwant:\n%s\ngot:\n%s", want, got)
				}
			})
		}
	}
}
