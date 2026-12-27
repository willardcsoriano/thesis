package classifier

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSubstitutionCommands(t *testing.T) {
	for _, c := range []struct {
		line string
		want []string
		ok   bool
	}{
		{"rm a; ls", nil, true},
		{"x=$(cp a important); rm u", []string{"cp a important"}, true},
		{"rm u > >(rm a); sleep 1", []string{"rm a"}, true},
		{"rm u <<< $(rm a)", []string{"rm a"}, true},
		{"cat <(cp a b) > /dev/null", []string{"cp a b"}, true},
		{"x=`cp a important`; rm u", []string{"cp a important"}, true},
		{`echo "$(cp a b)"`, []string{"cp a b"}, true},
		{"echo $(cd sub; rm a; ls)", []string{"cd sub", "rm a", "ls"}, true},
		{"echo $(echo $(rm a))", []string{"echo $(rm a)", "rm a"}, true},
		{"echo $(true && rm a | cat)", []string{"true", "rm a", "cat"}, true},
		// An if inside a substitution is read by its commands, not as a whole.
		{"echo $(if true; then rm a; fi)", []string{"true", "rm a"}, true},
		// The shell takes a backslash off before it parses backquotes.
		{"echo `rm \\\"a b\\\"`", []string{`rm \"a b\"`}, false},
		// A line that does not parse cannot be cut up.
		{"echo $(rm a", nil, false},
		{"echo 'unclosed", nil, true},
	} {
		got, ok := SubstitutionCommands(c.line)
		if ok != c.ok || !slices.Equal(got, c.want) {
			t.Errorf("SubstitutionCommands(%q) = %q, %v; want %q, %v", c.line, got, ok, c.want, c.ok)
		}
	}
}

func TestClassifyForDirReadsACpInsideASubstitution(t *testing.T) {
	wd := t.TempDir()
	for _, name := range []string{"a", "important"} {
		if err := os.WriteFile(filepath.Join(wd, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for line, want := range map[string]Verdict{
		"v=$(cp a important)":         Irreversible,
		"x=`cp a important`; echo ok": Irreversible,
		"cat <(cp a important)":       Irreversible,
		"v=$(cp a fresh)":             Reversible,
		"v=$(cp a important) || true": Irreversible,
		"echo $(date)":                Reversible,
	} {
		if got, reason := ClassifyForDir(line, wd); got != want {
			t.Errorf("ClassifyForDir(%q) = %v (%s), want %v", line, got, reason, want)
		}
	}
}
