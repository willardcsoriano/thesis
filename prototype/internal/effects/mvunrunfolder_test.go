package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// #604: a move onto a name whose mkdir is behind a condition goes inside the folder or
// takes its name, and which is not known beforehand. Undo took the second for the first
// and removed the source.
func TestMoveOntoFolderMadeOnlyOnAConditionAsks(t *testing.T) {
	ask := []string{
		"false && mkdir new; mv e new",
		"test -e nope && mkdir new; mv e new",
		"false && mkdir new; mv e/keep new",
		"true || mkdir new; mv e new",
		"if false; then mkdir new; fi; mv e new",
		"if true; then :; else mkdir new; fi; mv e new",
		"if false; then :; elif false; then mkdir new; fi; mv e new",
		"while false; do mkdir new; done; mv e new",
		"for d in $(cat list); do mkdir new; done; mv e new",
		"case x in y) mkdir new;; esac; mv e new",
		"false && { mkdir new; }; mv e new",
		"false && (mkdir new); mv e new",
		"false && mkdir -p new/sub; mv e new",
		"false && mkdir a && mkdir new; mv e new",
		"false && mkdir new; false && mkdir -p new; mv e new",
		"mkdir n && { false && mkdir n/new; }; mv n m; mv e m/new",
		"false && mkdir new; ln e/keep new",
		"false && mkdir new; ln -s ../e new",
		"false && mkdir new; cp -s $PWD/e/keep new",
		// The mkdir runs and fails, or only prints.
		"mkdir -q new; mv e/keep new",
		"mkdir -m zzz new; mv e/keep new",
		"mkdir -m 999 new; mv e new",
		"mkdir -m 755 -m '' new; mv e new",
		"mkdir --mode=rwx new; mv e new",
		"mkdir -p -m zzz new; mv e new",
		"false && mkdir new; mkdir -p -m zzz new; mv e new",
		"mkdir --help new; mv e new",
		"mkdir --version new; mv e new",
		"mkdir a/new; mkdir a; mv e a/new",
	}
	// The folder is made whenever the move runs, or was there before the line, or the
	// move goes inside it either way.
	run := []string{
		"mkdir new; mv e new",
		"mkdir new && mv e new",
		"mkdir -p new && mv e new",
		"false && touch new; mv e new",
		"false && mkdir new; mkdir -p new && mv e new",
		"false && mkdir -p new/sub; mkdir -p new/other && mv e new",
		"test -d e && mkdir new && mv e new",
		"[ -d out ] || mkdir out; mv e/keep out/",
		"[ -d there ] || mkdir there; mv e there",
		"false && mkdir new; mv e/keep e/more there",
		"false && mkdir other; mv e new",
		"mkdir -m 755 new; mv e new",
		"mkdir -m u=rwx,go= new; mv e new",
		"mkdir --mode 0700 -v new; mv e new",
		"mkdir -pv new && mv e new",
		"mkdir a && mkdir a/new && mv e a/new",
		"mkdir -p a/b; mkdir a/b/new; mv e a/b/new",
		"mkdir there/new; mv e there/new",
	}
	for _, policy := range []string{"strict", "capture"} {
		for _, rows := range []struct {
			lines []string
			asks  bool
		}{{ask, true}, {run, false}} {
			for _, line := range rows.lines {
				t.Run(policy+"/"+line, func(t *testing.T) {
					t.Setenv("SYNAPSE_ANALYSIS", policy)
					wd := t.TempDir()
					for _, f := range []string{"e/keep", "e/more", "there/x", "list"} {
						p := filepath.Join(wd, f)
						if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(p, []byte("MINE\n"), 0o644); err != nil {
							t.Fatal(err)
						}
					}
					v := analyze(t, wd, line, false).Verdict()
					asked := v.Class != Recoverable && v.Class != RecoverableWithCapture
					if asked != rows.asks {
						t.Errorf("asked = %v, want %v: %+v", asked, rows.asks, v)
					}
				})
			}
		}
	}
}
