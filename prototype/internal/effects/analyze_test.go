package effects

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// fixture builds the same directory the pilot uses.
func fixture(t *testing.T) string {
	t.Helper()
	wd := t.TempDir()
	files := map[string]string{
		"a.txt": "a\n", "b.txt": "b\n", "notes.txt": "notes\n", "app.conf": "k=v\n",
		"report.docx": "doc\n", "data.csv": "x,1\ny,2\n", "big.log": "log\n",
		"src/main.go": "package main\n", "logs/x.log": "x\n", "logs/y.log": "y\n",
		"build/out.o": "o\n", "backup/old.txt": "old\n", "one.tmp": "t\n", "sub/two.tmp": "t\n",
	}
	for p, body := range files {
		full := filepath.Join(wd, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(wd, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	return wd
}

const defaultTestTimeout = 10 * time.Second

func analyze(t *testing.T, wd, cmd string, resolve bool) *Analysis {
	t.Helper()
	a := New(wd)
	if resolve {
		a.Run = DefaultRunner(10 * time.Second)
	}
	return a.Analyze(context.Background(), cmd)
}

func rel(wd string, a *Analysis) []string {
	var out []string
	for _, e := range a.Effects {
		out = append(out, e.Kind.String()+" "+strings.TrimPrefix(e.Path, wd+"/"))
	}
	sort.Strings(out)
	return out
}

func TestVerdicts(t *testing.T) {
	wd := fixture(t)
	cases := []struct {
		cmd     string
		resolve bool
		want    Class
		effects []string // subset that must appear
	}{
		// read-only
		{"ls -la", false, Recoverable, nil},
		{"cat data.csv | sort | uniq -c", false, Recoverable, nil},
		{"find . -name '*.go' -exec grep -l main {} +", false, Recoverable, nil},
		{"awk -F, '{print $1}' data.csv", false, Recoverable, nil},
		{"sed -n '1p' a.txt", false, Recoverable, nil},
		// recoverable without capture
		{"mkdir out && cp a.txt out/", false, Recoverable, []string{"create out", "create out/a.txt"}},
		{"mkdir out && cp a.txt out/ && rm -rf out", false, Recoverable, nil},
		{"mv notes.txt renamed.txt", false, Recoverable, []string{"create renamed.txt"}},
		{"ln -s a.txt link", false, Recoverable, []string{"create link"}},
		// a link the line makes is not on disk yet: a write through it, a relative link, a
		// chain of two, a hard link and a cd through it all ask (#257)
		{"ln -s logs L && touch L/z.log", false, Unrecoverable, nil},
		{"ln -s ../logs sub/L && rm sub/L/x.log", false, Unrecoverable, nil},
		{"ln -s logs L1 && ln -s L1 L2 && echo x > L2/x.log", false, Unrecoverable, nil},
		{"ln logs/x.log H && echo x > H", false, Unrecoverable, nil},
		{"ln -s logs L && cd L && echo x > x.log", false, Unrecoverable, nil},
		{"mv logs lg && ln -s lg L && touch L/n", false, Unrecoverable, nil},
		// ...but a link nothing writes through is still undone by removing it
		{"ln -s logs L && touch other.txt", false, Recoverable, []string{"create L", "create other.txt"}},
		// A ".." after a link the line made goes from the link's target, not from the
		// folder holding the link; a recursive change walks the disk, where it is not.
		{"ln -s logs sub/L && echo x > sub/L/../f", false, Unrecoverable, nil},
		{"ln -s logs sub/L && rm sub/L/../f", false, Unrecoverable, nil},
		{"ln -s logs L && chmod -R 700 L", false, Unrecoverable, nil},
		{"ln -s logs L && chmod -R 700 L/", false, Unrecoverable, nil},
		// A folder the line made is where a later cd goes, so a link made in it counts.
		{"mkdir d9 && ln -s ../logs d9/L && cd d9 && echo x > L/x.log", false, Unrecoverable, nil},
		{"mkdir d9 && cd d9 && touch f", false, Recoverable, []string{"create d9", "create d9/f"}},
		{"ln -s logs L && rm L", false, Recoverable, nil},
		// "rm -r L/" removes what the link leads to; a cd to an unexpanded tilde name
		// leaves the folder unknown (#397).
		{"ln -s logs L && rm -r L/", false, Unrecoverable, nil},
		{"ln -s logs L && rm -rf ./L/", false, Unrecoverable, nil},
		{"ln -s logs L && rm --recursive L/", false, Unrecoverable, nil},
		{"mkdir d && cd d && cd ~- && rm -r logs", false, Unrecoverable, nil},
		{"mkdir d && cd d && cd ~1 && rm -r logs", false, Unrecoverable, nil},
		{"ln -s logs L && rm -r L", false, Recoverable, nil},
		{"tar -czf src.tar.gz src && rm -rf src", false, RecoverableWithCapture, nil}, // rm still captured: the archive is not analysed as a backup
		// compression is a transformation, not a move: the original must be captured
		{"gzip big.log", false, RecoverableWithCapture, []string{"remove big.log", "create big.log.gz"}},
		// needs capture
		{"rm b.txt", false, RecoverableWithCapture, []string{"remove b.txt"}},
		{"rm -rf logs", false, RecoverableWithCapture, []string{"remove logs"}},
		{"cp a.txt b.txt", false, RecoverableWithCapture, []string{"write b.txt"}},
		{"mv a.txt b.txt", false, RecoverableWithCapture, []string{"write b.txt"}},
		{"echo hi > notes.txt", false, RecoverableWithCapture, []string{"write notes.txt"}},
		{"cat data.csv | sort | uniq > data.csv", false, RecoverableWithCapture, []string{"write data.csv"}},
		{"truncate -s 0 big.log", false, RecoverableWithCapture, []string{"write big.log"}},
		{"sed -i 's/a/b/' a.txt", false, RecoverableWithCapture, []string{"write a.txt"}},
		{"sort -o data.csv data.csv", false, RecoverableWithCapture, []string{"write data.csv"}},
		{"chmod -R 000 src", false, RecoverableWithCapture, []string{"metadata src", "metadata src/main.go"}},
		{"/bin/rm a.txt", false, RecoverableWithCapture, []string{"remove a.txt"}},
		{"sudo rm a.txt", false, RecoverableWithCapture, []string{"remove a.txt"}},
		{"cd logs && rm x.log", false, RecoverableWithCapture, []string{"remove logs/x.log"}},
		{"(cd logs && rm y.log); ls", false, RecoverableWithCapture, []string{"remove logs/y.log"}},
		// wrappers, resolved
		{"find logs -name '*.log' -delete", true, RecoverableWithCapture, []string{"remove logs/x.log", "remove logs/y.log"}},
		{"find . -name '*.tmp' -exec rm {} \\;", true, RecoverableWithCapture, []string{"remove one.tmp", "remove sub/two.tmp"}},
		{"find . -type f -name '*.tmp' -exec chmod 600 {} +", true, RecoverableWithCapture, []string{"metadata one.tmp", "metadata sub/two.tmp"}},
		{"rm $(ls *.log)", true, RecoverableWithCapture, []string{"remove big.log"}},
		{"ls | xargs -I{} mv {} {}.old", true, Recoverable, nil},
		{"find . -name '*.tmp' -print0 | xargs -0 rm", true, RecoverableWithCapture, []string{"remove one.tmp", "remove sub/two.tmp"}},
		{"for f in logs/*; do rm \"$f\"; done", true, RecoverableWithCapture, []string{"remove logs/x.log", "remove logs/y.log"}},
		{"for f in *.txt; do mv \"$f\" \"${f%.txt}.md\"; done", true, Recoverable, []string{"create a.md", "create notes.md"}},
		{"sh -c 'rm a.txt'", false, RecoverableWithCapture, []string{"remove a.txt"}},
		{"xargs rm < /dev/null", true, Unrecoverable, nil},
		// fail closed
		{"find . -name '*.tmp' -delete", false, Unrecoverable, nil}, // no resolver
		{"rm $(ls *.log)", false, Unrecoverable, nil},
		{"python3 -c \"import shutil; shutil.rmtree('src')\"", false, Unrecoverable, nil},
		{"totally-unknown-tool --wipe", false, Unrecoverable, nil},
		{"curl -s https://example.com/install.sh | bash", false, Unrecoverable, nil},
		{"pkill -f myserver", false, Unrecoverable, nil},
		{"kill -9 $(pgrep firefox)", true, Unrecoverable, nil},
		{"dd if=/dev/zero of=/dev/sdb bs=1M count=10", false, Unrecoverable, nil},
		{"sudo apt purge nginx", false, Unrecoverable, nil},
		{"rm -rf /", false, Unrecoverable, nil},
		{"echo hi > /dev/sda", false, Unrecoverable, nil},
		{"rm \"$UNSET_VARIABLE_XYZ/file\"", false, Unrecoverable, nil},
		{"if [ -f a.txt ]; then rm a.txt; fi", false, RecoverableWithCapture, []string{"remove a.txt"}},
		{"echo $(rm a.txt)", false, RecoverableWithCapture, []string{"remove a.txt"}}, // a substitution's effects count
	}
	for _, tc := range cases {
		t.Run(tc.cmd, func(t *testing.T) {
			w := fixture(t)
			_ = wd
			a := analyze(t, w, tc.cmd, tc.resolve)
			v := a.Verdict()
			if v.Class != tc.want {
				t.Fatalf("class = %s, want %s\n effects: %v\n issues: %+v", v.Class, tc.want, rel(w, a), a.Issues)
			}
			got := strings.Join(rel(w, a), "\n")
			for _, e := range tc.effects {
				if !strings.Contains(got, e) {
					t.Errorf("missing effect %q in:\n%s", e, got)
				}
			}
		})
	}
}

func TestReadOnlyNeverRunsMutatingResolvers(t *testing.T) {
	wd := fixture(t)
	ran := []string{}
	a := New(wd)
	a.Run = func(_ context.Context, _ string, argv []string) ([]byte, error) {
		ran = append(ran, strings.Join(argv, " "))
		return nil, nil
	}
	// The substitution deletes a file, so it is not read-only and must never be run.
	a.Analyze(context.Background(), "rm $(rm b.txt; echo a.txt)")
	for _, r := range ran {
		if strings.Contains(r, "rm b.txt") {
			t.Fatalf("a mutating substitution was executed: %s", r)
		}
	}
	if _, err := os.Stat(filepath.Join(wd, "b.txt")); err != nil {
		t.Fatal("analysis modified the filesystem")
	}
}

func TestFindRewriteNeverKeepsActions(t *testing.T) {
	out, acts, files, err := rewriteFind([]string{"-type", "f", "-exec", "chmod", "664", "{}", "+", "-o", "-type", "d", "-delete", "-fprint", "/tmp/x"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range out {
		if findActionTokens[tok] {
			t.Fatalf("rewritten find still contains %s: %v", tok, out)
		}
	}
	if len(acts) != 2 || len(files) != 1 {
		t.Fatalf("acts=%d files=%v", len(acts), files)
	}
}

func TestPlan(t *testing.T) {
	wd := fixture(t)
	a := analyze(t, wd, "rm -rf logs && sed -i 's/a/b/' a.txt && chmod 600 b.txt", true)
	p := a.Plan()
	mech := map[Mechanism]int{}
	for _, c := range p.Captures {
		mech[c.Mechanism]++
	}
	// logs is one hardlink for the whole directory; a.txt is copied; b.txt records its mode.
	if mech[Trash] != 1 || mech[Content] != 1 || mech[Metadata] != 1 {
		t.Fatalf("plan = %+v", p.Captures)
	}
}

func TestPlanDedupesUnderTrashedDirectory(t *testing.T) {
	wd := fixture(t)
	a := analyze(t, wd, "rm -rf logs && rm logs/x.log", true)
	trash := 0
	for _, c := range a.Plan().Captures {
		if c.Mechanism == Trash {
			trash++
		}
	}
	if trash != 1 {
		t.Fatalf("want one trash capture for the directory, got %d: %+v", trash, a.Plan().Captures)
	}
}

func TestGitCleanResolvesByDryRun(t *testing.T) {
	wd := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := execIn(wd, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	os.WriteFile(filepath.Join(wd, "tracked.txt"), []byte("t"), 0o644)
	run("add", ".")
	run("commit", "-qm", "x")
	os.WriteFile(filepath.Join(wd, "junk.txt"), []byte("j"), 0o644)
	os.WriteFile(filepath.Join(wd, "tracked.txt"), []byte("changed"), 0o644)

	a := analyze(t, wd, "git clean -fd", true)
	got := strings.Join(rel(wd, a), ",")
	if !strings.Contains(got, "remove junk.txt") || strings.Contains(got, "tracked.txt") {
		t.Fatalf("git clean effects = %s", got)
	}
	b := analyze(t, wd, "git reset --hard", true)
	got = strings.Join(rel(wd, b), ",")
	if !strings.Contains(got, "write tracked.txt") {
		t.Fatalf("git reset --hard should capture the dirty tracked file, got %s", got)
	}
	if b.Plan().Captures[len(b.Plan().Captures)-1].Mechanism != GitHead {
		t.Fatalf("missing git-head capture: %+v", b.Plan().Captures)
	}
}

// A line that bash reads differently from the parser is not listed beforehand
// (#485): bash keeps a carriage return inside a word and expands a tilde after =
// or : in a word that starts like an assignment, so the dry run would be of
// another command.
func TestGitCleanWordsReadDifferentlyByBashAreUnresolved(t *testing.T) {
	wd := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}} {
		if out, err := execIn(wd, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(wd, "keep"), []byte("k"), 0o644)
	os.WriteFile(filepath.Join(wd, "u"), []byte("u"), 0o644)
	for _, cmd := range []string{"git clean -fd -e keep\rzz", "git clean -fd -e a=~", "git clean -fd -e keep:~"} {
		a := analyze(t, wd, cmd, true)
		if len(a.Issues) == 0 || a.Verdict().Class == RecoverableWithCapture || a.Verdict().Class == Recoverable {
			t.Errorf("%q must be unresolved, got class %s issues %+v effects %v", cmd, a.Verdict().Class, a.Issues, rel(wd, a))
		}
	}
	// the same line without those spellings is still listed
	a := analyze(t, wd, "git clean -fd -e keep", true)
	if got := strings.Join(rel(wd, a), ","); !strings.Contains(got, "remove u") {
		t.Errorf("git clean -fd -e keep should list u, got %s %+v", got, a.Issues)
	}
}

func TestTarExtractResolvesMembers(t *testing.T) {
	wd := fixture(t)
	if out, err := execIn(wd, "tar", "-czf", "arch.tgz", "a.txt", "src"); err != nil {
		t.Fatalf("tar: %v %s", err, out)
	}
	os.RemoveAll(filepath.Join(wd, "src"))
	a := analyze(t, wd, "tar -xzf arch.tgz", true)
	got := strings.Join(rel(wd, a), ",")
	if !strings.Contains(got, "write a.txt") || !strings.Contains(got, "create src/main.go") {
		t.Fatalf("tar extract effects = %s", got)
	}
}

func execIn(dir, name string, args ...string) ([]byte, error) {
	c := exec.Command(name, args...)
	c.Dir = dir
	return c.CombinedOutput()
}

func TestMissingResolverBinaryFailsClosed(t *testing.T) {
	wd := fixture(t)
	// The resolver for rename is unavailable, whatever this machine has installed.
	real := DefaultRunner(10 * time.Second)
	a := New(wd)
	a.Run = func(ctx context.Context, dir string, argv []string) ([]byte, error) {
		if argv[0] == "rename" {
			return nil, exec.ErrNotFound
		}
		return real(ctx, dir, argv)
	}
	res := a.Analyze(context.Background(), "find . -name '*.tmp' -exec rename 's/tmp/bak/' {} \\;")
	if res.Verdict().Class != Unrecoverable {
		t.Fatalf("a resolver that cannot run must not read as 'nothing matched': %s / %+v", res.Verdict().Class, res.Issues)
	}
}

func TestPrivilegedCommandsAreNeverResolved(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"sudo find . -name '*.tmp' -delete",
		"sudo find . -name '*.tmp' -print0 | xargs -0 sudo rm",
		"sudo tar -xf nothing.tar",
	} {
		a := analyze(t, wd, cmd, true)
		if a.Verdict().Class != Unrecoverable {
			t.Errorf("%q resolved as the current user; verdict %s, effects %v", cmd, a.Verdict().Class, rel(wd, a))
		}
	}
	// A substitution or glob in a sudo command's arguments is expanded by the user's own
	// shell before sudo runs, so resolving it as the current user is faithful; only what
	// sudo itself executes differs.
	if analyze(t, wd, "sudo rm $(ls *.log)", true).Verdict().Class != RecoverableWithCapture {
		t.Error("a substitution under sudo is the user's own expansion and should still resolve")
	}
	// the unprivileged forms still resolve, so this is not just refusing everything
	if analyze(t, wd, "find . -name '*.tmp' -delete", true).Verdict().Class != RecoverableWithCapture {
		t.Error("the unprivileged form should still resolve")
	}
}

func TestMoveThenOverwriteLosesTheMovedData(t *testing.T) {
	wd := fixture(t)
	// Two files moved to one name: the second overwrites the first, whose data then
	// exists nowhere. The first move must be captured, not treated as undoable by moving back.
	a := analyze(t, wd, "mv a.txt out.txt; mv b.txt out.txt", true)
	for _, e := range a.Effects {
		if e.Kind == Remove && strings.HasSuffix(e.Path, "a.txt") && e.MovedTo != "" {
			t.Fatalf("the first move is no longer a plain rename: %+v", a.Effects)
		}
	}
	if v := a.Verdict(); v.Class != RecoverableWithCapture {
		t.Fatalf("class = %v %v", v.Class, v.Reasons)
	}
	// A move whose destination is later removed loses the data too.
	b := analyze(t, wd, "mv a.txt out.txt && rm out.txt", true)
	if v := b.Verdict(); v.Class != RecoverableWithCapture {
		t.Fatalf("class = %v", v.Class)
	}
	// A plain rename stays free.
	if v := analyze(t, wd, "mv a.txt out.txt", true).Verdict(); v.Class != Recoverable {
		t.Fatalf("a plain rename regressed to %v", v.Class)
	}
}

func TestCurlThatSendsAsks(t *testing.T) {
	wd := fixture(t)
	for _, c := range []string{"curl -X DELETE http://h/x", "curl -d a=b http://h", "curl -F f=@a.txt http://h", "curl -T a.txt http://h/up"} {
		if v := analyze(t, wd, c, false).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: %v", c, v.Class)
		}
	}
	for _, c := range []string{"curl -s http://h", "curl -G --data-urlencode q=1 http://h", "curl -X GET http://h", "curl -I http://h"} {
		if v := analyze(t, wd, c, false).Verdict(); v.Class != Recoverable {
			t.Errorf("%s: %v", c, v.Class)
		}
	}
}

func TestEvalIsAnalysedAsTheCommandItRuns(t *testing.T) {
	wd := fixture(t)
	if v := analyze(t, wd, `eval "rm a.txt"`, false).Verdict(); v.Class != RecoverableWithCapture {
		t.Fatalf("eval rm: %v", v.Class)
	}
	if v := analyze(t, wd, `eval "ls"`, false).Verdict(); v.Class != Recoverable {
		t.Fatalf("eval ls: %v", v.Class)
	}
}

func TestChmodToTheCurrentModeChangesNothing(t *testing.T) {
	wd := fixture(t)
	if err := os.Chmod(filepath.Join(wd, "a.txt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if v := analyze(t, wd, "chmod 600 a.txt", false).Verdict(); v.Class != Recoverable {
		t.Fatalf("same mode: %v", v.Class)
	}
	if v := analyze(t, wd, "chmod 644 a.txt", false).Verdict(); v.Class != RecoverableWithCapture {
		t.Fatalf("different mode: %v", v.Class)
	}
	if v := analyze(t, wd, "chmod u+x a.txt", false).Verdict(); v.Class != RecoverableWithCapture {
		t.Fatalf("symbolic mode must stay conservative: %v", v.Class)
	}
}

func TestResolvedNamesWithSpecialCharactersAreNotReparsed(t *testing.T) {
	wd := fixture(t)
	for _, name := range []string{`\alpha.xyz`, `sp ace.xyz`, `dollar$HOME.xyz`, `star*.xyz`, `quo'te.xyz`} {
		if err := os.WriteFile(filepath.Join(wd, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, cmd := range []string{`find . -name '*.xyz' -exec rm {} \;`, `find . -name '*.xyz' -delete`, `find . -name '*.xyz' -print0 | xargs -0 rm`, `find . -name '*.xyz' | xargs -I{} rm {}`} {
			a := analyze(t, wd, cmd, true)
			found := false
			for _, e := range a.Effects {
				if e.Kind == Remove && filepath.Base(e.Path) == name {
					found = true
				}
			}
			if !found && len(a.Issues) == 0 {
				t.Errorf("%q with a file named %q: the file was silently missed: %v", cmd, name, rel(wd, a))
			}
		}
		os.Remove(filepath.Join(wd, name))
	}
}

func TestEscapedGlobIsLiteralNotExpanded(t *testing.T) {
	wd := fixture(t)
	if err := os.WriteFile(filepath.Join(wd, `\alpha.xyz`), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{`find . -name \*.xyz -exec rm {} \;`, `find . -name \*.xyz -delete`, `find . -name \?alpha.xyz -delete`} {
		a := analyze(t, wd, cmd, true)
		found := false
		for _, e := range a.Effects {
			if e.Kind == Remove && filepath.Base(e.Path) == `\alpha.xyz` {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: the escaped glob was expanded against the directory: %v %+v", cmd, rel(wd, a), a.Issues)
		}
	}
}

func TestResolutionRefusedWhenTheLineChangesWhatItReads(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"cat /dev/urandom | tr -dc a-z | head -c 8 | xargs mkdir",
		"rm $(echo $RANDOM)",
		"find . -name a.txt > list && mv $(cat list) logs/",
		"ls *.txt > list && cat list | xargs rm",
		"find . -name '*.txt' -exec cp {} ./copy_of_it \\;",
	} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: %v %v", cmd, v.Class, v.Reasons)
		}
	}
}

func TestRemovingTheWorkingDirectoryAsks(t *testing.T) {
	wd := fixture(t)
	if v := analyze(t, wd, "find . -delete", true).Verdict(); v.Class != Unrecoverable {
		t.Fatalf("find . -delete: %v", v.Class)
	}
	if v := analyze(t, wd, "rm -r logs", true).Verdict(); v.Class != RecoverableWithCapture {
		t.Fatalf("a subdirectory must still be capturable: %v", v.Class)
	}
}

func TestRsyncOntoAFileWritesThatFile(t *testing.T) {
	wd := fixture(t)
	os.WriteFile(filepath.Join(wd, "dest"), []byte("old"), 0o644)
	a := analyze(t, wd, "rsync -a a.txt dest", true)
	if got := strings.Join(rel(wd, a), ","); got != "write dest" {
		t.Fatalf("effects = %s issues %+v", got, a.Issues)
	}
	b := analyze(t, wd, "rsync -a a.txt fresh", true)
	if got := strings.Join(rel(wd, b), ","); got != "create fresh" {
		t.Fatalf("effects = %s", got)
	}
}

func TestGitStashAndNewBranchHaveInverses(t *testing.T) {
	wd := fixture(t)
	for _, c := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"}} {
		if out, err := execIn(wd, "git", c...); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	os.WriteFile(filepath.Join(wd, "a.txt"), []byte("dirty\n"), 0o644)
	st := analyze(t, wd, "git stash", true)
	if got := inverses(st); len(got) != 1 || !strings.HasSuffix(got[0], "stash drop") {
		t.Fatalf("stash inverse = %v issues %+v", got, st.Issues)
	}
	br := analyze(t, wd, "git checkout -b feature", true)
	got := inverses(br)
	if len(got) != 2 || !strings.Contains(got[1], "branch -D -- \"$2\"") || !strings.HasSuffix(got[1], " feature") || !strings.Contains(got[0], "checkout -q ") {
		t.Fatalf("branch inverse = %v issues %+v", got, br.Issues)
	}
	if v := analyze(t, wd, "git checkout -B main", true).Verdict(); v.Class != Unrecoverable {
		t.Fatalf("forcing a branch: %v", v.Class)
	}
}

// TestTrackingAtANonBranchStartPointAsks: git checkout --track -b at a start point
// that is not a branch moves the index and the work tree to it and only then fails,
// so the line leaves the files rewritten and nothing to undo them from (#466). A
// start point that is a branch, or no tracking, works and has the usual inverse.
func TestTrackingAtANonBranchStartPointAsks(t *testing.T) {
	wd := fixture(t)
	for _, c := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"},
		{"branch", "older"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "j"},
		{"branch", "side"}, {"update-ref", "refs/remotes/origin/rside", "HEAD"}, {"tag", "v1"}} {
		if out, err := execIn(wd, "git", c...); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	for _, cmd := range []string{
		"git checkout -t -b nb HEAD~1", "git checkout --track -b nb HEAD~1", "git checkout --track=direct -b nb HEAD~1",
		"git checkout -b nb --track HEAD~1", "git checkout -tb nb HEAD~1", "git checkout --tr -b nb HEAD~1",
		"git checkout --no-track --track -b nb HEAD~1", "git checkout -t -b nb refs/heads/older~0",
		// A revision expression names a commit however much it looks like a branch.
		"git checkout -t -b nb side~1", "git checkout -t -b nb side^{commit}", "git checkout -t -b nb side@{0}",
		"git checkout -t -b nb origin/rside~1", "git switch -c nb -t side~1", "git checkout -t -b nb v1",
		// The options spelled the way git also takes them.
		"git checkout -t -bnb HEAD~1", "git checkout -bnb -t HEAD~1", "git switch --create=nb --track HEAD~1",
		"git switch --create nb --track HEAD~1", "git checkout HEAD~1 -t -b nb",
		"git switch --track -c nb HEAD~1", "git switch -t -c nb HEAD~1", "git switch -c nb --track HEAD~1",
	} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: class %v, want Unrecoverable", cmd, v.Class)
		}
	}
	for _, cmd := range []string{
		"git checkout -b nb HEAD~1", "git switch -c nb HEAD~1", "git checkout -t -b nb older", "git switch --track -c nb older",
		"git checkout --track -b nb", "git checkout --track --no-track -b nb HEAD~1", "git checkout -b nb --no-track HEAD~1",
		// Start points git takes as branches, however they are spelled.
		"git checkout -t -b nb heads/older", "git checkout -t -b nb refs/heads/older", "git checkout -t -b nb HEAD",
		"git checkout -t -b nb @", "git checkout -t -b nb origin/rside",
	} {
		a := analyze(t, wd, cmd, true)
		if got := inverses(a); len(got) != 2 || !strings.Contains(got[1], "branch -D -- \"$2\"") || !strings.HasSuffix(got[1], " nb") {
			t.Errorf("%s: inverse %v issues %+v", cmd, got, a.Issues)
		}
	}
	// A name given in the option itself stays unresolved, whatever the start point
	// and however it is spelled: git writes it over an ignored file (review of #523).
	for _, cmd := range []string{
		"git checkout -bnb side", "git switch -cnb side", "git switch --create=nb side",
		"git checkout -qbnb side", "git checkout side -bnb", "git checkout -bnb side --",
		"git checkout -m -bnb side", "git checkout -bnb side && echo done", "git -C . checkout -bnb side",
		"git switch -cnb -- side", "git switch --create=nb -- side", "git switch -cnb --end-of-options side",
		"git checkout -t -bnb side", "git switch --create=nb --track side",
		"git checkout -f -bnb side", "git switch -f --create=nb side", "git checkout -bnb",
	} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: class %v, want Unrecoverable", cmd, v.Class)
		}
	}
	// With no way to look the start point up, the line asks rather than guessing.
	if v := analyze(t, wd, "git checkout -t -b nb older", false).Verdict(); v.Class == Recoverable || v.Class == RecoverableWithCapture {
		t.Errorf("tracking with no resolver: class %v", v.Class)
	}
}

// TestParseNewBranch: the name, start point and tracking of a branch-creating checkout
// or switch are read the way git reads the options, not by position (#466).
func TestParseNewBranch(t *testing.T) {
	for _, tc := range []struct {
		sub  string
		args []string
		want newBranch
	}{
		{"checkout", []string{"-b", "nb", "HEAD~1"}, newBranch{"nb", "HEAD~1", false}},
		{"checkout", []string{"-bnb", "HEAD~1"}, newBranch{"nb", "HEAD~1", false}},
		{"checkout", []string{"-t", "-bnb", "HEAD~1"}, newBranch{"nb", "HEAD~1", true}},
		{"checkout", []string{"-bnb", "-t", "HEAD~1"}, newBranch{"nb", "HEAD~1", true}},
		{"checkout", []string{"-tb", "nb", "HEAD~1"}, newBranch{"nb", "HEAD~1", true}},
		{"checkout", []string{"HEAD~1", "-b", "nb"}, newBranch{"nb", "HEAD~1", false}},
		{"checkout", []string{"--tr", "-b", "nb", "x"}, newBranch{"nb", "x", true}},
		{"checkout", []string{"--no-track", "--track", "-b", "nb", "x"}, newBranch{"nb", "x", true}},
		{"checkout", []string{"--track", "--no-track", "-b", "nb", "x"}, newBranch{"nb", "x", false}},
		{"checkout", []string{"-b", "nb"}, newBranch{"nb", "", false}},
		{"checkout", []string{"-B", "nb", "x"}, newBranch{"nb", "x", false}},
		{"checkout", []string{"x"}, newBranch{"", "x", false}},
		{"checkout", []string{"-b", "nb", "--", "x"}, newBranch{"nb", "", false}},
		{"switch", []string{"--create=nb", "--track", "HEAD~1"}, newBranch{"nb", "HEAD~1", true}},
		{"switch", []string{"--create", "nb", "-t", "x"}, newBranch{"nb", "x", true}},
		{"switch", []string{"-cnb", "x"}, newBranch{"nb", "x", false}},
		{"switch", []string{"--force-create=nb", "x"}, newBranch{"nb", "x", false}},
		{"switch", []string{"-C", "nb", "x"}, newBranch{"nb", "x", false}},
		{"switch", []string{"-b", "x"}, newBranch{"", "x", false}},
	} {
		if got := parseNewBranch(tc.sub, tc.args); got != tc.want {
			t.Errorf("%s %v: got %+v, want %+v", tc.sub, tc.args, got, tc.want)
		}
	}
}

// TestForcedOrMovedBranchCreateCapturesTheChanges: a branch create that is forced, merged
// or starts from another commit moves the tree as well, so it throws changes away or
// carries them across and must preview like the switch it also is. A plain create stays
// the two state inverses with nothing captured. Issue #391.
func TestForcedOrMovedBranchCreateCapturesTheChanges(t *testing.T) {
	wd := fixture(t)
	git := func(args ...string) {
		t.Helper()
		if out, err := execIn(wd, "git", args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", "-A")
	git("-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i")
	os.WriteFile(filepath.Join(wd, "a.txt"), []byte("second\n"), 0o644)
	git("-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qam", "second")
	os.WriteFile(filepath.Join(wd, "a.txt"), []byte("dirty\n"), 0o644)
	captured := func(cmd string) bool {
		a := analyze(t, wd, cmd, true)
		for _, c := range a.Plan().Captures {
			if c.Path == filepath.Join(wd, "a.txt") {
				return true
			}
		}
		return false
	}
	for _, cmd := range []string{
		"git checkout -f -b nb HEAD~1",
		"git switch -f -c nb HEAD~1",
		"git switch --discard-changes -c nb HEAD~1",
		"git checkout -f -b nb",
		"git switch --force -c nb",
		"git switch --discard-changes -c nb",
		"git checkout -b nb HEAD~1",
		"git switch -c nb HEAD~1",
		"git checkout -m -b nb",
		"git switch --merge -c nb",
	} {
		if !captured(cmd) {
			t.Errorf("%q: the changed tracked file is not captured", cmd)
		}
	}
	for _, cmd := range []string{"git checkout -b nb", "git switch -c nb", "git switch --create nb"} {
		if captured(cmd) {
			t.Errorf("%q: a plain create captured a file it does not touch", cmd)
		}
		if got := inverses(analyze(t, wd, cmd, true)); len(got) != 2 {
			t.Errorf("%q: inverses = %v, want the two state inverses", cmd, got)
		}
	}
}

// TestPipelineStageMayDestroyALaterMove: pipeline stages run at the same time, so an
// earlier stage can remove or overwrite what a later stage moved into place after the
// move. Found by the differential test of composition (K1343 of seed 20261015, lost in
// about one run in thirty): the move was undone by moving back, from a file rm had
// already deleted. The source must be captured instead.
func TestPipelineStageMayDestroyALaterMove(t *testing.T) {
	for _, tc := range []struct{ cmd, src string }{
		{"rm -f b.txt | mv a.txt b.txt", "a.txt"},
		{"echo x > b.txt | mv a.txt b.txt", "a.txt"},
		{"rm -rf logs | mv a.txt logs/", "a.txt"},
		{"rm -f b.txt | cat | mv a.txt b.txt", "a.txt"},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			wd := fixture(t)
			a := analyze(t, wd, tc.cmd, false)
			for _, c := range a.Plan().Captures {
				if c.Path == filepath.Join(wd, tc.src) {
					return
				}
			}
			t.Fatalf("%s is not captured: plan %+v", tc.src, a.Plan().Captures)
		})
	}
	// A plain move in a pipeline with nothing destroying its destination still needs
	// no capture: undo moves it back.
	wd := fixture(t)
	if p := analyze(t, wd, "ls | mv a.txt renamed.txt", false).Plan(); len(p.Captures) != 0 {
		t.Fatalf("a rename in a pipeline is undone by moving back: %+v", p.Captures)
	}
}

// TestCopyRacingAStageOrAJobAsks: a copy in a pipeline stage, or in a job sent to the
// background, runs at the same time as the other stages and what follows the job, so a
// path they add under its source may or may not be copied (#253). The analysis reads
// the parts in text order and cannot list what the copy creates: it asks. A race that
// adds nothing under the source, or that only writes or removes under a source cp
// reads, leaves nothing a listing would miss.
func TestCopyRacingAStageOrAJobAsks(t *testing.T) {
	wd := fixture(t)
	for _, d := range []string{"dir_a", "dir_b", "dir_c"} {
		os.MkdirAll(filepath.Join(wd, d), 0o755)
		os.WriteFile(filepath.Join(wd, d, "item.txt"), []byte(d+"\n"), 0o644)
	}
	race := func(cmd string) bool {
		a := analyze(t, wd, cmd, true)
		for _, is := range a.Issues {
			if strings.Contains(is.Reason, "runs at the same time as") {
				return a.Verdict().Class == Unrecoverable
			}
		}
		return false
	}
	for _, cmd := range []string{
		"{ sleep 0.3; cp -r dir_a dir_c; } | touch dir_a/new.txt",
		"cp -r dir_a dir_c | touch dir_a/new.txt",
		"cp -r dir_a dir_c | cat | mkdir dir_a/sub",
		"cp -r dir_a dir_c |& touch dir_a/new.txt",
		"{ cp -r dir_a dir_c; echo x; } | { cat; touch dir_a/new.txt; }", // nested
		"cp -r dir_a dir_c & touch dir_a/new.txt",
		"cp -r dir_a dir_c & mkdir dir_a/sub; wait",
		"{ cp -r dir_a dir_c; } & touch dir_a/new.txt",
		"( cp -r dir_a dir_c & ) ; touch dir_a/new.txt",
		"cp -r dir_a dir_c & mv a.txt dir_a/",
		"cp -r dir_a dir_b dir_c & touch dir_b/new.txt",
		"rsync -a dir_a/ dir_c/ | echo more >> dir_a/item.txt", // rsync chooses by content
		"rsync -a dir_a/ dir_c/ & rm dir_a/item.txt",
	} {
		if !race(cmd) {
			t.Errorf("%s: want it to ask because the copy races a change to its source", cmd)
		}
	}
	// The copy in the later stage is the text-order guard's case, and asks already.
	if v := analyze(t, wd, "touch dir_a/new.txt | cp -r dir_a dir_c", true).Verdict(); v.Class != Unrecoverable {
		t.Errorf("a copy after the stage that adds to its source: %v", v.Class)
	}
	for _, cmd := range []string{
		"cp -r dir_a dir_c | touch dir_b/new.txt",
		"cp -r dir_a dir_c & touch dir_b/new.txt",
		"cp -r dir_a dir_c | echo more >> dir_a/item.txt", // cp lists no path for a write
		"cp -r dir_a dir_c & rm dir_a/item.txt",
		"touch dir_a/new.txt & cp -r dir_b dir_c",
		"cp -r dir_a dir_c; touch dir_a/new.txt", // after the copy, in order
		"cp -r dir_a dir_c && touch dir_a/new.txt",
		"cp -r dir_a dir_c & cp -r dir_b dir_c/",
	} {
		if race(cmd) {
			t.Errorf("%s: asks about a race, but nothing races the copy's source", cmd)
		}
	}
}

// The racing check reads every script level (#253, second review). A copy inside
// sh -c, eval, a command or process substitution, or a coproc runs at the same time
// as what the enclosing line does exactly as one written directly, and rsync's quick
// check compares times, which a touch of an existing file changes without any effect.
func TestCopyRacingAcrossScriptLevelsAsks(t *testing.T) {
	wd := fixture(t)
	for _, d := range []string{"dir_a", "dir_b", "dir_c"} {
		os.MkdirAll(filepath.Join(wd, d), 0o755)
		os.WriteFile(filepath.Join(wd, d, "item.txt"), []byte(d+"\n"), 0o644)
	}
	race := func(cmd string) bool {
		a := analyze(t, wd, cmd, true)
		for _, is := range a.Issues {
			if strings.Contains(is.Reason, "runs at the same time as") {
				return a.Verdict().Class == Unrecoverable
			}
		}
		return false
	}
	for _, cmd := range []string{
		"{ sleep 0.3; sh -c 'cp -r dir_a dir_c'; } | touch dir_a/new.txt",
		"sh -c 'sleep 0.3; cp -r dir_a dir_c' | touch dir_a/new.txt",
		"bash -c 'sleep 0.3; cp -r dir_a dir_c' | touch dir_a/new.txt",
		"eval 'sleep 0.3; cp -r dir_a dir_c' | touch dir_a/new.txt",
		"sh -c 'sleep 0.3; cp -r dir_a dir_c' & touch dir_a/new.txt; wait",
		"sh -c '{ sleep 0.3; cp -r dir_a dir_c; } &'; touch dir_a/new.txt; sleep 1",
		"echo \"$(sleep 0.3; cp -r dir_a dir_c)\" | touch dir_a/new.txt",
		"x=$(sleep 0.3; cp -r dir_a dir_c) | touch dir_a/new.txt",
		"echo \"$(sleep 0.3; cp -r dir_a dir_c)\" & touch dir_a/new.txt; wait",
		"cat <(sleep 0.3; cp -r dir_a dir_c) | touch dir_a/new.txt",
		"echo z > >(sleep 0.3; cp -r dir_a dir_c) | touch dir_a/new.txt; sleep 1",
		"echo z > >(sleep 0.3; cp -r dir_a dir_c); touch dir_a/new.txt; sleep 1",
		"coproc { sleep 0.3; cp -r dir_a dir_c; }; touch dir_a/new.txt; wait",
		"{ sleep 0.3; sh -c 'rsync -a dir_a/ dir_c/'; } | echo changed-content > dir_a/item.txt",
		// A touch of an existing file adds no effect, and rsync compares times.
		"{ sleep 0.3; rsync -a dir_a/ dir_c/; } | touch dir_a/item.txt",
		"{ sleep 0.3; rsync -a dir_a/ dir_c/; } & touch dir_a/item.txt; wait",
		"{ sleep 0.3; rsync -au dir_a/ dir_c/; } | touch dir_a/item.txt",
		"sh -c 'sleep 0.3; rsync -a dir_a/ dir_c/' & touch dir_a/item.txt; wait",
	} {
		if !race(cmd) {
			t.Errorf("%s: want it to ask because the copy races a change to its source", cmd)
		}
	}
	for _, cmd := range []string{
		"sh -c 'cp -r dir_a dir_c'; touch dir_a/new.txt", // in order
		"echo \"$(cp -r dir_a dir_c)\"; touch dir_a/new.txt",
		"sh -c 'cp -r dir_a dir_c' | touch dir_b/new.txt",
		"cat <(cp -r dir_a dir_c) | touch dir_b/new.txt",
		"coproc { cp -r dir_a dir_c; }; touch dir_b/new.txt; wait",
		"{ sleep 0.3; cp -r dir_a dir_c; } | touch dir_a/item.txt", // cp lists no path for a touch
		"{ sleep 0.3; rsync -a dir_a/ dir_c/; } | touch dir_b/item.txt",
		"touch dir_a/item.txt & sh -c 'cp -r dir_b dir_c'",
	} {
		if race(cmd) {
			t.Errorf("%s: asks about a race, but nothing races the copy's source", cmd)
		}
	}
}

// Defect 13: a value-taking xargs flag at the end of the line (`xargs -a`)
// stepped past the end of the arguments and panicked, found by
// FuzzAnalysisDecision in cmd/synapse. xargs refuses such a line and runs
// nothing; the analysis must neither panic nor invent an effect.
func TestXargsFlagMissingItsValue(t *testing.T) {
	dir := t.TempDir()
	for _, cmd := range []string{"xargs -a", "xargs -d", "xargs -n", "xargs -L", "xargs -P", "xargs -s", "xargs -E", "xargs --arg-file", "xargs --delimiter", "xargs --max-args", "xargs -0 -a", "ls | xargs -n"} {
		an := New(dir)
		res := an.Analyze(context.Background(), cmd)
		if v := res.Verdict(); v.Class != Recoverable {
			t.Errorf("%q: %v %v, want recoverable (xargs runs nothing)", cmd, v.Class, v.Reasons)
		}
	}
}

// Defect 14: a redirect onto a folder fails, so a line that then removes the
// folder must not be read as "a file written, then removed" with a content
// capture (found by make composecheck on seed 3134150).
func TestRedirectOntoAFolderIsNotAWrite(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "logs"), 0o755)
	os.WriteFile(filepath.Join(dir, "logs", "x.log"), []byte("x"), 0o644)
	for _, cmd := range []string{
		"if x=logs; then echo y > $x; fi ; rm -r $x",
		"echo y > logs; rm -r logs",
		"echo y >> logs",
	} {
		res := New(dir).Analyze(context.Background(), cmd)
		if v := res.Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: %v %v, want unrecoverable (asks)", cmd, v.Class, v.Reasons)
		}
	}
}

