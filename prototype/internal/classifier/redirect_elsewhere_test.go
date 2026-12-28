package classifier

import (
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

// A name the line writes somewhere else is not saved from here: undo would put
// an old copy over a file the line never wrote. The person is told instead.
func TestRedirectWrittenElsewhereIsNotSaved(t *testing.T) {
	wd := t.TempDir()
	t.Setenv("HOME", wd)
	for _, line := range []string{
		"cd sub && date > a && date > b",
		"builtin cd sub; date > a",
		"command cd sub; date > a",
		"command -p cd sub; date > a",
		"pushd sub; date > a",
		"popd; date > a",
		"env -C sub bash -c 'date > a'",
		"env -iC sub bash -c 'date > a'",
		"env --chdir=sub bash -c 'date > a'",
		"sudo -D sub bash -c 'date > a'",
		"find . -execdir sh -c 'date > a' ';'",
		"bash -c 'cd sub; date > a'",
		"cd sub; bash -o pipefail -c 'date > a'",
		"HOME=$PWD/sub; date > ~/a",
		"export HOME=sub; date > ~/a",
		"env HOME=sub bash -c 'date > ~/a'",
	} {
		if got := ContentMutationTargets(line, wd); len(got) != 0 || !RedirectTargetsUnknown(line) {
			t.Errorf("%q saves %v, unknown=%v", line, got, RedirectTargetsUnknown(line))
		}
	}
	for _, line := range []string{"date > a; echo cd", "env X=1 date > a", "grep -C 2 x y > a", "HOME=x; date > a"} {
		if got := ContentMutationTargets(line, wd); !slices.Contains(got, filepath.Join(wd, "a")) || RedirectTargetsUnknown(line) {
			t.Errorf("%q saves %v, unknown=%v", line, got, RedirectTargetsUnknown(line))
		}
	}
	abs := filepath.Join(wd, "abs")
	if got := ContentMutationTargets("cd sub; date > "+abs, wd); !slices.Equal(got, []string{abs}) {
		t.Errorf("an absolute target after cd: %v", got)
	}
}

// Opening a FIFO with no writer blocks, so it is not among the files to copy.
func TestRedirectToAFIFOIsNotSaved(t *testing.T) {
	wd := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(wd, "p"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"date > p; date > log", "bash -o pipefail -c 'date > p'"} {
		if got := ContentMutationTargets(line, wd); slices.Contains(got, filepath.Join(wd, "p")) {
			t.Errorf("%q saves %v", line, got)
		}
	}
}

// A later in-place sed or awk is saved beside the file main saved, but a
// FIFO or a device that a following line names as its last word is not: it
// has no content to copy, and opening the pipe blocks (#589 review).
func TestLaterInPlaceEditSkipsPipesAndDevices(t *testing.T) {
	wd := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(wd, "p"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"sed -n p a; sed -i d a\ntest -p p",
		"sed -n p a; sed -i d a\nls -l /dev/zero",
		"sed -n p a; tee important < sub/a; sed -i d a\nls -l /dev/zero",
		"truncate -s0 important; sed -n p a; sed -i d a\nls -l /dev/zero",
	} {
		got := ContentMutationTargets(line, wd)
		for _, bad := range []string{filepath.Join(wd, "p"), "/dev/zero"} {
			if slices.Contains(got, bad) {
				t.Errorf("%q saves %v, which has no content to copy", line, got)
			}
		}
	}
}
