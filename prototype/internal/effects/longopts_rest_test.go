package effects

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The rules that read their options by full name (mv, rm, rmdir, mkdir, touch, truncate,
// tee, shred, sort, uniq) read an abbreviation as the option it abbreviates (#491), as
// cp, ln and install do since #472.
func TestAbbreviatedLongOptionsOfTheOtherRulesReadAsTheFullOption(t *testing.T) {
	wd := fixture(t)
	os.MkdirAll(filepath.Join(wd, "d", "sub"), 0o755)
	os.WriteFile(filepath.Join(wd, "d", "a.txt"), []byte("old\n"), 0o644)
	os.WriteFile(filepath.Join(wd, "d", "sub", "x"), []byte("x\n"), 0o644)
	os.MkdirAll(filepath.Join(wd, "emptyd"), 0o755)
	os.MkdirAll(filepath.Join(wd, "dir_b"), 0o755)
	os.Symlink("dir_b", filepath.Join(wd, "lnk"))
	os.WriteFile(filepath.Join(wd, "in.txt"), []byte("1 x\n2 x\n"), 0o644)

	for _, pair := range [][2]string{
		// the three lines of the issue
		{"mv --target-dir=d a.txt", "mv --target-directory=d a.txt"},
		{"rm --recurs d", "rm --recursive d"},
		{"mv --no-t a.txt lnk", "mv --no-target-directory a.txt lnk"},
		// other prefixes and the other rules
		{"mv --target-d d a.txt", "mv --target-directory d a.txt"},
		{"mv --backup=simple --suffix .bak a.txt b.txt", "mv --backup=simple --suffix=.bak a.txt b.txt"},
		{"mv --force --suff=.bak a.txt b.txt", "mv --force --suffix=.bak a.txt b.txt"},
		{"mv --no-cl a.txt b.txt", "mv --no-clobber a.txt b.txt"},
		{"rm --rec d", "rm --recursive d"},
		{"rm --for --recurs d", "rm --force --recursive d"},
		{"rm --di emptyd", "rm --dir emptyd"},
		{"rmdir --verb emptyd", "rmdir --verbose emptyd"},
		{"rmdir --ignore-fail emptyd", "rmdir --ignore-fail-on-non-empty emptyd"},
		{"mkdir --par new/deep/er", "mkdir --parents new/deep/er"},
		{"mkdir --mod 755 newd", "mkdir --mode 755 newd"},
		{"mkdir --mode=755 --verb newd", "mkdir --mode=755 --verbose newd"},
		{"touch --no-c fresh.txt", "touch --no-create fresh.txt"},
		{"touch --ref a.txt fresh.txt", "touch --reference a.txt fresh.txt"},
		{"touch --da 2020-01-01 fresh.txt", "touch --date 2020-01-01 fresh.txt"},
		{"touch --tim=atime fresh.txt", "touch --time=atime fresh.txt"},
		{"truncate --siz 0 b.txt", "truncate --size 0 b.txt"},
		{"truncate --no-c --size=0 nothere.txt", "truncate --no-create --size=0 nothere.txt"},
		{"truncate --ref a.txt b.txt", "truncate --reference a.txt b.txt"},
		{"tee --app a.txt", "tee --append a.txt"},
		{"tee --output-e=warn a.txt", "tee --output-error=warn a.txt"},
		{"shred --iter 1 a.txt", "shred --iterations 1 a.txt"},
		{"shred --rem a.txt", "shred --remove a.txt"},
		{"sort --outp=out.txt in.txt", "sort --output=out.txt in.txt"},
		{"sort --outp out.txt in.txt", "sort --output out.txt in.txt"},
		{"sort --rev --outp in.txt in.txt", "sort --reverse --output in.txt in.txt"},
		{"sort --key 1 --outp out.txt in.txt", "sort --key 1 --output out.txt in.txt"},
		{"uniq --skip-f 1 in.txt out.txt", "uniq --skip-fields 1 in.txt out.txt"},
		{"uniq --skip-c 1 in.txt out.txt", "uniq --skip-chars 1 in.txt out.txt"},
		{"uniq --coun in.txt out.txt", "uniq --count in.txt out.txt"},
	} {
		abbr, full := analyze(t, wd, pair[0], false), analyze(t, wd, pair[1], false)
		if !reflect.DeepEqual(rel(wd, abbr), rel(wd, full)) || abbr.Verdict().Class != full.Verdict().Class {
			t.Errorf("%s: %v %v, but %s: %v %v", pair[0], rel(wd, abbr), abbr.Verdict().Class,
				pair[1], rel(wd, full), full.Verdict().Class)
		}
	}
}

// The issue's lines, by what they do: without the expansion the first read as no effect
// at all and the second as a plain move.
func TestAbbreviatedLongOptionLinesOfTheIssueHaveTheirEffects(t *testing.T) {
	wd := fixture(t)
	os.MkdirAll(filepath.Join(wd, "d"), 0o755)
	os.WriteFile(filepath.Join(wd, "d", "a.txt"), []byte("old\n"), 0o644)

	for _, tc := range []struct {
		line string
		want string // a substring of some effect
	}{
		{"mv --target-dir=d a.txt", "a.txt"},
		{"rm --recurs d", "remove d"},
	} {
		got := rel(wd, analyze(t, wd, tc.line, false))
		if !strings.Contains(strings.Join(got, "\n"), tc.want) {
			t.Errorf("%s: effects %v, want one naming %q", tc.line, got, tc.want)
		}
	}
}

// A word after `--` is an operand, and the value of an option that takes one is not read as
// an option, in these rules as in cp.
func TestLongOptionExpansionOfTheOtherRulesLeavesOperandsAlone(t *testing.T) {
	wd := fixture(t)
	os.WriteFile(filepath.Join(wd, "--recurs"), []byte("x\n"), 0o644)
	os.MkdirAll(filepath.Join(wd, "d"), 0o755)

	if got := rel(wd, analyze(t, wd, "rm -- --recurs", false)); !reflect.DeepEqual(got, []string{"remove --recurs"}) {
		t.Errorf("rm -- --recurs: %v, want the file named --recurs removed", got)
	}
	// "--recurs" is the suffix's value here, so a.txt moves onto b.txt and the backup is
	// named after it: nothing asks about an unknown option.
	v := analyze(t, wd, "mv --suffix --recurs a.txt b.txt", false).Verdict()
	if v.Class == Unrecoverable && strings.Contains(strings.Join(v.Reasons, " "), "--recurs") {
		t.Errorf("a value was read as an option: %v", v.Reasons)
	}
	// an option taking its value only after "=" leaves the next word an operand
	if got := rel(wd, analyze(t, wd, "mv --backup a.txt d/", false)); !strings.Contains(strings.Join(got, "\n"), "create d/a.txt") {
		t.Errorf("mv --backup a.txt d/: %v, want a.txt moved into d", got)
	}
}

// A long option the command does not have, or that fits several, asks; one that fits a
// single option is read as it.
func TestUnknownOrAmbiguousLongOptionOfTheOtherRulesAsks(t *testing.T) {
	wd := fixture(t)
	os.MkdirAll(filepath.Join(wd, "emptyd"), 0o755)
	for _, cmd := range []string{
		"mv --n a.txt b.txt", // --no-clobber, --no-copy, --no-target-directory
		"mv --nonsense a.txt b.txt",
		"rm --nonsense b.txt",
		"rm --f --nonsense b.txt",
		"rmdir --nonsense emptyd",
		"mkdir --nonsense newd",
		"touch --nonsense b.txt",
		"touch --no b.txt", // --no-create, --no-dereference
		"truncate --nonsense b.txt",
		"tee --nonsense b.txt",
		"shred --nonsense b.txt",
		"sort --nonsense -o out.txt in.txt",
		"uniq --nonsense in.txt out.txt",
		"uniq --s in.txt out.txt", // --skip-chars, --skip-fields
	} {
		v := analyze(t, wd, cmd, false).Verdict()
		if v.Class != Unrecoverable || !strings.Contains(strings.Join(v.Reasons, " "), "is not an option this analysis knows, or is ambiguous") {
			t.Errorf("%s: %v %v, want it to ask about the option", cmd, v.Class, v.Reasons)
		}
	}
	for _, cmd := range []string{
		"mv --b a.txt b.txt", // --backup only
		"rm --no b.txt",      // --no-preserve-root only
		"truncate --s 0 b.txt",
		"sort --o out.txt in.txt",
	} {
		v := analyze(t, wd, cmd, false).Verdict()
		if strings.Contains(strings.Join(v.Reasons, " "), "is not an option this analysis knows") {
			t.Errorf("%s: asked about an option with one match: %v", cmd, v.Reasons)
		}
	}
}