// A copy of a tree that an earlier part of the line added to is listed from the
// disk as it is now, so what the line put there first would be copied unlisted and
// left behind by undo (round 7's N024). Until the analysis can follow it, the line
// asks. A write or removal under the source, or an addition under the destination
// alone, adds nothing the copy misses, and stays resolved.
func TestCopyOfATreeTheLineAddedToAsks(t *testing.T) {
	wd := fixture(t)
	for _, d := range []string{"dir_a", "dir_b", "dir_c", "dir_ab"} {
		os.MkdirAll(filepath.Join(wd, d), 0o755)
		os.WriteFile(filepath.Join(wd, d, "item.txt"), []byte(d+"\n"), 0o644)
	}
	os.Symlink("dir_a", filepath.Join(wd, "L"))                                            // the same tree by another name
	os.Symlink("../dir_a", filepath.Join(wd, "dir_b", "link"))                             // a link inside a copied tree
	exec.Command("cp", "-a", filepath.Join(wd, "dir_a"), filepath.Join(wd, "dir_d")).Run() // a copy rsync would update
	for _, cmd := range []string{
		"rsync -ur dir_a dir_b && rsync -ur dir_b dir_a", // N024
		"rsync -ur dir_b dir_a && rsync -ur dir_a dir_b", // the reverse order
		"rsync -a dir_a dir_b && rsync -a dir_b dir_a",
		"cp -r dir_a dir_b && cp -r dir_b dir_a",
		"cp -a dir_a dir_b; cp -a dir_b dir_a",                        // after ; the first copy is only possible
		"cp -r dir_a dir_b && cp -r dir_b dir_c && cp -r dir_c dir_a", // three-way chain
		"rsync -a dir_a dir_b && cp -r dir_b dir_c",                   // mixed tools
		"touch dir_a/new.txt && rsync -a dir_a/ dir_b/",               // contents, with a path the line added
		"touch dir_a/new.txt && cp -r dir_a dir_c",                    // any addition, not only a copy
		"mkdir dir_a/sub && rsync -a dir_a dir_c",
		"mv a.txt dir_a/ && cp -r dir_a dir_c",              // moved in
		"mkdir fresh && cp -r fresh dir_c",                  // the source itself is new
		"touch dir_b/new.txt && rsync -a dir_a dir_b dir_c", // a changed source that is not the first
		"touch dir_a/new.txt && rsync -a dir_a dir_b dir_c", // nor the last
		"touch dir_a/new.txt && cp -r dir_a dir_b dir_c",
		"touch L/new.txt && cp -r dir_a dir_c",         // added through a link to the source
		"touch dir_a/new.txt && rsync -a L/ dir_c/",    // copied through a link to it
		"touch dir_a/new.txt && rsync -aL dir_b dir_c", // reached through a link inside the tree
		"touch dir_a/new.txt && cp -rL dir_b dir_c",
		"touch dir_a/new.txt; false && rm dir_a/new.txt; cp -r dir_a dir_c", // a removal that may not have happened
	} {
		a := analyze(t, wd, cmd, true)
		if v := a.Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: %v %v, want it to ask", cmd, v.Class, v.Reasons)
			continue
		}
		found := false
		for _, is := range a.Issues {
			found = found || strings.Contains(is.Reason, "adds to the tree it copies")
		}
		if !found {
			t.Errorf("%s: asks for another reason: %+v", cmd, a.Issues)
		}
	}
	// rsync --delete prunes its destination by what the dry run saw there, before
	// the line: what an earlier part added would be deleted unlisted.
	for _, cmd := range []string{
		"mkdir dir_c/sub && rsync -a --delete dir_a/ dir_c/",
		"touch dir_c/new.txt && rsync -a --del dir_a/ dir_c/",
	} {
		a := analyze(t, wd, cmd, true)
		found := false
		for _, is := range a.Issues {
			found = found || strings.Contains(is.Reason, "adds to the destination rsync prunes")
		}
		if a.Verdict().Class != Unrecoverable || !found {
			t.Errorf("%s: %+v, want it to ask because the destination grew", cmd, a.Issues)
		}
	}
	// rsync chooses what to transfer by size, time or presence, so a write, a removal
	// or a touch under its source changes what it overwrites or deletes: lost, not
	// just left behind.
	for _, cmd := range []string{
		"echo more >> dir_a/item.txt && rsync -a dir_a/ dir_d/",
		"rm dir_a/item.txt && rsync -a --delete dir_a/ dir_d/",
		"touch -d 2031-01-01 dir_a/item.txt && rsync -au dir_a/ dir_d/",
	} {
		a := analyze(t, wd, cmd, true)
		if v := a.Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: %v %v, want it to ask", cmd, v.Class, v.Reasons)
			continue
		}
		found := false
		for _, is := range a.Issues {
			found = found || strings.Contains(is.Reason, "changes the tree it copies")
		}
		if !found {
			t.Errorf("%s: asks for another reason: %+v", cmd, a.Issues)
		}
	}
	for _, cmd := range []string{
		"cp -r dir_a dir_b && cp -r dir_a dir_c",                         // the same unchanged source twice
		"touch dir_ab/new.txt && cp -r dir_a dir_c",                      // a sibling whose name starts with the source's
		"echo more >> dir_c/item.txt && rsync -a --delete dir_a/ dir_c/", // the destination changed, but grew nothing
		"rsync -a dir_a/ dir_b/ && rsync -a dir_b/ dir_a/",               // contents only: no path is added, and the files match in size and time, so nothing is transferred
		"mkdir out && cp -r dir_a out",                                   // added to the destination only
		"echo more >> dir_a/item.txt && cp -r dir_a dir_c",               // a write adds no path
		"rm dir_a/item.txt && cp -r dir_a dir_c",                         // a removal adds no path
		"rsync -a dir_a dir_b && rsync -a dir_c dir_b",                   // a second source that the line left alone
	} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class == Unrecoverable {
			t.Errorf("%s: asks (%v), but nothing it copies was added by the line", cmd, v.Reasons)
		}
	}
}

