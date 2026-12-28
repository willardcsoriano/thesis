// -----------------------------------------------------------------------------
// @file    main_test.go
// @author  Willard Soriano
// @purpose The probe check judges what is lost, refuses a table it cannot read,
//          and fails when a reviewed fix is taken back out.
// -----------------------------------------------------------------------------

package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"synapseos/internal/testenv"
	"synapseos/internal/treesnap"
)

// TestMain lets this binary be the sandboxed half, as the program is.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "inner" {
		if err := inner(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "probecheck:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestJudge(t *testing.T) {
	side := func(warned bool, lost ...string) result { return result{Warned: warned, Lost: lost} }
	for _, c := range []struct {
		name             string
		head, base       result
		failed, followUp []string
	}{
		{"nothing lost", side(false), side(false), nil, nil},
		{"lost by both, unasked", side(false, "w/a"), side(false, "w/a"), nil, nil},
		{"lost only here, unasked", side(false, "w/a", "w/b"), side(false, "w/a"), []string{"w/b"}, nil},
		{"the base warned and this tree does not", side(false, "w/a"), side(true, "w/a"), []string{"w/a"}, nil},
		{"warned, and the base restored it", side(true, "w/a"), side(false), nil, []string{"w/a"}},
		{"warned, and the base lost it too", side(true, "w/a"), side(true, "w/a"), nil, nil},
		{"fixed here", side(false), side(false, "w/a"), nil, nil},
	} {
		failed, followUp := judge(c.head, c.base)
		if !slices.Equal(failed, c.failed) || !slices.Equal(followUp, c.followUp) {
			t.Errorf("%s: judge = %q, %q; want %q, %q", c.name, failed, followUp, c.failed, c.followUp)
		}
	}
}

func TestLost(t *testing.T) {
	before := treesnap.Snapshot{
		"w/kept": "file 0644 aa", "w/moded": "file 0644 bb", "w/changed": "file 0644 cc",
		"w/gone": "file 0644 dd", "w/dir": "dir 0755", "w/link": "symlink kept", "w/was": "symlink kept",
	}
	after := treesnap.Snapshot{
		"w/kept": "file 0644 aa", "w/moded": "file 0600 bb", "w/changed": "file 0644 xx",
		"w/dir": "dir 0700", "w/link": "symlink other", "w/was": "file 0644 aa", "w/new": "file 0644 ee",
	}
	want := []string{"w/changed", "w/gone", "w/link", "w/was"}
	if got := lost(before, after); !slices.Equal(got, want) {
		t.Errorf("lost = %q, want %q", got, want)
	}
}

