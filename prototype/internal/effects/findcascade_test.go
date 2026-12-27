package effects

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// nestedEmpty makes a tree where removing one empty folder empties the one above it:
//
//	up/inner/        (empty)
//	up/kept.txt      (not in the tree for `half`)
//	half/inner/      (empty), half/file
//	top/mid/leaf/    (empty)
//	flat/            (empty)
func nestedEmpty(t *testing.T) string {
	t.Helper()
	wd := t.TempDir()
	for _, d := range []string{"up/inner", "half/inner", "top/mid/leaf", "flat", "named/sub"} {
		if err := os.MkdirAll(filepath.Join(wd, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(wd, "half", "file"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return wd
}

func removals(wd string, a *Analysis) []string {
	var out []string
	for _, l := range rel(wd, a) {
		if strings.HasPrefix(l, "remove ") {
			out = append(out, strings.TrimPrefix(l, "remove "))
		}
	}
	return out
}

func TestFindEmptyDeleteNamesTheFoldersItEmpties(t *testing.T) {
	cases := []struct {
		cmd  string
		want []string
	}{
		// -delete is depth first: a folder is empty by the time find reaches it.
		{"find . -empty -type d -delete", []string{"flat", "half/inner", "named/sub", "named", "top", "top/mid", "top/mid/leaf", "up", "up/inner"}},
		{"find . -type d -empty -delete", []string{"flat", "half/inner", "named/sub", "named", "top", "top/mid", "top/mid/leaf", "up", "up/inner"}},
		{"find top -empty -delete", []string{"top", "top/mid", "top/mid/leaf"}},
		// find does not delete the starting folder "." itself, and a folder that keeps a file stays.
		{"find half -empty -delete", []string{"half/inner"}},
		// -depth with rmdir has the same order.
		{"find top -depth -empty -type d -exec rmdir {} \\;", []string{"top", "top/mid", "top/mid/leaf"}},
		// the other tests of the chain still apply to the folder that empties
		{"find . -name '[ns]*' -empty -type d -delete", []string{"named", "named/sub"}},
	}
	for _, c := range cases {
		wd := nestedEmpty(t)
		a := analyze(t, wd, c.cmd, true)
		got := removals(wd, a)
		if !reflect.DeepEqual(got, sortedCopy(c.want)) {
			t.Errorf("%s:\n got  %v\n want %v\n issues %v", c.cmd, got, sortedCopy(c.want), a.Issues)
		}
	}
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// Without -delete or -depth find visits a folder before what is in it, so the folder is
// not yet empty when it is reached and is not removed by the same walk.
func TestFindEmptyWithoutDepthDoesNotCascade(t *testing.T) {
	for cmd, want := range map[string][]string{
		"find top -empty -type d -exec rmdir {} \\;": {"top/mid/leaf"},
		"find top -empty -type d -exec rmdir {} +":   {"top/mid/leaf"},
		// + batches to the end of the walk, so even with -depth nothing is empty in time
		"find top -depth -empty -type d -exec rmdir {} +": {"top/mid/leaf"},
	} {
		wd := nestedEmpty(t)
		a := analyze(t, wd, cmd, true)
		if got := removals(wd, a); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v (issues %v)", cmd, got, want, a.Issues)
		}
	}
}

// An expression that is not a plain chain of tests cannot say whether the folder that
// empties matches, so a line that empties one asks.
func TestFindEmptyInAnythingButAChainAsksWhenAFolderEmpties(t *testing.T) {
	for _, cmd := range []string{
		"find top \\( -empty -o -name nothing \\) -delete",
		"find top ! -name keep -empty -delete",
		"find top -empty -delete -o -print",
	} {
		wd := nestedEmpty(t)
		a := analyze(t, wd, cmd, true)
		if len(a.Issues) == 0 {
			t.Errorf("%s: no issue raised, got %v; want a line that asks", cmd, rel(wd, a))
		}
	}
}

// What the cascade adds is still bounded by the item limit.
func TestFindEmptyCascadeRespectsTheItemLimit(t *testing.T) {
	wd := nestedEmpty(t)
	a := New(wd)
	a.Run = DefaultRunner(10 * time.Second)
	a.MaxItems = 2
	res := a.Analyze(context.Background(), "find top -empty -delete")
	if len(res.Issues) == 0 {
		t.Errorf("no issue raised, got %v; want a line that asks", rel(wd, res))
	}
}

// rmdir removes a folder its own earlier operands have emptied.
func TestRmdirSeesWhatEarlierOperandsRemove(t *testing.T) {
	for cmd, want := range map[string][]string{
		"rmdir top/mid/leaf top/mid top":      {"top", "top/mid", "top/mid/leaf"},
		"rmdir top/mid/leaf && rmdir top/mid": {"top/mid", "top/mid/leaf"},
		"rmdir top/mid top/mid/leaf":          {"top/mid/leaf"}, // top/mid is not empty yet: it fails
		"rmdir half/inner half":               {"half/inner"},   // half keeps its file
	} {
		wd := nestedEmpty(t)
		a := analyze(t, wd, cmd, false)
		if got := removals(wd, a); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", cmd, got, want)
		}
	}
}

// A folder that holds only what an earlier part of the line made and then removed is
// empty when rmdir reaches it, so it is captured (#518 review). The sandbox gives the
// folder its mode back; here the removal must be listed.
func TestRmdirCapturesAFolderWhoseNewChildTheLineRemoved(t *testing.T) {
	for _, cmd := range []string{
		"mkdir flat/n && rmdir flat/n flat",
		"mkdir flat/n && rmdir flat/n && rmdir flat",
		"mkdir flat/n; rmdir flat/n; rmdir flat",
		"mkdir -p flat/n/m && rmdir flat/n/m flat/n flat",
		"mkdir flat/n && echo x > flat/n/f && rm flat/n/f && rmdir flat/n flat",
	} {
		wd := nestedEmpty(t)
		a := analyze(t, wd, cmd, false)
		got := removals(wd, a)
		found := false
		for _, p := range got {
			if p == "flat" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: removals %v do not name flat, so undo would not restore its mode", cmd, got)
		}
	}
}
