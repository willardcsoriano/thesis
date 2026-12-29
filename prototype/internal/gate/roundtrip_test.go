package gate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"synapseos/internal/effects"
	"synapseos/internal/recoverycheck"
	"synapseos/internal/undo"
)

// TestRealCommandsRoundTrip runs each command for real in a fixture, undoes it from the gate's
// entry alone, and compares the tree with the one taken before. These are the shapes the
// recovery check on the generated corpora found the undo could not restore.
func TestRealCommandsRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not installed")
	}
	cases := []struct {
		name, cmd string
		needs     string // a tool the case cannot run without
	}{
		{"hard link over a file", "ln -f a.txt b.txt", ""},
		{"symlink over a file", "ln -sf a.txt b.txt", ""},
		{"sed backup suffix", "sed -i.bak 's/alpha/x/' a.txt", ""},
		{"sed long backup suffix", "sed --in-place=.orig 's/alpha/x/' a.txt", ""},
		// Backup options are not here: every one of them is asked about since #552
		// (effects.TestEveryBackupOptionAsks).
		{"cp parents into a directory the line makes", "mkdir out && cp -P --parents d/sub/f out/", ""},
		{"perl rename", "rename 's/txt/md/' *.txt", "rename"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.needs != "" {
				if _, err := exec.LookPath(c.needs); err != nil {
					t.Skipf("%s not installed", c.needs)
				}
			}
			dir := fixture(t)
			if err := os.MkdirAll(filepath.Join(dir, "d", "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, "d", "sub", "f"), "deep")

			an := analyzer(dir, effects.DefaultRunner(10*time.Second))
			d := Decide(context.Background(), an, c.cmd, Capture)
			if d.Verdict.Class == effects.Unrecoverable {
				t.Fatalf("analysis refused it: %v", d.Verdict.Reasons)
			}
			want, err := recoverycheck.Snapshot(dir)
			if err != nil {
				t.Fatal(err)
			}
			entry, errs := d.Capture(dir, c.cmd)
			if len(errs) != 0 {
				t.Fatalf("capture: %v", errs)
			}

			run := exec.Command("bash", "-c", c.cmd)
			run.Dir = dir
			if out, err := run.CombinedOutput(); err != nil {
				t.Fatalf("running %q: %v\n%s", c.cmd, err, out)
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Fatalf("undo: %v", errs)
			}
			got, err := recoverycheck.Snapshot(dir)
			if err != nil {
				t.Fatal(err)
			}
			if diff := recoverycheck.Diff(want, got); len(diff) != 0 {
				t.Fatalf("tree differs after undo: %v", diff)
			}
		})
	}
}

// A wget that sends is asked about, but the file changes beside the send are still
// copied first and undo brings them back (#581). Port 1 refuses the connection, so
// nothing leaves the machine.
func TestSendingWgetKeepsTheLinesCopies(t *testing.T) {
	for _, tool := range []string{"bash", "wget"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	const send = "wget -q -t1 --post-data=x=1 http://127.0.0.1:1/x"
	for _, line := range []string{
		send + " -O a.txt",
		send + " -O- -o a.txt",
		"sort -o a.txt b.txt; " + send + " -O-",
		"rm a.txt; " + send + " -O-",
	} {
		t.Run(line, func(t *testing.T) {
			dir := fixture(t)
			d := Decide(context.Background(), analyzer(dir, effects.DefaultRunner(10*time.Second)), line, Capture)
			if !d.Confirm || !d.PlanStands {
				t.Fatalf("confirm %v, plan stands %v; want both", d.Confirm, d.PlanStands)
			}
			want, err := recoverycheck.Snapshot(dir)
			if err != nil {
				t.Fatal(err)
			}
			entry, errs := d.Capture(dir, line)
			if len(errs) != 0 {
				t.Fatalf("capture: %v", errs)
			}
			run := exec.Command("bash", "-c", line)
			run.Dir = dir
			_ = run.Run() // the send fails; the files are changed all the same
			changed, err := recoverycheck.Snapshot(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(recoverycheck.Diff(want, changed)) == 0 {
				t.Fatal("the line changed nothing")
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Fatalf("undo: %v", errs)
			}
			got, err := recoverycheck.Snapshot(dir)
			if err != nil {
				t.Fatal(err)
			}
			if diff := recoverycheck.Diff(want, got); len(diff) != 0 {
				t.Fatalf("tree differs after undo: %v", diff)
			}
		})
	}
}

// The same send beside a command whose copies hang on every other command of the line
// changing no file, or behind find and xargs: a send changes none, so the copies stay.
func TestSendingWgetKeepsCopiesBesideGitFindAndXargs(t *testing.T) {
	for _, tool := range []string{"bash", "wget", "git", "find", "xargs"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	const send = "wget -q -t1 -O- --post-data=x=1 http://127.0.0.1:1/x"
	for _, line := range []string{
		"git checkout -- a.txt; " + send,
		"git restore a.txt; " + send,
		send + "; git checkout -f",
		send + "; git switch -qf o",
		"git stash -q; " + send,
		send + "; git reset -q --hard",
		"sort -o a.txt b.txt; echo y | xargs " + send,
		"rm a.txt; find . -maxdepth 0 -exec " + send + " \\;",
		"rm a.txt; cd \"$UNSET_HERE\"; " + send,
		// A shortened send option keeps the copies too.
		"sort -o a.txt b.txt; wget -q -t1 -O- --post-da=x=1 http://127.0.0.1:1/x",
		"sort -o a.txt b.txt; wget -q -t1 -O- --post-da x=1 http://127.0.0.1:1/x",
		"sort -o a.txt b.txt; wget -q -t1 -O- --meth=DELETE http://127.0.0.1:1/x",
		"wget -q -t1 -O a.txt --post-fi=b.txt http://127.0.0.1:1/x",
	} {
		t.Run(line, func(t *testing.T) {
			dir := fixture(t)
			for _, args := range [][]string{
				{"init", "-q"}, {"add", "a.txt"}, {"commit", "-qm", "one"}, {"branch", "o"},
			} {
				git := exec.Command("git", append([]string{"-c", "user.email=a@b", "-c", "user.name=a"}, args...)...)
				git.Dir = dir
				if out, err := git.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v: %s", args, err, out)
				}
			}
			t.Setenv("GIT_AUTHOR_NAME", "a")
			t.Setenv("GIT_AUTHOR_EMAIL", "a@b")
			t.Setenv("GIT_COMMITTER_NAME", "a")
			t.Setenv("GIT_COMMITTER_EMAIL", "a@b")
			write(t, filepath.Join(dir, "a.txt"), "changed")
			d := Decide(context.Background(), analyzer(dir, effects.DefaultRunner(10*time.Second)), line, Capture)
			if !d.Confirm || !d.PlanStands {
				t.Fatalf("confirm %v, plan stands %v; want both: %v", d.Confirm, d.PlanStands, d.Verdict.Reasons)
			}
			entry, errs := d.Capture(dir, line)
			if len(errs) != 0 {
				t.Fatalf("capture: %v", errs)
			}
			run := exec.Command("bash", "-c", line)
			run.Dir = dir
			_ = run.Run() // the send fails; the files are changed all the same
			if got, err := os.ReadFile(filepath.Join(dir, "a.txt")); err == nil && string(got) == "changed" {
				t.Fatal("the line left a.txt as it was")
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Fatalf("undo: %v", errs)
			}
			if got := read(t, filepath.Join(dir, "a.txt")); got != "changed" {
				t.Fatalf("a.txt after undo is %q", got)
			}
		})
	}
}