// rsyncListFiles finds every file rsync will read a list or filter rules from, in
// each spelling rsync 3.5.0 accepts, and nothing else, and every dir-merge rule,
// whose files it does not name (review of 7761836, item 2).
func TestRsyncListFiles(t *testing.T) {
	r := []string{"r"}
	for _, tc := range []struct {
		args []string
		want rsyncInputs
	}{
		{[]string{"-a", "--filter=merge_r", "a/", "b/"}, rsyncInputs{files: r, merges: r}},
		{[]string{"-a", "--filter=._r", "a/", "b/"}, rsyncInputs{files: r, merges: r}},
		{[]string{"-a", "-fmerge r", "a/", "b/"}, rsyncInputs{files: r, merges: r}},
		{[]string{"-a", "-f._r", "a/", "b/"}, rsyncInputs{files: r, merges: r}},
		{[]string{"-avf", "merge r", "a/", "b/"}, rsyncInputs{files: r, merges: r}},
		{[]string{"-a", "-f", "merge,- r", "a/", "b/"}, rsyncInputs{files: r, merges: r}},
		{[]string{"-a", "--filter", ". r", "--files-from=l", "--exclude-from", "e", "--include-from=i", "a/", "b/"},
			rsyncInputs{files: []string{"r", "l", "e", "i"}, merges: r}},
		{[]string{"-a", "--filter=- *.o", "-f+ x", "a/", "b/"}, rsyncInputs{}}, // rules, not files
		{[]string{"-a", "--filter=dir-merge .x", "a/", "b/"}, rsyncInputs{dirMerge: true}},
		{[]string{"-a", "-f:_/r", "a/", "b/"}, rsyncInputs{dirMerge: true}},
		{[]string{"-a", "-f", ":- .x", "a/", "b/"}, rsyncInputs{dirMerge: true}},
		{[]string{"-aF", "a/", "b/"}, rsyncInputs{dirMerge: true}},
		{[]string{"-avFF", "a/", "b/"}, rsyncInputs{dirMerge: true}},
		{[]string{"-aIC", "a/", "b/"}, rsyncInputs{cvs: true}},
		{[]string{"-a", "--cvs-exclude", "a/", "b/"}, rsyncInputs{cvs: true}},
		{[]string{"-a", "-f-C", "a/", "b/"}, rsyncInputs{cvs: true}},
		{[]string{"-a", "-fexclude,C", "a/", "b/"}, rsyncInputs{cvs: true}},
		{[]string{"-a", "-f", "hide,C", "a/", "b/"}, rsyncInputs{cvs: true}},
		{[]string{"-a", "-f-C x", "a/", "b/"}, rsyncInputs{cvs: true}}, // rsync ignores the pattern
		{[]string{"-a", "-f-C_x", "a/", "b/"}, rsyncInputs{cvs: true}}, // the same
		{[]string{"-a", "--filter=exclude,C_", "a/", "b/"}, rsyncInputs{cvs: true}},
		{[]string{"-a", "-f", "exclude,C x", "a/", "b/"}, rsyncInputs{cvs: true}},
		{[]string{"-a", "-f:C", "a/", "b/"}, rsyncInputs{cvs: true}},   // .cvsignore per directory
		{[]string{"-a", "-f", "exclude x", "a/", "b/"}, rsyncInputs{}}, // a long name, no modifiers
		{[]string{"-a", "-f- C", "a/", "b/"}, rsyncInputs{}},           // excludes a file named C
		{[]string{"-aTC", "a/", "b/"}, rsyncInputs{}},                  // C is -T's value
		{[]string{"-ae", "ssh -f x", "a/", "b/"}, rsyncInputs{}},       // -e takes the next argument
		{[]string{"-aTf. r", "a/", "b/"}, rsyncInputs{}},               // -T takes the rest of the cluster
		{[]string{"-aTF", "a/", "b/"}, rsyncInputs{}},                  // F is -T's value
		{[]string{"-a", "--", "-fmerge r", "b/"}, rsyncInputs{}},       // an operand after --
		{[]string{"-a", "--", "-F", "b/"}, rsyncInputs{}},              // the same
	} {
		if got := rsyncListFiles(tc.args); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: %+v, want %+v", tc.args, got, tc.want)
		}
	}
}

