package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// stagedRepo is a repository at dir holding work in its index: f, g and sub/f are
// committed, then changed and staged, then changed again.
func stagedRepo(t *testing.T, dir string) {
	t.Helper()
	files := []string{"f", "g", filepath.Join("sub", "f")}
	write := func(s string) {
		for _, f := range files {
			put(t, filepath.Join(dir, f), s)
		}
	}
	write("committed\n")
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "one")
	write("committed\nstaged\n")
	runGit(t, dir, "add", ".")
	write("committed\nstaged\nunstaged\n")
}

// A line can put a repository where git will look before git changes its index,
// or take away the one that is there. The index copy is taken before the line
// runs, so it is not of that repository: each line is asked about, or undo gives
// every repository its index back (#432). Every line runs twice, from the folder
// itself and from a link to it: the two spell the same paths differently.
func TestIndexLinesOnARepositoryTheLineBringsAreUndoneOrSaidNotToBe(t *testing.T) {
	// The folder the line runs in is no repository and holds the repository o.
	plain := []string{
		"mv o/.git o/f . && git add f",
		"ln -s o/.git .git && git add -A",
		"ln -s o/.git .git && git stage -A",
		"mv o p && git -C p add f",
		"mv o p && git -C p add -A",
		"mv o p && git -C p add -u",
		"mv -T o p && git -C p add .",
		"mv o p && cd p && git add f",
		"mv o/.git . && git add -A",
		"mkdir w && mv o w/ && git -C w/o add f",
		"mv o p && git -C p/sub add f",
		"mv o p && git -C p mv g h",
		"mv o p && git -C p stage f",
		"mv o p; git -C p stage f",
		"mv o p && git -C p rm -qf --cached f",
		"echo 'gitdir: o/.git' > .git && git add -A",
		"mv o p || true && git -C p add f",
		"test -d o && mv o p; git -C p add f",
		"if test -d o; then mv o p; fi; git -C p add f",
		"mkdir w && ln -s w L && mv o L/p && git -C L/p add f",
		"mv o p && mv p q && git -C q add f",
		"ln o/.git/index keep2 && mv o p && git -C p add f",
		"mkdir -p p/.git && mv o/.git/* p/.git/ && git -C p add f",
		"mkdir -p p/.git && mv o/.git/HEAD o/.git/config o/.git/index o/.git/objects o/.git/refs p/.git/ && git -C p add -A",
		"mkdir -p p/.git && ln -s ../../o/.git/HEAD ../../o/.git/config ../../o/.git/index ../../o/.git/objects ../../o/.git/refs p/.git/ && echo more > p/f && git -C p add f",
		"git init -q p && ln -sf ../../o/.git/index p/.git/index && ln -s ../../o/.git/objects/* p/.git/objects/ && echo more > p/f && git -C p add f",
		"ln -s o p && git -C p add f",
		"ln -s o p; git -C p add -A",
		"ln -sfn o p && git -C p add -u",
		"ln -s \"$PWD/o\" p && git -C p add f",
		"ln -s \"$(pwd -P)/o\" p && git -C p add f",
		"ln -s o p && git -C p stage f",
		"ln -s o p && git -C p mv g h",
		"ln -s o p && git -C p rm -qf --cached f",
		"ln -s o p && cd p && git add f",
		"ln -s o p && git -C p/sub add ../f",
		"mkdir w && ln -s ../o w/p && git -C w/p add f",
		// d is a link to y that was there before the line.
		"mv y gone && ln -s o y && git -C d add f",
		// The line re-points d, or a link on the way to it, so git goes where d
		// led to nowhere when the line was read.
		"ln -sfn o d && git -C d add f",
		"ln -sfn o d && git -C d add -A",
		"ln -sfn o d && git -C d mv g h",
		"ln -sfn o d && git -C d stage f",
		"ln -sfn o d; git -C d stage -A",
		"ln -sfn o d && git -C d rm -qf --cached f",
		"ln -sfn o d && git -C d/. add f",
		"ln -sfn o d && git -C d/sub add ../f",
		"ln -sfn o d && git -C e add f",
		"ln -sfn o d && cd d && git add f",
		"rm d && ln -s o d && git -C d add f",
		"rm d && ln -s o d && git -C d stage f",
		"ln -s o x && mv -T x d && git -C d add f",
		"rm d && mv o d && git -C d add f",
		// q leads to p, which is not there until the line makes it.
		"ln -s o p && git -C q add f",
		"ln -s o p && git -C q/. add f",
		"ln -s o p; git -C q add -A",
		"ln -s o p && git -C q mv g h",
		"ln -s o p && git -C q stage f",
		"ln -s o p && git -C q rm -qf --cached f",
		"mv o p && git -C q add f",
	}
	// The folder the line runs in is a repository of its own, which holds the
	// repository n; o is beside it.
	outer := []string{
		"mv ../o p && git -C p add f",
		"mv ../o/.git ../o/f sub/ && git -C sub add f",
		"mv .git ../kept && mv ../o/.git . && git add -A",
		"mv n/.git ../kept && git -C n add f",
		"mv n/.git ../kept && git -C n stage -A",
		"ln -s n p && git -C p add f",
		"ln -s ../o p && git -C p add -A",
	}
	// A loop's condition runs again in what the body left behind (#569), so the second
	// time git changes the index of a repository it did not reach the first time. A
	// capture run can keep these, so they run in that mode too.
	loops := []string{
		"until git add f; do cd o; done",
		"while ! git add f; do cd o; done",
		"until git add f; do pushd o; done",
		"d=y; until git -C $d add f; do d=o; done",
		"until git -C p add -A; do ln -s o p; done",
		"until git -C p mv g h; do ln -s o p; done",
		"until git -C p add f; do ln -s o p; done",
		"while ! git -C p add f; do ln -s o p; done",
		"test -e p && echo there; until git -C p add f; do ln -s o p; done",
		"until git -C p add f; do mv o p; done",
		"until git -C p stage f; do ln -s o p; done",
		"until git -C p rm -qf --cached f; do ln -s o p; done",
		"until git -C d add f; do ln -sfn o d; done",
		"while ! git -C d add f; do ln -sfn o d; done",
	}
	run := func(t *testing.T, mode, line string, inRepo, linked bool) {
		base := filepath.Join(t.TempDir(), "base")
		t.Setenv("HOME", t.TempDir())
		work := filepath.Join(base, "work")
		put(t, filepath.Join(work, "keep"), "k\n")
		o := filepath.Join(work, "o")
		repos := []string{}
		if inRepo {
			o = filepath.Join(base, "o")
			stagedRepo(t, work)
			stagedRepo(t, filepath.Join(work, "n"))
			repos = append(repos, work, filepath.Join(work, "n"))
		}
		stagedRepo(t, o)
		repos = append(repos, o)
		if err := os.Mkdir(filepath.Join(work, "y"), 0o755); err != nil {
			t.Fatal(err)
		}
		for name, to := range map[string]string{"d": "y", "e": "d", "q": "p"} {
			if err := os.Symlink(to, filepath.Join(work, name)); err != nil {
				t.Fatal(err)
			}
		}
		from := work
		if linked {
			from = filepath.Join(t.TempDir(), "session")
			if err := os.Symlink(work, from); err != nil {
				t.Fatal(err)
			}
		}
		t.Chdir(from)
		staged := func() string {
			var b strings.Builder
			for _, r := range repos {
				b.WriteString(r + "\n" + gitState(t, r))
			}
			return b.String()
		}
		t.Setenv("SYNAPSE_ANALYSIS", mode)
		before := staged()
		journal := filepath.Join(t.TempDir(), "undo.log")
		server := scriptedOllamaServer(t, []string{line, "DONE"})
		defer server.Close()
		var out, errOut bytes.Buffer
		runLoop(context.Background(), ollama.New(server.URL), "m", "tidy up", func(string) bool { return true }, &out, &errOut, journal)
		if strings.Contains(errOut.String(), "undo will NOT") {
			return
		}
		entry, ok, err := undo.PeekLastJournal(journal)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			if res := undo.ApplySafely(entry); len(res.Errs) != 0 {
				t.Errorf("undo errors: %v", res.Errs)
			}
		}
		if _, err := os.Stat(filepath.Join(o, ".git")); err != nil {
			t.Fatalf("not warned, and undo did not put the repository back: %v\n%s", err, errOut.String())
		}
		if after := staged(); after != before {
			t.Errorf("not warned, and after undo git shows something else\nbefore:\n%s\nafter:\n%s", before, after)
		}
	}
	for _, linked := range []bool{false, true} {
		name := map[bool]string{false: "direct", true: "linked"}[linked]
		t.Run(name, func(t *testing.T) {
			for _, line := range plain {
				t.Run(line, func(t *testing.T) { run(t, "strict", line, false, linked) })
			}
			for _, line := range outer {
				t.Run(line, func(t *testing.T) { run(t, "strict", line, true, linked) })
			}
			for _, mode := range []string{"strict", "capture"} {
				for _, line := range loops {
					t.Run(mode+" "+line, func(t *testing.T) { run(t, mode, line, false, linked) })
				}
			}
		})
	}
}
