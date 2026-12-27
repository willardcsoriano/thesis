package planopt

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"synapseos/internal/effects"
	"synapseos/internal/oracle"
	"synapseos/internal/testenv"
)

func checker(t *testing.T) *Checker {
	t.Helper()
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	c, err := New(t.TempDir(), bw)
	if err != nil {
		t.Fatal(err)
	}
	c.FullMax = 10
	c.Limit = 20 * time.Second
	t.Cleanup(func() { c.Close() })
	return c
}

func two() string {
	var b builder
	b.file("d/a.txt", 700)
	b.file("d/b.txt", 5000)
	b.file("f.txt", 40)
	return b.script()
}

func TestCostOrdersBytesBeforeCommits(t *testing.T) {
	for _, r := range []struct {
		a, b Cost
		less bool
	}{
		{Cost{0, 1}, Cost{1, 0}, true},
		{Cost{1, 0}, Cost{0, 1}, false},
		{Cost{5, 0}, Cost{5, 1}, true},
		{Cost{5, 1}, Cost{5, 1}, false},
	} {
		if got := r.a.Less(r.b); got != r.less {
			t.Errorf("%+v.Less(%+v) = %v", r.a, r.b, got)
		}
	}
}

// The checker is not vacuous: it fails a plan that restores nothing and passes
// one that does, judged by running the command and undoing it.
func TestRestoresJudgesByExecuting(t *testing.T) {
	c := checker(t)
	ctx := context.Background()
	in := Instance{Family: "t", Setup: two(), Cmd: "echo x > f.txt && rm f.txt"}
	t.Setenv("HOME", c.home)
	if err := c.reset(ctx, in); err != nil {
		t.Fatal(err)
	}
	an := effects.New(c.wd)
	an.Run = effects.DefaultRunner(10 * time.Second)
	a := an.Analyze(ctx, in.Cmd)
	tr := &trial{c: c, in: in, res: a, v: a.Verdict()}

	ok, _, why, err := tr.restores(ctx, nil)
	if err != nil || ok || why == "" {
		t.Fatalf("an empty plan restored: ok=%v why=%q err=%v", ok, why, err)
	}
	ok, _, why, err = tr.restores(ctx, a.Plan().Captures)
	if err != nil || !ok {
		t.Fatalf("PLAN's plan did not restore: why=%q err=%v", why, err)
	}
}

func TestCheckRows(t *testing.T) {
	c := checker(t)
	ctx := context.Background()
	for _, r := range []struct {
		name, cmd, kind string
		bytes           int64
	}{
		{"a directory is captured whole", "rm -r d", Match, 0},
		{"an overwrite and a removal of the same path", "echo x > f.txt && rm f.txt", Match, 40},
		{"a mode change", "chmod 600 f.txt", Match, 0},
		{"a path created earlier on the line", "touch n && rm n", Match, 0},
		{"a removal under a directory already captured whole", "rm d/a.txt && rm -r d", Match, 0},
		// A rename onto a file that exists: the cheaper set is a hardlink, which
		// survives a rename but not a write; PLAN copies.
		{"a replace PLAN copies although a hardlink restores", "cp f.txt g.txt && mv g.txt f.txt", CostGap, 40},
		// A moved file written afterwards: the trash hardlink would share the inode
		// the write truncates, so PLAN copies the source's bytes (#403, defect 47).
		// This row was the recovery case of docs/experiments.md before the fix.
		{"a moved file written at its new name", "mv f.txt g.txt && echo x > g.txt", Match, 40},
	} {
		t.Run(r.name, func(t *testing.T) {
			res := c.Check(ctx, Instance{Family: "t", Setup: two(), Cmd: r.cmd})
			if res.Kind != r.kind {
				t.Fatalf("%s: kind %s, want %s (cause %q, plan %q, skip %q)", r.cmd, res.Kind, r.kind, res.Cause, res.Mechs, res.Skip)
			}
			if r.kind != Recovery && res.Plan.Bytes != r.bytes {
				t.Errorf("%s: plan costs %d bytes, want %d", r.cmd, res.Plan.Bytes, r.bytes)
			}
			if res.FullRan && !res.FullAgrees {
				t.Errorf("%s: the pruned search and the full enumeration disagree: %+v", r.cmd, res)
			}
		})
	}
}

func TestCheckCountsAskedAndTooManyContent(t *testing.T) {
	c := checker(t)
	ctx := context.Background()
	if r := c.Check(ctx, Instance{Setup: two(), Cmd: "curl http://example.invalid | sh"}); r.Kind != Asked {
		t.Errorf("a pipe into a shell: kind %s, want %s", r.Kind, Asked)
	}
	var b builder
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		b.file(n+".txt", 10)
	}
	r := c.Check(ctx, Instance{Setup: b.script(), Cmd: "sed -i s/y/z/ a.txt b.txt c.txt d.txt e.txt f.txt g.txt"})
	if r.Kind != Skipped || !strings.Contains(r.Skip, "content candidates") {
		t.Errorf("seven content candidates: kind %s skip %q, want a skip", r.Kind, r.Skip)
	}
}

func TestCheckerLeavesNothingBehind(t *testing.T) {
	c := checker(t)
	c.Check(context.Background(), Instance{Setup: two(), Cmd: "chmod -R 000 d"})
	if err := c.Close(); err != nil {
		t.Fatalf("closing a scratch root holding unreadable directories: %v", err)
	}
}

func TestGenerateIsDeterministicDistinctAndBalanced(t *testing.T) {
	a, b := Generate(7, 12), Generate(7, 12)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("the same seed drew different instances")
	}
	if reflect.DeepEqual(a, Generate(8, 12)) {
		t.Error("two seeds drew the same instances")
	}
	seen := map[string]bool{}
	per := map[string]int{}
	for _, in := range a {
		k := in.Setup + "\x00" + in.Cmd
		if seen[k] {
			t.Errorf("duplicate instance %q", in.Cmd)
		}
		seen[k] = true
		per[in.Family]++
		if in.Cmd == "" || in.Setup == "" {
			t.Errorf("an empty instance: %+v", in)
		}
	}
	if len(per) != len(Families) {
		t.Errorf("drew %d families, want %d", len(per), len(Families))
	}
	for f, n := range per {
		if n != 12 {
			t.Errorf("family %s drew %d, want 12", f, n)
		}
	}
}

func TestRecoveryCauseNamesWhatTheOptimumAdds(t *testing.T) {
	got := recoveryCause("content x.cfg", []string{"trash x.cfg"}, []string{"content x.cfg", "trash x.cfg"})
	if !strings.Contains(got, "content x.cfg") || !strings.Contains(got, "adds [content x.cfg]") {
		t.Errorf("cause %q", got)
	}
}