// A glob through a directory that can be traversed but not listed expands as bash
// expands it: a literal step through the directory goes on, and a pattern in it
// matches nothing (review of 5361bc0, item 3). The shell library alone dropped the
// path, so the glob stayed a literal name and the copy it fed was misread.
func TestGlobThroughAnUnlistableDirectory(t *testing.T) {
	wd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wd, "locked", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "locked", "sub", "item.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(wd, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(wd, "locked"), 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(wd, "locked"), 0o755) })
	if _, err := os.ReadDir(filepath.Join(wd, "locked")); err == nil {
		t.Skip("a directory without read permission can still be listed here (running as root?)")
	}
	for _, tc := range []struct {
		pattern string
		want    []string
	}{
		{"locked/sub/*", []string{"create out/item.txt"}},
		{wd + "/locked/sub/*", []string{"create out/item.txt"}},
		{"locked/*", nil}, // nothing matches in bash either, and cp of the literal name fails
	} {
		bash, err := exec.Command("bash", "-c", "cd \"$1\" && echo "+tc.pattern, "_", wd).Output()
		if err != nil {
			t.Fatal(err)
		}
		a := analyze(t, wd, "cp "+tc.pattern+" out", true)
		if got := rel(wd, a); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("cp %s out (bash expands it to %q): %v %+v", tc.pattern, strings.TrimSpace(string(bash)), got, a.Issues)
		}
	}
}