func TestLoadRefusesATableItCannotRead(t *testing.T) {
	for name, table := range map[string]string{
		"not json":      "mv a b\n",
		"no name":       `{"line":"rm a"}`,
		"no line":       `{"name":"a"}`,
		"unknown field": `{"name":"a","line":"rm a","mode":"off"}`,
		"unknown mode":  `{"name":"a","line":"rm a","modes":["stric"]}`,
		"the same name": `{"name":"a","line":"rm a"}` + "\n" + `{"name":"a","line":"rm b"}`,
	} {
		file := filepath.Join(t.TempDir(), "probes.jsonl")
		if err := os.WriteFile(file, []byte(table), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := load(file); err == nil {
			t.Errorf("%s: load accepted %q", name, table)
		}
	}
}

// A check that ran nothing, or only one side of a probe, has not passed.
func TestReportDoesNotPassWhatDidNotRun(t *testing.T) {
	ran, never := result{Ran: true}, result{}
	for name, jobs := range map[string][]job{
		"no jobs":          nil,
		"no line ran":      {{head: never, base: never}},
		"one side errored": {{head: ran, base: result{Err: "sandbox: no"}}},
		"one errored beside one that ran": {
			{head: ran, base: ran},
			{head: ran, base: result{Err: "sandbox: no"}},
		},
		"one ran nothing beside one that ran": {{head: ran, base: ran}, {head: never, base: never}},
	} {
		if code, _ := report(jobs, &bytes.Buffer{}); code != 2 {
			t.Errorf("%s: report = %d, want 2", name, code)
		}
	}
}

func requireSandbox(t *testing.T) {
	t.Helper()
	out, err := exec.Command("bwrap", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--unshare-net", "--unshare-pid", "--new-session", "true").CombinedOutput()
	if err != nil {
		testenv.Unavailable(t, "bwrap cannot run here: %v: %s", err, out)
	}
}

// A line's loss is what is missing after undo, not after the line.
func TestRunSideUndoesWhatItRan(t *testing.T) {
	requireSandbox(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	work := testWork(t)
	bin := filepath.Join(work, "synapse")
	if err := build("../..", bin); err != nil {
		t.Fatal(err)
	}
	r := runSide(self, work, bin, probe{Name: "rm", Setup: "echo A > a", Line: "rm a"}, "strict")
	if r.Err != "" || !r.Ran || len(r.Lost) != 0 {
		t.Errorf("ran=%t lost=%q err=%q, want the line run and undone\n%s", r.Ran, r.Lost, r.Err, r.Output)
	}
}

// git's maintenance runs in the background, where it changes .git while the
// folder is being read, so a probe's commits start none. The setup asks for it
// in the repository's own config and fails if a commit starts it all the same.
// The program itself is the sandboxed half here: this test binary would turn
// git's maintenance off for it (testenv.HermeticGit).
func TestAProbeStartsNoGitMaintenance(t *testing.T) {
	requireSandbox(t)
	work := testWork(t)
	self, bin := filepath.Join(work, "probecheck"), filepath.Join(work, "synapse")
	if out, err := exec.Command("go", "build", "-o", self, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if err := build("../..", bin); err != nil {
		t.Fatal(err)
	}
	setup := "git init -q; git config maintenance.auto true; git config gc.auto 1; " +
		"GIT_TRACE=1 git commit -q --allow-empty -m c 2>trace; grep -q 'git commit' trace; " +
		"if grep -E 'maintenance run|gc --auto' trace; then exit 1; fi; echo A > a"
	r := runSide(self, work, bin, probe{Name: "git", Setup: setup, Line: "rm a"}, "strict")
	if r.Err != "" || !r.Ran {
		t.Errorf("ran=%t err=%q, want the setup to see no maintenance start\n%s", r.Ran, r.Err, r.Output)
	}
}

func TestBaseIsBuiltWithoutTheCorpora(t *testing.T) {
	t.Setenv("PROBE_BASE", "HEAD")
	work := testWork(t)
	if _, err := buildBase(work); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, "base", "prototype", "pilot")); !os.IsNotExist(err) {
		t.Errorf("the base was extracted with prototype/pilot in it (stat: %v)", err)
	}
}

// Takes a reviewed fix back out of a copy of the module and checks that copy
// against the module as it is. A fix whose text has moved fails here: point the
// row at where it is now, or at another reviewed fix.
func TestRevertingAFixFailsTheCheck(t *testing.T) {
	requireSandbox(t)
	const module = "../.."

	table, err := load("probes.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	reverted := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum", "cmd", "internal"} {
		copyTree(t, filepath.Join(module, name), filepath.Join(reverted, name))
	}
	base := filepath.Join(testWork(t), "synapse-base")
	if err := build(module, base); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name, file, fixed, without, probe string
	}{
		{"#571: a loop condition is read again after the body", "internal/effects/analyze.go",
			"st.stmts(x.Cond, inner)\n", "_ = inner\n", "571-37"},
		{"#590: rm -i may have kept what it named", "internal/effects/rules.go",
			"st.virt.declinable[canonSpelling(p)] = true", "_ = canonSpelling(p)", "590-05"},
		{"#627: naming a network program excuses no loss", "internal/effects/rules.go",
			"st.virt.declinable[canonSpelling(p)] = true", "_ = canonSpelling(p)", "627-01"},
	} {
		t.Run(c.name, func(t *testing.T) {
			probes := slices.DeleteFunc(slices.Clone(table), func(p probe) bool { return p.Name != c.probe })
			if len(probes) != 1 {
				t.Fatalf("the table holds %d probes named %s, want 1", len(probes), c.probe)
			}
			file := filepath.Join(reverted, filepath.FromSlash(c.file))
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(string(src), c.fixed); n != 1 {
				t.Fatalf("%q occurs %d times in %s, want 1", c.fixed, n, c.file)
			}
			t.Cleanup(func() {
				if err := os.WriteFile(file, src, 0o644); err != nil {
					t.Error(err)
				}
			})
			if err := os.WriteFile(file, []byte(strings.Replace(string(src), c.fixed, c.without, 1)), 0o644); err != nil {
				t.Fatal(err)
			}

			work := testWork(t)
			head := filepath.Join(work, "synapse-head")
			if err := build(reverted, head); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			code, err := compare(work, head, base, probes, 2, false, &out)
			if err != nil || code != 1 || !strings.Contains(out.String(), "lost with no warning") {
				t.Errorf("with the fix taken out, the check returned %d, %v:\n%s", code, err, out.String())
			}
		})
	}
}

// testWork is a folder the sandbox can bind, where the program makes its own:
// t.TempDir follows TMPDIR, which bubblewrap cannot bind on every machine.
func testWork(t *testing.T) string {
	t.Helper()
	dir, err := workDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { remove(dir) })
	return dir
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}
