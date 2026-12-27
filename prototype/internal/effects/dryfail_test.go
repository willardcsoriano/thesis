package effects

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// failedListing reports whether the analysis stopped as unresolved because a
// dry-run listing failed, which is what asks the user instead of guessing.
func failedListing(a *Analysis) bool {
	for _, is := range a.Issues {
		if is.Kind == IssueUnresolved && strings.Contains(is.Reason, "failed while listing") {
			return true
		}
	}
	return false
}

// statusRunner answers a dry run with the given output and exit status, keyed by
// the command inside the status wrapper, and records every argv it was asked for.
func statusRunner(answers map[string][2]string, seen *[][]string) Runner {
	return func(_ context.Context, _ string, argv []string) ([]byte, error) {
		inner, ok := unwrapDry(argv)
		if seen != nil {
			*seen = append(*seen, inner)
		}
		if !ok {
			return nil, exec.ErrNotFound
		}
		ans, ok := answers[strings.Join(inner, " ")]
		if !ok {
			return nil, exec.ErrNotFound
		}
		return []byte(ans[0] + dryStatus + ans[1] + "\n"), nil
	}
}

func need(t *testing.T, tool string) {
	t.Helper()
	if _, err := exec.LookPath(tool); err != nil {
		t.Fatalf("%s is needed on this machine to reproduce the real tool's behaviour: %v", tool, err)
	}
}

// A truncated archive makes tar and unzip list the members they could read and
// then fail. The listing so far must not stand for "everything the command writes".
func TestTruncatedArchiveListingAsks(t *testing.T) {
	need(t, "tar")
	need(t, "unzip")
	wd := t.TempDir()

	var tb bytes.Buffer
	tw := tar.NewWriter(&tb)
	for _, n := range []string{"one.txt", "two.txt", "three.txt"} {
		body := strings.Repeat(n, 600)
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	// Cut inside the last member's data, so the first two list cleanly and the rest fails.
	if err := os.WriteFile(filepath.Join(wd, "cut.tar"), tb.Bytes()[:tb.Len()-9000], 0o644); err != nil {
		t.Fatal(err)
	}

	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	for _, n := range []string{"one.txt", "two.txt"} {
		w, _ := zw.Create(n)
		w.Write([]byte(n))
	}
	zw.Close()
	// Cut off the central directory: unzip -Z1 cannot list it.
	if err := os.WriteFile(filepath.Join(wd, "cut.zip"), zb.Bytes()[:zb.Len()/2], 0o644); err != nil {
		t.Fatal(err)
	}

	for _, cmd := range []string{"tar -xf cut.tar", "unzip cut.zip"} {
		a := analyze(t, wd, cmd, true)
		if !failedListing(a) {
			t.Errorf("%q: a failed listing was not reported as unresolved: effects %v issues %v", cmd, rel(wd, a), a.Issues)
		}
	}
}

// A repository whose index cannot be read makes git diff fail; git prints nothing
// on standard output, which used to read as "no file would change".
func TestBrokenGitIndexAsks(t *testing.T) {
	need(t, "git")
	wd := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = wd
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	if err := os.WriteFile(filepath.Join(wd, "f.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "f.txt")
	run("commit", "-q", "-m", "one")
	if err := os.WriteFile(filepath.Join(wd, "f.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, ".git", "index"), []byte("not an index"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"git reset --hard", "git checkout -- .", "git restore .", "git stash"} {
		a := analyze(t, wd, cmd, true)
		if !failedListing(a) {
			t.Errorf("%q: a failed git diff was not reported as unresolved: effects %v issues %v", cmd, rel(wd, a), a.Issues)
		}
	}
}

// util-linux rename -n prints nothing unless -v is given, so the adapter must ask
// for both, and must read a failure as unknown. Exit 4 is its "nothing matched".
func TestRenameAdapterAsksForVerboseAndChecksStatus(t *testing.T) {
	wd := fixture(t)
	listing := "`a.txt' -> `a.md'\n"
	key := "rename -n -v .txt .md a.txt"

	var seen [][]string
	a := New(wd)
	a.Run = statusRunner(map[string][2]string{key: {listing, "0"}}, &seen)
	res := a.Analyze(context.Background(), "rename .txt .md a.txt")
	if len(seen) == 0 || strings.Join(seen[0], " ") != key {
		t.Fatalf("the adapter ran %v, want %q", seen, key)
	}
	if failedListing(res) {
		t.Errorf("a clean listing was treated as a failure: %v", res.Issues)
	}
	if got := rel(wd, res); !strings.Contains(strings.Join(got, ","), "a.md") {
		t.Errorf("the listed rename was not modelled: %v", got)
	}

	for _, status := range []string{"1", "2", "127", ""} {
		a := New(wd)
		a.Run = statusRunner(map[string][2]string{key: {"", status}}, nil)
		res := a.Analyze(context.Background(), "rename .txt .md a.txt")
		if !failedListing(res) {
			t.Errorf("rename exit status %q with no output was not reported as unresolved: %v", status, res.Issues)
		}
	}

	// Exit 4 means no file matched: nothing would be renamed, and that is a real answer.
	a = New(wd)
	a.Run = statusRunner(map[string][2]string{"rename -n -v zzz md a.txt": {"", "4"}}, nil)
	res = a.Analyze(context.Background(), "rename zzz md a.txt")
	if failedListing(res) {
		t.Errorf("exit 4 (nothing matched) was treated as a failure: %v", res.Issues)
	}
}

// A failed apt simulation need not print an E: line; its exit status is the signal.
func TestAptSimulationFailureWithoutErrorLineAsks(t *testing.T) {
	a := New("/")
	a.Run = statusRunner(map[string][2]string{"apt-get -s install hello": {"Reading package lists...\n", "100"}}, nil)
	res := a.Analyze(context.Background(), "apt-get install -y hello")
	if !failedListing(res) {
		t.Errorf("apt-get -s exiting 100 with no E: line was not reported as unresolved: effects %v issues %v", res.Effects, res.Issues)
	}
}