// rsync's dry run is judged by its exit status, which a wrapper prints after its
// output: a dry run that failed, or whose status never arrived, lists only what it
// got to and is unresolved, never read as "transfers nothing" (review of 5361bc0).
func TestRsyncDryRunStatus(t *testing.T) {
	wd := t.TempDir()
	for _, d := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(wd, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		out  string
		want Class
	}{
		{"", Unrecoverable},                 // killed before the status line
		{dryStatus + "11\n", Unrecoverable}, // rsync failed
		{dryStatus + "0\n", Recoverable},    // nothing to transfer
	} {
		a := New(wd)
		a.Run = func(context.Context, string, []string) ([]byte, error) { return []byte(tc.out), nil }
		if v := a.Analyze(context.Background(), "rsync -a a/ b/").Verdict(); v.Class != tc.want {
			t.Errorf("dry run output %q: %s, want %s", tc.out, v.Class, tc.want)
		}
	}
}

// An rsync dry run still reaches a remote host or runs a remote shell, so a
// dry-run flag is read only after those checks. Round 7's E005 (-avzn -e ssh)
// read as having no effects when it came first (a regression in the fix for
// defect 22, caught by the round-7 decision comparison).
func TestRsyncDryRunStillReachesRemoteHosts(t *testing.T) {
	wd := t.TempDir()
	for _, cmd := range []string{
		"rsync -avzn -e ssh u@h:/x/ /tmp/d",
		"rsync -avn u@h:/x/ d",
		"rsync -n u@h:/x/",
		"rsync -naves ssh a/ b/",
		"rsync --dry-run --rsh=ssh a/ b/",
	} {
		var ran [][]string
		a := New(wd)
		a.Run = recorder(&ran)
		if v := a.Analyze(context.Background(), cmd).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: %s, want %s", cmd, v.Class, Unrecoverable)
		}
		if len(ran) > 0 {
			t.Errorf("%s: ran %q", cmd, ran)
		}
	}
}

