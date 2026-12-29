package effects

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
		// Where the touch runs, mv does not put a folder onto the file and is refused.
		"false && touch new; mv e new",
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
		// An exit, or a failure under set -e, ends only the child shell.
		"(false || exit 1; mkdir new); mv e new",
		"(cd nope || exit; mkdir new); mv e new",
		"(cd nope || exit; mkdir new); mv e/keep new",
		"x=$(false || exit 1; mkdir new); mv e new",
		"cat <(exit; mkdir new); mv e new",
		"(exit; mkdir new); mv e new",
		"(set -e; false; mkdir new); mv e new",
		"{ exit; mkdir new; } | cat; mv e new",
		"{ exit; mkdir new; } & wait; mv e new",
		"coproc { exit; mkdir new; }; mv e new",
		"bash -c 'exit; mkdir new'; mv e new",
		// The later `mkdir -p` may not run either.
		"false && mkdir new; mkdir -p new < nope; mv e new",
		"false && mkdir new; (false || exit; mkdir -p new); mv e new",
		"false && mkdir new; (exit; mkdir -p new); mv e new",
		"false && mkdir new; for i in 1; do continue; mkdir -p new; done; mv e new",
		"false && mkdir new; timeout abc mkdir -p new; mv e new",
		"false && mkdir new; mkdir -p new && mv e new",
	}
	// The folder is made whenever the move runs, or was there before the line, or the
	// move goes inside it either way.
	run := []string{
		"mkdir new; mv e new",
		"mkdir new && mv e new",
		"mkdir -p new && mv e new",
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

// #604: `rm -r d && mkdir d` leaves a folder at d however far it gets, so a later move
// goes into it. Any other way of making it again may leave nothing there.
func TestFolderRemadeInTheSameChainTakesTheMove(t *testing.T) {
	const why = "created only if an earlier condition holds"
	into := []string{
		"rm -r there && mkdir there; mv e there",
		"rm -rf there && mkdir -p there; mv e there",
		"true && rm -r there && mkdir there; mv e there",
		"(rm -r there && mkdir there); mv e there",
		"rm -r there && mkdir -pv there && touch there/y; mv e there",
	}
	unknown := []string{
		"rm -r there && mkdir there < nope; mv e there",
		"rm -r there && mkdir -m zzz there; mv e there",
		"rm -r there && true && mkdir there; mv e there",
		"rm -r there list && mkdir there; mv e there",
		"rm -r list there && mkdir there; mv e there",
		"rm -r there && mkdir -mzzz there; mv e there",
		"false && rm -r new && mkdir new; mv e new",
		"rm -r there; false && rm -r there && mkdir there; mv e there",
		"(rm -r there && mkdir new); mv e new",
		"rm -r there && mkdir there &\nmv e there",
		"(exit; rm -r there && mkdir new); mv e new",
	}
	for _, rows := range []struct {
		lines []string
		warns bool
	}{{into, false}, {unknown, true}} {
		for _, line := range rows.lines {
			t.Run(line, func(t *testing.T) {
				wd := t.TempDir()
				for _, f := range []string{"e/keep", "there/x", "list"} {
					p := filepath.Join(wd, f)
					if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, []byte("MINE\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				got := fmt.Sprintf("%+v", analyze(t, wd, line, false).Verdict())
				if strings.Contains(got, why) != rows.warns {
					t.Errorf("warns of an unsure folder = %v, want %v: %s", !rows.warns, rows.warns, got)
				}
			})
		}
	}
}
