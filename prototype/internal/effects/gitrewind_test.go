package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rewindRepo is a three-commit repository with one clean and one dirty tracked file.
func rewindRepo(t *testing.T) string {
	t.Helper()
	wd := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := execIn(wd, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	put := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(wd, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	for i, body := range []string{"1\n", "2\n", "3\n"} {
		put("clean.txt", body)
		put("dirty.txt", body)
		run("add", ".")
		run("commit", "-qm", "c"+string(rune('1'+i)))
	}
	put("dirty.txt", "edited\n")
	return wd
}

func capturesOf(a *Analysis) map[Mechanism][]Capture {
	out := map[Mechanism][]Capture{}
	for _, c := range a.Plan().Captures {
		out[c.Mechanism] = append(out[c.Mechanism], c)
	}
	return out
}

// A reset that moves the branch records the commit it came from, as an inverse
// that puts the branch ref back and leaves the index to its own capture.
func TestGitResetMovesRefIsPlanned(t *testing.T) {
	wd := rewindRepo(t)
	head, err := execIn(wd, "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.TrimSpace(string(head))

	for _, cmd := range []string{"git reset --soft HEAD~1", "git reset HEAD~1", "git reset --mixed HEAD~2"} {
		a := analyze(t, wd, cmd, true)
		if a.Verdict().Class == Unrecoverable {
			t.Fatalf("%s: should be recoverable, got %+v", cmd, a.Verdict())
		}
		inv := capturesOf(a)[Inverse]
		if len(inv) != 1 {
			t.Fatalf("%s: want one inverse capture, got %+v", cmd, a.Plan().Captures)
		}
		got := strings.Join(inv[0].Inverse[0], " ")
		if !strings.HasSuffix(got, "reset --soft "+sha) {
			t.Fatalf("%s: inverse %q does not return to %s", cmd, got, sha)
		}
	}
}

// Only --soft leaves the index alone: every other reset and every checkout from a
// revision rewrites it, so its bytes are captured.
func TestGitIndexIsCapturedWhenItChanges(t *testing.T) {
	wd := rewindRepo(t)
	index := filepath.Join(wd, ".git", "index")
	hasIndex := func(a *Analysis) bool {
		for _, c := range capturesOf(a)[Content] {
			if c.Path == index {
				return true
			}
		}
		return false
	}
	for _, cmd := range []string{
		"git reset HEAD~1", "git reset --mixed HEAD~1", "git reset -q HEAD~1",
		"git checkout HEAD~1 -- clean.txt", "git restore --source=HEAD~1 clean.txt",
		"git restore --staged clean.txt",
	} {
		if !hasIndex(analyze(t, wd, cmd, true)) {
			t.Errorf("%s: index not captured", cmd)
		}
	}
	if hasIndex(analyze(t, wd, "git reset --soft HEAD~1", true)) {
		t.Error("git reset --soft leaves the index alone; capturing it is wasted bytes")
	}
}

// A checkout from a revision rewrites a clean file too, which the dirty-file
// capture used by reset --hard would never see.
func TestGitCheckoutFromRevCapturesCleanFile(t *testing.T) {
	wd := rewindRepo(t)
	clean := filepath.Join(wd, "clean.txt")
	for _, cmd := range []string{
		"git checkout HEAD~1 -- clean.txt", "git checkout HEAD~1 clean.txt",
		"git restore --source=HEAD~1 clean.txt", "git restore -s HEAD~2 clean.txt",
	} {
		a := analyze(t, wd, cmd, true)
		found := false
		for _, c := range capturesOf(a)[Content] {
			found = found || c.Path == clean
		}
		if !found {
			t.Errorf("%s: clean.txt is rewritten but not captured: %+v", cmd, a.Plan().Captures)
		}
	}
}

// Nothing is rewritten when the revision is the one already checked out, or no path
// is named: those lines stay free of captures.
func TestGitRewindNoOpsStayEmpty(t *testing.T) {
	wd := rewindRepo(t)
	for _, cmd := range []string{"git reset --soft", "git reset --soft HEAD", "git checkout HEAD -- clean.txt"} {
		a := analyze(t, wd, cmd, true)
		for _, c := range a.Plan().Captures {
			if c.Mechanism == Inverse {
				t.Errorf("%s: unexpected inverse capture %+v", cmd, c)
			}
			if c.Mechanism == Content && c.Path == filepath.Join(wd, "clean.txt") {
				t.Errorf("%s: captured an unchanged file", cmd)
			}
		}
	}
}

// --keep and --merge rewrite the working tree by rules this analysis does not model,
// so they ask instead of being called recoverable.
func TestGitResetKeepAndMergeAsk(t *testing.T) {
	wd := rewindRepo(t)
	for _, cmd := range []string{"git reset --keep HEAD~1", "git reset --merge HEAD~1"} {
		if a := analyze(t, wd, cmd, true); a.Verdict().Class != Unrecoverable {
			t.Errorf("%s: want Unrecoverable, got %+v", cmd, a.Verdict())
		}
	}
}

// An unresolvable revision is never guessed at: the old behaviour (no capture of
// anything beyond the dirty files) must not turn into a silent empty plan.
func TestGitResetUnknownRevisionIsNotRecoverableByGuess(t *testing.T) {
	wd := rewindRepo(t)
	a := analyze(t, wd, "git reset --soft nosuchref", true)
	if len(capturesOf(a)[Inverse]) != 0 {
		t.Fatalf("an unknown revision produced an inverse: %+v", a.Plan().Captures)
	}
}