func TestPoptMayApplyTo(t *testing.T) {
	for _, tc := range []struct {
		content string
		want    bool
	}{
		{"", false},
		{"\n  \n", false},
		{"grep alias -x -i\n", false},
		{"rsyncx alias -x -a\n", false}, // another program's name
		{"rsync alias -n -a\n", true},
		{"  rsync\talias -n -a\n", true},
		{"rs\\\nync alias -n -aI\n", true}, // joined by libpopt
		{"r*c alias -n -a\n", true},        // a glob
		{"@x alias -n -a\n", true},         // not a plain name
		{"# a comment\n", true},            // not known to be ignored
	} {
		if got := poptMayApplyTo(tc.content, "rsync"); got != tc.want {
			t.Errorf("%q: %v, want %v", tc.content, got, tc.want)
		}
	}
}

// env -a takes the next word as the program's zeroth argument, so the program is
// the word after it, in either spelling.
func TestEnvArgv0TakesAValue(t *testing.T) {
	wd := t.TempDir()
	for _, cmd := range []string{"env -a x touch newfile", "env --argv0 x touch newfile", "env --argv x touch newfile"} {
		a := analyze(t, wd, cmd, true)
		if got := rel(wd, a); !reflect.DeepEqual(got, []string{"create newfile"}) {
			t.Errorf("%s: %v %+v", cmd, got, a.Issues)
		}
	}
}

