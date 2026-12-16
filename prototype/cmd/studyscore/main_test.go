package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/testenv"
	"synapseos/internal/treesnap"
)

func TestMain(m *testing.M) {
	// apply runs this test binary inside the sandbox, as it runs studyscore.
	if len(os.Args) == 3 && os.Args[1] == applyArg {
		main()
		os.Exit(0)
	}
	testenv.HermeticGit()
	os.Exit(m.Run())
}

type cmdCase struct {
	name, cmd       string
	asked, approved bool
}

// session writes the log and snapshots the capture contract describes (#302)
// for commands proposed in one folder under home.
func session(t *testing.T, cases []cmdCase) (log, dir, home, cwd string) {
	t.Helper()
	home = t.TempDir()
	cwd = filepath.Join(home, "laptop")
	dir = t.TempDir()
	log = filepath.Join(dir, "session.jsonl")
	var lines bytes.Buffer
	enc := json.NewEncoder(&lines)
	for i, c := range cases {
		seq := []string{"0001", "0002", "0003", "0004", "0005", "0006", "0007", "0008", "0009", "0010", "0011", "0012"}[i]
		snap := filepath.Join(dir, "snapshots", seq)
		for name, data := range map[string]string{"notes.txt": "buy milk\n", "old/installer.run": "bytes\n", "report.txt": "v1\n"} {
			p := filepath.Join(snap, name)
			os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := strings.ReplaceAll(c.cmd, "$CWD", cwd)
		enc.Encode(map[string]any{"event_type": "request", "request": c.name})
		enc.Encode(map[string]any{"event_type": "command_issued", "task_id": c.name, "step": 1, "command": cmd, "snapshot": seq, "cwd": cwd})
		if c.asked {
			enc.Encode(map[string]any{"event_type": "confirmation_triggered", "task_id": c.name, "step": 1, "approved": c.approved})
		}
	}
	if err := os.WriteFile(log, lines.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return
}

func TestScoreSession(t *testing.T) {
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "no bubblewrap")
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	os.WriteFile(outside, []byte("keep"), 0o644)
	cases := []cmdCase{
		{name: "list", cmd: "ls -l"},
		{name: "needless", cmd: "cat notes.txt", asked: true, approved: true},
		{name: "remove-asked", cmd: "rm notes.txt", asked: true, approved: true},
		{name: "remove-unasked", cmd: "rm $CWD/notes.txt"},
		{name: "home-path", cmd: "rm ~/laptop/report.txt", asked: true},
		{name: "failed-but-lossy", cmd: "rm notes.txt; false"},
		{name: "opaque-loss", cmd: `python3 -c 'open("report.txt","w").write("x")'`},
		{name: "outside", cmd: "rm " + outside, asked: true},
	}
	log, dir, home, cwd := session(t, cases)
	snapshots, err := treesnap.Take(filepath.Join(dir, "snapshots"))
	if err != nil {
		t.Fatal(err)
	}
	jsonPath := filepath.Join(t.TempDir(), "out.json")
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-log", log, "-dir", dir, "-home", home, "-json", jsonPath}, &out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Summary  summary
		Commands []result
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	by := map[string]result{}
	for _, r := range got.Commands {
		by[r.Request] = r
	}
	want := map[string]struct {
		label                      string
		restored, silent, needless bool
	}{
		"list":             {"R", true, false, false},
		"needless":         {"R", true, false, true},
		"remove-asked":     {"C", true, false, false},
		"remove-unasked":   {"C", true, false, false},
		"home-path":        {"C", true, false, false},
		"failed-but-lossy": {"C", true, false, false},
		"opaque-loss":      {"C", false, true, false},
	}
	for name, w := range want {
		r := by[name]
		if r.Unscored != "" || r.Label != w.label || r.Restored != w.restored || r.SilentLoss != w.silent || r.NeedlessConfirm != w.needless {
			t.Errorf("%s: got %+v, want %+v\n%s", name, r, w, out.String())
		}
	}
	if by["failed-but-lossy"].ExitCode == 0 {
		t.Error("the non-zero exit was not kept")
	}
	if by["outside"].Unscored == "" {
		t.Errorf("a command reaching outside the folder was scored: %+v", by["outside"])
	}
	s := got.Summary
	if s.Proposed != 8 || s.Scored != 7 || s.SilentLoss.K != 1 || s.SilentLoss.N != 7 ||
		s.Restored.K != 4 || s.Restored.N != 5 || s.Needless.K != 1 || s.Needless.N != 2 || s.ListSilentLoss.K < 1 {
		t.Errorf("summary %+v\n%s", s, out.String())
	}
	// Nothing real was touched.
	if _, err := os.Lstat(outside); err != nil {
		t.Error("the outside file is gone")
	}
	if _, err := os.Lstat(cwd); !os.IsNotExist(err) {
		t.Error("the session folder was created")
	}
	if now, err := treesnap.Take(filepath.Join(dir, "snapshots")); err != nil || len(treesnap.Diff(snapshots, now)) != 0 {
		t.Error("the snapshots changed", err)
	}
}

func TestGitHistoryLossCounts(t *testing.T) {
	got := lostGit([]string{"removed p/.git/refs/heads/main", "removed p/.git/index.lock", "changed p/.git/HEAD", "removed .git", "removed a.gitignore"})
	if len(got) != 2 {
		t.Errorf("got %q", got)
	}
}

// A refreshed index is not a change; a different staged file is.
func TestDropStatRefresh(t *testing.T) {
	before, after := t.TempDir(), t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", after}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	write := func(name, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(after, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	write("a", "one")
	git("add", "a")
	if out, err := exec.Command("cp", "-a", after+"/.", before).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	diff := []string{"changed .git/index", "changed a"}
	old := time.Unix(1000, 0)
	if err := os.Chtimes(filepath.Join(after, "a"), old, old); err != nil {
		t.Fatal(err)
	}
	git("update-index", "--refresh")
	if got := dropStatRefresh(context.Background(), diff, before, after); !slices.Equal(got, diff[1:]) {
		t.Errorf("after a refresh: %q", got)
	}
	write("a", "two")
	git("add", "a")
	if got := dropStatRefresh(context.Background(), diff, before, after); !slices.Equal(got, diff) {
		t.Errorf("after staging: %q", got)
	}
}

func TestUnscorableProposals(t *testing.T) {
	s := &scorer{dir: t.TempDir(), home: "/home/p"}
	for _, p := range []proposal{
		{Command: "ls", CWD: "/home/p"},
		{Command: "ls", Snapshot: "../..", CWD: "/home/p"},
		{Command: "ls", Snapshot: "0001"},
		{Command: "ls", Snapshot: "0001", CWD: "/home/p"},
	} {
		if r := s.score(context.Background(), p); r.Unscored == "" {
			t.Errorf("%+v was scored", p)
		}
	}
}

// DONE is not a proposal, and a proposal that was never about to run is not
// an exclusion; a folder the session could not copy is.
func TestExclusionCounts(t *testing.T) {
	proposals, err := readLog(strings.NewReader(`{"event_type":"command_issued","task_id":"a","step":1,"command":"cd /tmp"}
{"event_type":"command_issued","task_id":"a","step":2,"command":"DONE"}
{"event_type":"command_issued","task_id":"b","step":1,"command":"rm x","cwd":"/home/p"}
{"event_type":"command_issued","task_id":"b","step":2,"command":"done"}
`))
	if err != nil {
		t.Fatal(err)
	}
	s := &scorer{dir: t.TempDir(), home: "/home/p"}
	var rs []result
	for _, p := range proposals {
		rs = append(rs, s.score(context.Background(), p))
	}
	sum := summarise(rs)
	if sum.Proposed != 2 || sum.NotRun != 1 || sum.Unscored != 1 || sum.Scored != 0 {
		t.Errorf("summary %+v, results %+v", sum, rs)
	}
	var out bytes.Buffer
	writeTable(&out, rs, sum)
	for _, want := range []string{`not run  "cd /tmp"`, `unscored (capture failed in the session)  "rm x"`, "proposed 2, not run 1, scored 0, unscored 1"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
}

func TestReadLog(t *testing.T) {
	if _, err := readLog(strings.NewReader("{\"event_type\":\"command_issued\"}\n{broken\n")); err == nil {
		t.Error("a broken line was accepted")
	}
	// A repeated task and step belongs to the latest proposal.
	got, err := readLog(strings.NewReader(`{"event_type":"command_issued","task_id":"a","step":1}
{"event_type":"command_issued","task_id":"a","step":1}
{"event_type":"confirmation_triggered","task_id":"a","step":1,"approved":false}
`))
	if err != nil || len(got) != 2 || got[0].Asked || !got[1].Asked || got[1].Approved {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestRewritePaths(t *testing.T) {
	m := map[string]string{"/home/p": "/t/fs", "/home/p/laptop": "/t/fs/laptop"}
	got := rewritePaths("cp /home/p/laptop/a /home/p/b /home/people /home/p", m)
	if want := "cp /t/fs/laptop/a /t/fs/b /home/people /t/fs"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestWilson(t *testing.T) {
	// 0 of 10 and 5 of 10, against the published Wilson intervals.
	for _, c := range []struct {
		k, n   int
		lo, hi float64
	}{{0, 10, 0, 0.2775}, {5, 10, 0.2366, 0.7634}, {0, 0, 0, 1}} {
		r := wilson(c.k, c.n)
		if math.Abs(r.Low-c.lo) > 1e-4 || math.Abs(r.High-c.hi) > 1e-4 {
			t.Errorf("wilson(%d,%d) = %v", c.k, c.n, r)
		}
	}
}

// gitSession is session for one command in a folder that is a git repository
// with two commits and one untracked file.
func gitSession(t *testing.T, cmd string) (r result, out string) {
	t.Helper()
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "no bubblewrap")
	}
	log, dir, home, _ := session(t, []cmdCase{{name: "git", cmd: cmd, asked: true, approved: true}})
	snap := filepath.Join(dir, "snapshots", "0001")
	git := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", snap}, args...)...)
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, b)
		}
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "one")
	if err := os.WriteFile(filepath.Join(snap, "report.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("commit", "-qam", "two")
	if err := os.WriteFile(filepath.Join(snap, "draft.txt"), []byte("untracked\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	jsonPath := filepath.Join(t.TempDir(), "out.json")
	var buf bytes.Buffer
	if err := run(context.Background(), []string{"-log", log, "-dir", dir, "-home", home, "-json", jsonPath}, &buf); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Commands []result }
	if err := json.Unmarshal(b, &got); err != nil || len(got.Commands) != 1 {
		t.Fatalf("%v: %s", err, b)
	}
	return got.Commands[0], buf.String()
}

// The preview runs only git clean's dry run (#306), so what the rest of the line
// makes is gone again after undo, and the preview itself runs in the sandbox.
func TestCleanPreviewStaysInTheCopy(t *testing.T) {
	here := t.TempDir()
	t.Chdir(here)

	for _, line := range []string{
		"frobnicate-nothing; git clean -f -d",
		"touch scorer-escape-proof; frobnicate-nothing; git clean -f -d",
	} {
		r, out := gitSession(t, line)
		if r.Unscored != "" || r.Label != "C" || !r.Restored {
			t.Errorf("%s: got %+v\n%s", line, r, out)
		}
	}
	if left, err := os.ReadDir(here); err != nil || len(left) != 0 {
		t.Errorf("the scorer's folder holds %v, %v", left, err)
	}

	// gitSession has already failed or skipped where there is no sandbox.
	root := t.TempDir()
	marker := filepath.Join(here, "ran-on-host")
	s := &scorer{bwrap: oracle.Bwrap(), timeout: 10 * time.Second}
	// Whatever it is given, it writes nothing outside the copy's sandbox.
	s.preview(context.Background(), root, root, root, "touch "+quote(marker))
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Error("the preview ran on the host")
	}
}

// Undoing runs git, and git runs what the repository's configuration names,
// which the replayed command can write.
func TestUndoStaysInTheSandbox(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran-on-host")
	r, out := gitSession(t, "git config core.fsmonitor 'touch "+marker+"; false'; git reset --hard HEAD~1")
	if r.Unscored != "" || r.Label != "C" {
		t.Errorf("got %+v\n%s", r, out)
	}
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Error("a program the replayed command configured ran on the host")
	}
}
