package precapture

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"synapseos/internal/executor"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// A folder change the plan does not follow used to leave rm's file unsaved: the
// plan took rm a to be the file in the starting folder, and the shell removed
// the one in sub (#461). Each line here is run in a real shell on a real tree,
// then undone. A line the plan says it covers must come back whole, and one it
// cannot follow must be reported before it runs, never covered by a guess.
func TestFolderChangesAreFollowedOrReported(t *testing.T) {
	for _, tc := range []struct {
		line    string
		covered bool
	}{
		// Followed: the same folder as the shell reaches.
		{"cd -- sub; rm a", true},
		{"cd -P sub; rm a", true},
		{"cd -L sub; rm a", true},
		{"command -p cd sub; rm a", true},
		{"command -- cd sub; rm a", true},
		{"builtin -- cd sub; rm a", true},
		{"cd sub && cd .. ; rm a", true},
		{"cd sub; cd ..; rm a", true},
		{"command rm sub/a", true},
		{"! cd sub; rm a", true},
		{"cd sub & rm a", true},   // the cd is in a shell of its own
		{"pushd sub; rm a", true}, // one folder named: followed as cd is

		// Not followed, so reported before running.
		{"eval cd sub; rm a", false},
		{"d=cd; $d sub; rm a", false},
		{"for i in 1 2; do rm a; cd sub; done", false},
		{"case x in x) cd sub;; y) cd ..;; esac; rm a", false},
		{"if true; then cd sub; else cd ..; fi; rm a", false},
		{"while rm a; do cd sub; done", false},
		{"popd; rm a", false},
		{"source ./x.sh; rm a", false},
		{". ./x.sh; rm a", false},
		{"command -v cd; rm a", false},
		{"command $c sub; rm a", false},
		{"CDPATH=. cd sub; rm a", false},
		{"true || cd sub; rm a", false},
		{"test -e a && cd sub; rm a", false},
		{"cd sub > /nonexistent/out; rm a", false},
		{"f() { cd sub; }; f; rm a", false},
		{"\\cd sub; rm a", false},
	} {
		t.Run(tc.line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			wd := t.TempDir()
			for _, f := range []string{"a", "sub/a", "x.sh"} {
				p := filepath.Join(wd, f)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("content of "+f), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := Covered(tc.line, wd); got != tc.covered {
				t.Fatalf("Covered = %v, want %v", got, tc.covered)
			}
			if !tc.covered {
				return
			}
			run := func(ctx context.Context, dir, line string) executor.Result {
				return executor.RunIn(ctx, dir, line)
			}
			before, err := treesnap.Take(wd)
			if err != nil {
				t.Fatal(err)
			}
			_, trashed, _, _ := Backup(context.Background(), tc.line, wd, io.Discard, run)
			run(context.Background(), wd, tc.line)
			mid, err := treesnap.Take(wd)
			if err != nil {
				t.Fatal(err)
			}
			if len(treesnap.Diff(before, mid)) == 0 {
				t.Fatal("the line removed nothing, so the check below proves nothing")
			}
			if errs := undo.Apply(undo.Entry{Command: tc.line, Dir: wd, Trashed: trashed}); len(errs) > 0 {
				t.Fatal(errs)
			}
			after, err := treesnap.Take(wd)
			if err != nil {
				t.Fatal(err)
			}
			if d := treesnap.Diff(before, after); len(d) > 0 {
				t.Errorf("not restored: %v", d)
			}
		})
	}
}

// Where a folder change may or may not have happened, git clean is previewed
// from every folder the line reaches, so what it removes in any of them is
// saved (#542).
func TestGitCleanIsPreviewedFromEveryFolderReached(t *testing.T) {
	wd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(wd, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan := planClean("{ if true; then cd sub; fi; git clean -fdx; }", wd)
	var dirs []string
	for _, p := range plan.previews {
		dirs = append(dirs, p.dir)
	}
	if want := []string{wd, filepath.Join(wd, "sub")}; !slices.Equal(dirs, want) || plan.complete {
		t.Fatalf("previews in %v, complete %v, want %v and not complete", dirs, plan.complete, want)
	}
}
