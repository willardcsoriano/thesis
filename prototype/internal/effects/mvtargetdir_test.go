package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mv -T onto an empty directory replaces it. A content capture skips a directory, so the
// plan must trash the folder, or undo would not bring it back (#475).
func TestMvOntoEmptyDirectoryTrashesIt(t *testing.T) {
	wd := t.TempDir()
	for _, d := range []string{"emptyd", "emptyd2", "full/sub", "nonempty"} {
		if err := os.MkdirAll(filepath.Join(wd, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for p, b := range map[string]string{"full/k": "k", "full/sub/s": "s", "nonempty/z": "z", "afile": "f"} {
		if err := os.WriteFile(filepath.Join(wd, p), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	captures := func(line string) []string {
		a := analyze(t, wd, line, false)
		var out []string
		for _, c := range a.Plan().Captures {
			out = append(out, string(c.Mechanism)+" "+strings.TrimPrefix(c.Path, wd+"/"))
		}
		return out
	}
	has := func(got []string, want string) bool {
		for _, g := range got {
			if g == want {
				return true
			}
		}
		return false
	}

	for _, line := range []string{
		"mv -T full emptyd",
		"mv --no-target-directory full emptyd",
		"mv -fT full emptyd",
		"mv -T full/sub emptyd",
		"mv -T emptyd emptyd2",
		"mv -T full emptyd && rm -r emptyd",
	} {
		got := captures(line)
		if !has(got, "trash emptyd") && !has(got, "trash emptyd2") {
			t.Errorf("%q: plan %v does not trash the directory the move replaces", line, got)
		}
		if has(got, "content emptyd") || has(got, "content emptyd2") {
			t.Errorf("%q: plan %v takes a content capture of a directory, which restores nothing", line, got)
		}
	}

	// A chain that removes the moved folder afterwards must still keep its contents.
	if got := captures("mv -T full emptyd && rm -r emptyd"); !has(got, "trash full") {
		t.Errorf("a removal after the move must trash the moved folder's original: %v", got)
	}

	// A folder an earlier part of the line filled cannot be told to be empty: ask.
	a := analyze(t, wd, "mv -T full emptyd; mv -T emptyd2 emptyd", false)
	if v := a.Verdict(); v.Class == Recoverable || v.Class == RecoverableWithCapture {
		t.Errorf("a move onto a folder the line just filled must ask, got %v %v", v.Class, v.Reasons)
	}

	// Controls: a free name, a file target and a plain directory move capture no folder.
	for _, line := range []string{"mv -T full newname", "mv full emptyd", "mv -T afile emptyd2x"} {
		if got := captures(line); has(got, "trash emptyd") || has(got, "trash emptyd2") {
			t.Errorf("%q: plan %v trashes a folder the move does not replace", line, got)
		}
	}
}