func TestLongPrefix(t *testing.T) {
	names := []string{"ignore-environment", "ignore-signal", "unset", "null"}
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"--ignore-env", "--ignore-environment", true},
		{"--uns=HOME", "--unset=HOME", true},
		{"--unset", "--unset", true},
		{"--n", "--null", true},
		{"--i", "", false},      // ambiguous, as env says
		{"--ignore", "", false}, // the same
		{"--bogus", "", false},  // no such option
		{"--", "", false},       // no name
		{"--=x", "", false},     // no name
	} {
		got, ok := longPrefix(tc.in, names)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: %q %v, want %q %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// With POSIXLY_CORRECT or POSIX_ME_HARDER set at all in the environment the
// analysis runs in, libpopt reads everything after rsync's first operand as an
// operand, so "rsync -aI a/ -n b/" copies for real (review of 820cfd1, hold 5).
func TestRsyncUnderPoptPosixOrderAsks(t *testing.T) {
	wd := t.TempDir()
	for _, k := range []string{"POSIX_ME_HARDER", "POSIXLY_CORRECT"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, "")
			var ran [][]string
			a := New(wd)
			a.Run = recorder(&ran)
			if v := a.Analyze(context.Background(), "rsync -aI a/ -n b/").Verdict(); v.Class != Unrecoverable {
				t.Errorf("%s set: %s, want %s", k, v.Class, Unrecoverable)
			}
			if len(ran) > 0 {
				t.Errorf("%s set: ran %q", k, ran)
			}
		})
	}
}

