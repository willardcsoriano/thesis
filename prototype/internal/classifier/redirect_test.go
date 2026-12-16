package classifier

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestRedirectFormsNameTheFileTheyTruncate(t *testing.T) {
	const findLine = `find . -name '*.log' -exec rm -f {} + 2>/dev/null`
	for cmd, want := range map[string][]string{
		"cmd 2>/dev/null":    nil,
		"make 2>&1 | less":   nil,
		"ls >/dev/null 2>&1": nil,
		"ls &>/dev/null":     nil,
		"echo oops >&2":      nil,
		"date >> log":        nil,
		"date &>> log":       nil,
		findLine:             nil,
		`echo hi > "$OUT"`:   nil,
		"ls <>f":             nil,
		// A '>' the parse found no redirect at may be in a script it did
		// not read, so the word after it is saved. Where it is not, the name
		// is usually of no file and nothing is saved.
		`echo "a > b"`:                    {"/wd/b"},
		"awk 'NR>5' f":                    {"/wd/5 f"},
		"echo 'unterminated > f":          {"/wd/f"},
		"bash -o pipefail -c 'date > a'":  {"/wd/a"},
		"bash -eo pipefail -c 'date > a'": {"/wd/a"},
		"bash -c -- 'date > a'":           {"/wd/a"},
		"bash <<< 'date > a'":             {"/wd/a"},
		`eval date \> a`:                  {"/wd/a"},
		"flock l -c 'date > a'":           {"/wd/a"},
		"su root -c 'date > a'":           {"/wd/a"},
		"ksh -c 'date > a'":               {"/wd/a"},
		"script -qc 'date > a'":           {"/wd/a"},
		"ksh -c 'date > a' 2>/dev/null":   nil,
		"date > x; ksh -c 'date > a'":     {"/wd/x", "/wd/a"},
		"sed -i s/a/b/ f > a":             {"/wd/f", "/wd/a"},
		"sed -i s/a/b/ f >>log; date > x": {"/wd/f", "/wd/x"},
		"date >| x":                       {"/wd/x"},
		"date &> x":                       {"/wd/x"},
		"date 2> x":                       {"/wd/x"},
		"date >& x":                       {"/wd/x"},
		"date > x 2>&1":                   {"/wd/x"},
		"date > x 2>/dev/null":            {"/wd/x"},
		`date > "a b"`:                    {"/wd/a b"},
		`bash -c 'date > x 2>/dev/null'`:  {"/wd/x"},
		`sudo sh -c "date > x"`:           {"/wd/x"},
		`eval 'date > x'`:                 {"/wd/x"},
		"make 2>&1 | tee log":             {"/wd/log"},
		"sed -i s/a/b/ f 2>/dev/null":     {"/wd/f"},
		"truncate -s 0 f 2>/dev/null":     {"/wd/f"},
	} {
		if got := ContentMutationTargets(cmd, "/wd"); !reflect.DeepEqual(got, want) {
			t.Errorf("ContentMutationTargets(%q) = %q, want %q", cmd, got, want)
		}
	}
}

func TestARedirectIsNotAnArgument(t *testing.T) {
	for _, cmd := range []string{
		"rm a 2>/dev/null",
		"rm a 2>&1",
		"rm 2>&1 a",
		"rm a &>log",
		"rm a >>log",
		`bash -c 'rm a 2>/dev/null'`,
		`bash -c 'rm a '`,
	} {
		if got := TrashTargets(cmd, "/wd"); !reflect.DeepEqual(got, []string{"/wd/a"}) {
			t.Errorf("TrashTargets(%q) = %q, want /wd/a alone", cmd, got)
		}
	}
	// A here-string is where xargs gets the operand, so it is still backed up.
	for _, cmd := range []string{"xargs -I{} rm {} <<< a", "xargs -I{} rm {} <<< a 2>/dev/null"} {
		if got := TrashTargets(cmd, "/wd"); !slices.Contains(got, "/wd/a") || slices.Contains(got, "/dev/null") {
			t.Errorf("TrashTargets(%q) = %q, want /wd/a among them", cmd, got)
		}
	}
	// What a redirect's substitution runs is still read.
	for _, cmd := range []string{"echo > >(rm a)", "cat < <(rm a)"} {
		if got := TrashTargets(cmd, "/wd"); len(got) == 0 {
			t.Errorf("TrashTargets(%q) found no deletion", cmd)
		}
	}

	const findLine = `find . -name '*.log' -exec rm -f {} + 2>/dev/null`
	if got := TrashTargets(findLine, "/wd"); got != nil {
		t.Errorf("TrashTargets(find line) = %q, want none", got)
	}
	if !DeletionTargetsUnresolvable(findLine, "/wd") {
		t.Errorf("the find line is not reported as beyond undo")
	}
	if Protected(findLine, "/wd") {
		t.Errorf("the find line is reported as protected")
	}

	wd := t.TempDir()
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(wd, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, cmd := range []string{"cp a b 2>/dev/null", "cp a b >>log"} {
		if got, ok := CpOverwriteTarget(cmd, wd); !ok || got != filepath.Join(wd, "b") {
			t.Errorf("CpOverwriteTarget(%q) = %q, %v, want b", cmd, got, ok)
		}
	}
	if got, ok := RawWriteOverwriteTarget("mkfs.ext4 b > log", wd); !ok || got != filepath.Join(wd, "b") {
		t.Errorf("mkfs target = %q, %v, want b", got, ok)
	}
}

// The verdicts are the list baseline's and do not move.
func TestRedirectReadingLeavesClassifyAlone(t *testing.T) {
	for _, cmd := range []string{"ls 2>/dev/null", "make 2>&1", "awk 'NR>5' f"} {
		if v, reason := Classify(cmd); v != Irreversible || reason != ReasonTruncatingRedirect {
			t.Errorf("Classify(%q) = %v %q", cmd, v, reason)
		}
	}
}