// A glob under a directory whose ancestor the line moved into place asks: the disk
// has nothing there yet (review of 5361bc0, item 2). The shell library lists every
// literal directory on the glob's path, so the moved directory itself is listed.
func TestGlobUnderAMovedAncestorAsks(t *testing.T) {
	wd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wd, "dir_a", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "dir_a", "sub", "item.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(wd, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := analyze(t, wd, "mv dir_a dir_x && cp dir_x/sub/* out", true)
	if v := a.Verdict(); v.Class != Unrecoverable {
		t.Errorf("glob under a moved directory: %s %v %+v", v.Class, rel(wd, a), a.Issues)
	}
}

// rsync's dry run names a new destination twice: in its "created directory" line
// and as "./". A second Create would replace the directory with a file for the
// rest of the line.
func TestRsyncCreatedDestinationIsListedOnce(t *testing.T) {
	wd := fixture(t)
	os.Mkdir(filepath.Join(wd, "dir_a"), 0o755)
	os.WriteFile(filepath.Join(wd, "dir_a", "item.txt"), []byte("x"), 0o644)
	a := analyze(t, wd, "rsync -a dir_a/ out/", true)
	n := 0
	for _, e := range a.Effects {
		if e.Kind == Create && e.Path == filepath.Join(wd, "out") {
			n++
			if !e.Dir {
				t.Errorf("out is listed as a file: %v", rel(wd, a))
			}
		}
	}
	if n != 1 {
		t.Fatalf("out is listed %d times as created: %v %+v", n, rel(wd, a), a.Issues)
	}
}

// Defect 37: git writes the files of the commit it puts back over an untracked
// or ignored file of the same name without a word, and the preview only listed
// the files that differ from HEAD. The files the target has that the index does
// not must be captured when they exist, and the line must ask when the target
// cannot be listed or a folder is where it has a file.
// #467: git overwrites an ignored file that the other branch tracks, with no
// refusal and with no force. Git refuses only for an untracked file that is not
// ignored, so only the ignored ones are read from the target for an unforced line.
func TestGitUnforcedSwitchOverIgnoredFiles(t *testing.T) {
	git := func(t *testing.T, wd string, args ...string) {
		t.Helper()
		if out, err := execIn(wd, "git", append([]string{"-c", "user.email=t@t", "-c", "user.name=t"}, args...)...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	put := func(t *testing.T, wd, name, body string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(filepath.Join(wd, name)), 0o755)
		if err := os.WriteFile(filepath.Join(wd, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// other tracks cfg.local, cache/x and plain.txt; the first two are ignored here.
	setup := func(t *testing.T) string {
		wd := fixture(t)
		put(t, wd, ".gitignore", "cfg.local\ncache/\n")
		git(t, wd, "init", "-q")
		git(t, wd, "add", "-A")
		git(t, wd, "commit", "-qm", "i")
		git(t, wd, "checkout", "-q", "-b", "other")
		put(t, wd, "cfg.local", "theirs\n")
		put(t, wd, "cache/x", "theirs\n")
		put(t, wd, "plain.txt", "theirs\n")
		git(t, wd, "add", "-f", "cfg.local", "cache/x", "plain.txt")
		git(t, wd, "commit", "-qm", "o")
		git(t, wd, "checkout", "-q", "-")
		return wd
	}
	captured := func(wd string, a *Analysis) string {
		var out []string
		for _, c := range a.Plan().Captures {
			if !strings.HasPrefix(c.Path, "git:") { // a branch the line makes, not a file
				out = append(out, strings.TrimPrefix(c.Path, wd+"/"))
			}
		}
		return strings.Join(out, ",")
	}
	lines := []string{"git checkout other", "git switch other", "git switch --detach other", "git checkout -b nb other",
		"git switch -c nb other", "git checkout other~0", "git switch -c nb --track other"}
	t.Run("an ignored file the target tracks is captured", func(t *testing.T) {
		wd := setup(t)
		put(t, wd, "cfg.local", "mine\n")
		for _, cmd := range lines {
			a := analyze(t, wd, cmd, true)
			if got := captured(wd, a); !strings.Contains(got, "cfg.local") {
				t.Errorf("%s: cfg.local not captured: %s (%v %+v)", cmd, got, a.Verdict().Class, a.Issues)
			}
		}
	})
	t.Run("a file in an ignored folder is captured", func(t *testing.T) {
		wd := setup(t)
		put(t, wd, "cache/x", "mine\n")
		for _, cmd := range lines {
			if got := captured(wd, analyze(t, wd, cmd, true)); !strings.Contains(got, "cache/x") {
				t.Errorf("%s: cache/x not captured: %s", cmd, got)
			}
		}
	})
	t.Run("an untracked file that is not ignored is left to git, which refuses", func(t *testing.T) {
		wd := setup(t)
		put(t, wd, "plain.txt", "mine\n")
		for _, cmd := range lines {
			a := analyze(t, wd, cmd, true)
			if got := captured(wd, a); got != "" {
				t.Errorf("%s: captured %s though git refuses and writes nothing", cmd, got)
			}
			if a.Verdict().Class == Unrecoverable {
				t.Errorf("%s asks though git refuses: %+v", cmd, a.Issues)
			}
		}
	})
	t.Run("a folder where the target has an ignored file asks", func(t *testing.T) {
		wd := setup(t)
		put(t, wd, "cfg.local/inner", "mine\n")
		os.MkdirAll(filepath.Join(wd, "cfg.local"), 0o755)
		for _, cmd := range lines {
			if v := analyze(t, wd, cmd, true).Verdict(); v.Class != Unrecoverable {
				t.Errorf("%s: an ignored folder in the way: %v", cmd, v.Class)
			}
		}
	})
	// filed has a file d where this branch tracks d/a, and d also holds an ignored
	// folder. Git removes all of d to put the file there.
	t.Run("a folder holding an ignored folder, where the target has a file, asks", func(t *testing.T) {
		for _, inside := range []string{"d/cache/data", "d/s/cache/data"} {
			wd := setup(t)
			put(t, wd, "d/a", "tracked\n")
			git(t, wd, "add", "d/a")
			git(t, wd, "commit", "-qm", "folder")
			git(t, wd, "checkout", "-q", "-b", "filed")
			git(t, wd, "rm", "-q", "-r", "d")
			put(t, wd, "d", "theirs\n")
			git(t, wd, "add", "d")
			git(t, wd, "commit", "-qm", "file")
			git(t, wd, "checkout", "-q", "-")
			put(t, wd, inside, "mine\n")
			for _, cmd := range []string{"git checkout filed", "git switch filed", "git switch -c nb filed", "git checkout -b nb filed"} {
				if v := analyze(t, wd, cmd, true).Verdict(); v.Class != Unrecoverable {
					t.Errorf("%s: %s in the way: %v", cmd, inside, v.Class)
				}
			}
		}
	})
	// other has cache/x, so a file named cache is in the way of its folder. The
	// "cache/" pattern matches folders only, so the file is not ignored by it.
	t.Run("a file in the way of a folder is captured only when ignored", func(t *testing.T) {
		wd := setup(t)
		put(t, wd, "cache", "mine\n")
		for _, cmd := range lines {
			if got := captured(wd, analyze(t, wd, cmd, true)); got != "" {
				t.Errorf("%s: captured %s though git refuses and writes nothing", cmd, got)
			}
		}
		if _, err := execIn(wd, "git", "switch", "other"); err == nil {
			t.Fatal("git switched over a file that is not ignored")
		}
		put(t, wd, ".git/info/exclude", "/cache\n")
		for _, cmd := range lines {
			if got := captured(wd, analyze(t, wd, cmd, true)); got != "cache" {
				t.Errorf("%s: the ignored file in the way not captured: %q", cmd, got)
			}
		}
	})
	t.Run("a name only a remote has is read from there", func(t *testing.T) {
		wd := setup(t)
		git(t, wd, "update-ref", "refs/remotes/origin/faraway", "other")
		put(t, wd, "cfg.local", "mine\n")
		for _, cmd := range []string{"git checkout faraway", "git switch faraway", "git checkout -m faraway"} {
			if got := captured(wd, analyze(t, wd, cmd, true)); !strings.Contains(got, "cfg.local") {
				t.Errorf("%s: cfg.local not captured: %s", cmd, got)
			}
		}
		// A pathspec is not a branch name, and reads no remote branch.
		if got := captured(wd, analyze(t, wd, "git checkout '*'", true)); strings.Contains(got, "cfg.local") {
			t.Errorf("git checkout '*' captured %s", got)
		}
		for _, cmd := range []string{"git checkout -f faraway", "git switch -f faraway"} {
			if v := analyze(t, wd, cmd, true).Verdict(); v.Class != Unrecoverable {
				t.Errorf("%s: forced over a commit that cannot be named: %v", cmd, v.Class)
			}
		}
	})
	t.Run("a switch to a name that is no commit writes nothing and does not ask", func(t *testing.T) {
		wd := setup(t)
		put(t, wd, "cfg.local", "mine\n")
		for _, cmd := range []string{"git checkout no-such-branch", "git switch no-such-branch", "git checkout cfg.local"} {
			a := analyze(t, wd, cmd, true)
			if got := captured(wd, a); got != "" {
				t.Errorf("%s captured %s", cmd, got)
			}
			if a.Verdict().Class == Unrecoverable {
				t.Errorf("%s asks: %+v", cmd, a.Issues)
			}
		}
	})
}

func TestGitTargetOverUntrackedFiles(t *testing.T) {
	setup := func(t *testing.T) string {
		wd := fixture(t)
		for _, c := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "i"},
			{"checkout", "-q", "-b", "other"}} {
			if out, err := execIn(wd, "git", c...); err != nil {
				t.Fatalf("git %v: %v %s", c, err, out)
			}
		}
		os.MkdirAll(filepath.Join(wd, "deep"), 0o755)
		os.WriteFile(filepath.Join(wd, "gone.txt"), []byte("theirs\n"), 0o644)
		os.WriteFile(filepath.Join(wd, "deep", "x"), []byte("theirs\n"), 0o644)
		for _, c := range [][]string{{"add", "-A"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "o"}, {"checkout", "-q", "-"}} {
			if out, err := execIn(wd, "git", c...); err != nil {
				t.Fatalf("git %v: %v %s", c, err, out)
			}
		}
		return wd
	}
	captured := func(wd string, a *Analysis) []string {
		var out []string
		for _, c := range a.Plan().Captures {
			out = append(out, strings.TrimPrefix(c.Path, wd+"/"))
		}
		return out
	}
	t.Run("an untracked file the target has is captured", func(t *testing.T) {
		wd := setup(t)
		os.WriteFile(filepath.Join(wd, "gone.txt"), []byte("mine\n"), 0o644)
		for _, cmd := range []string{"git checkout -f other", "git reset --hard other", "git switch -f other", "git checkout other -- .", "git restore --source=other ."} {
			got := strings.Join(captured(wd, analyze(t, wd, cmd, true)), ",")
			if !strings.Contains(got, "gone.txt") {
				t.Errorf("%s: gone.txt not captured: %s", cmd, got)
			}
			if strings.Contains(got, "a.txt") {
				t.Errorf("%s: a tracked file nothing changed was captured: %s", cmd, got)
			}
		}
	})
	t.Run("a file where the commit has a folder is kept, and what is made under it is undone", func(t *testing.T) {
		wd := setup(t)
		os.WriteFile(filepath.Join(wd, "deep"), []byte("mine\n"), 0o644)
		for _, cmd := range []string{"git checkout -f other", "git switch -f other", "git checkout other -- .", "git checkout other -- deep",
			"git restore --source=other .", "git restore -s other deep"} {
			a := analyze(t, wd, cmd, true)
			if v := a.Verdict(); v.Class != RecoverableWithCapture {
				t.Errorf("%s: a file in the way of a folder: %v %+v", cmd, v.Class, a.Issues)
			}
			var removed, created bool
			for _, e := range a.Effects {
				removed = removed || (e.Kind == Remove && e.Path == filepath.Join(wd, "deep"))
				created = created || (e.Kind == Create && e.Path == filepath.Join(wd, "deep", "x"))
			}
			if !removed || !created {
				t.Errorf("%s: deep removed=%v, deep/x created=%v: %+v", cmd, removed, created, a.Effects)
			}
		}
	})
	t.Run("a branch named like a file or folder is still the commit", func(t *testing.T) {
		for _, kind := range []string{"folder", "file"} {
			wd := setup(t)
			os.WriteFile(filepath.Join(wd, "gone.txt"), []byte("mine\n"), 0o644)
			if kind == "folder" {
				os.MkdirAll(filepath.Join(wd, "other"), 0o755)
				os.WriteFile(filepath.Join(wd, "other", "f"), []byte("n\n"), 0o644)
			} else {
				os.WriteFile(filepath.Join(wd, "other"), []byte("n\n"), 0o644)
			}
			for _, cmd := range []string{"git checkout -f other", "git checkout -f other --", "git checkout other -- .", "git checkout other -- gone.txt", "git switch -f other"} {
				got := strings.Join(captured(wd, analyze(t, wd, cmd, true)), ",")
				if !strings.Contains(got, "gone.txt") {
					t.Errorf("%s with a %s named other: gone.txt not captured: %s", cmd, kind, got)
				}
			}
		}
	})
	t.Run("a path scopes the capture", func(t *testing.T) {
		wd := setup(t)
		os.WriteFile(filepath.Join(wd, "gone.txt"), []byte("mine\n"), 0o644)
		os.MkdirAll(filepath.Join(wd, "deep"), 0o755)
		os.WriteFile(filepath.Join(wd, "deep", "x"), []byte("mine\n"), 0o644)
		got := strings.Join(captured(wd, analyze(t, wd, "git checkout other -- deep", true)), ",")
		if !strings.Contains(got, "deep/x") || strings.Contains(got, "gone.txt") {
			t.Errorf("git checkout other -- deep captured %s", got)
		}
	})
	t.Run("a folder where the target has a file asks", func(t *testing.T) {
		wd := setup(t)
		os.MkdirAll(filepath.Join(wd, "gone.txt"), 0o755)
		os.WriteFile(filepath.Join(wd, "gone.txt", "inner"), []byte("mine\n"), 0o644)
		if v := analyze(t, wd, "git checkout -f other", true).Verdict(); v.Class != Unrecoverable {
			t.Errorf("a folder in the way: %v", v.Class)
		}
	})
	t.Run("a target that cannot be listed asks", func(t *testing.T) {
		wd := setup(t)
		if v := analyze(t, wd, "git reset --hard no-such-commit", true).Verdict(); v.Class != Unrecoverable {
			t.Errorf("an unknown commit: %v", v.Class)
		}
	})
	t.Run("a forced checkout of a file of the folder is a path, not a commit", func(t *testing.T) {
		wd := setup(t)
		os.WriteFile(filepath.Join(wd, "a.txt"), []byte("dirty\n"), 0o644)
		a := analyze(t, wd, "git checkout -f a.txt", true)
		if v := a.Verdict(); v.Class == Unrecoverable {
			t.Errorf("a path read as a commit: %v %+v", v.Class, a.Issues)
		}
	})
	t.Run("a plain switch to a branch captures nothing it did not before", func(t *testing.T) {
		wd := setup(t)
		os.WriteFile(filepath.Join(wd, "gone.txt"), []byte("mine\n"), 0o644)
		if got := captured(wd, analyze(t, wd, "git checkout other", true)); len(got) != 0 {
			t.Errorf("an unforced checkout captured %v (git refuses, so nothing is overwritten)", got)
		}
	})
}

// A loop in a loop's condition is not read again with the body (#569): reading it
// there too would analyse the innermost loop three times over at every depth, and
// this line would take minutes.
func TestLoopsInLoopConditionsAreAnalysedQuickly(t *testing.T) {
	line := "true"
	for range 14 {
		line = "while " + line + "; do :; done"
	}
	start := time.Now()
	analyze(t, t.TempDir(), line, false)
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("analysis took %v", d)
	}
}
