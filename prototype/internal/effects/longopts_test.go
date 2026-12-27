package effects

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// An abbreviated long option reads as the option it abbreviates (#472): the analysis of
// the abbreviation is the analysis of the full spelling, for the three commands whose
// rules look options up by full name.
func TestAbbreviatedLongOptionsReadAsTheFullOption(t *testing.T) {
	wd := fixture(t)
	os.MkdirAll(filepath.Join(wd, "dir_c", "sub"), 0o755)
	os.WriteFile(filepath.Join(wd, "dir_c", "f"), []byte("f\n"), 0o644)
	os.Symlink("dir_c", filepath.Join(wd, "C"))
	os.MkdirAll(filepath.Join(wd, "D", "C"), 0o755)
	os.WriteFile(filepath.Join(wd, "D", "C", "f"), []byte("oldf\n"), 0o644)
	os.Symlink("src", filepath.Join(wd, "lnk"))
	os.MkdirAll(filepath.Join(wd, "out"), 0o755)

	for _, pair := range [][2]string{
		{"cp -r --deref C D", "cp -r --dereference C D"},
		{"cp -r --dere C D", "cp -r --dereference C D"},
		{"cp --recurs -L C D", "cp --recursive -L C D"},
		{"cp --recursive --derefer C D", "cp --recursive --dereference C D"},
		{"ln -sf --no-deref a.txt lnk", "ln -sf --no-dereference a.txt lnk"},
		{"ln --symb --forc --no-d a.txt lnk", "ln --symbolic --force --no-dereference a.txt lnk"},
		{"cp -r --target-d out a.txt", "cp -r --target-directory out a.txt"},
		{"cp -r --target-dir=out a.txt", "cp -r --target-directory=out a.txt"},
		{"cp -t out --recurs a.txt", "cp -t out --recursive a.txt"},
		{"install --target-dir=out a.txt", "install --target-directory=out a.txt"},
		{"install --mod 644 a.txt out/", "install --mode 644 a.txt out/"},
		{"ln -s --target-dir=. a.txt lnk2", "ln -s --target-directory=. a.txt lnk2"},
	} {
		abbr, full := analyze(t, wd, pair[0], false), analyze(t, wd, pair[1], false)
		if !reflect.DeepEqual(rel(wd, abbr), rel(wd, full)) || abbr.Verdict().Class != full.Verdict().Class {
			t.Errorf("%s: %v %v, but %s: %v %v", pair[0], rel(wd, abbr), abbr.Verdict().Class,
				pair[1], rel(wd, full), full.Verdict().Class)
		}
	}
}

// A word after `--` is an operand, not an option, so it is never expanded; and the value
// of an option that takes one is not read as an option.
func TestLongOptionExpansionLeavesOperandsAlone(t *testing.T) {
	wd := fixture(t)
	os.MkdirAll(filepath.Join(wd, "out"), 0o755)
	os.WriteFile(filepath.Join(wd, "--deref"), []byte("x\n"), 0o644)
	a := analyze(t, wd, "cp -- --deref out/", false)
	if got, want := rel(wd, a), []string{"create out/--deref"}; !reflect.DeepEqual(got, want) {
		t.Errorf("cp -- --deref out/: %v, want %v", got, want)
	}
	// "--deref" here is the suffix's value (a name), not an option
	b := analyze(t, wd, "cp --suffix --deref a.txt out/", false)
	if v := b.Verdict(); v.Class == Unrecoverable && strings.Contains(strings.Join(v.Reasons, " "), "--deref") {
		t.Errorf("a value was read as an option: %v", v.Reasons)
	}
}

// A long option the command does not have, or that is ambiguous, asks.
func TestUnknownOrAmbiguousLongOptionAsks(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"cp --re a.txt b.txt", // --recursive, --reflink, --remove-destination
		"cp --nonsense a.txt b.txt",
		"ln --s a.txt b.txt", // --suffix, --symbolic
		"ln --no a.txt b.txt",
		"install --not-an-option a.txt b.txt",
		"install --s a.txt b.txt", // --strip, --strip-program, --suffix
	} {
		v := analyze(t, wd, cmd, false).Verdict()
		if v.Class != Unrecoverable {
			t.Errorf("%s: %v, want it to ask", cmd, v.Class)
		}
	}
}

// cp -L (--dereference) and -H copy the folder a link names, not the link; with options that
// do not follow links, the last one decides, which the analysis does not model, so it asks.
func TestCopyThroughALinkToAFolder(t *testing.T) {
	wd := fixture(t)
	os.MkdirAll(filepath.Join(wd, "dir_c", "sub"), 0o755)
	os.WriteFile(filepath.Join(wd, "dir_c", "f"), []byte("f\n"), 0o644)
	os.Symlink("dir_c", filepath.Join(wd, "C"))
	os.MkdirAll(filepath.Join(wd, "D"), 0o755)
	os.MkdirAll(filepath.Join(wd, "tree", "in"), 0o755)
	os.Symlink("../../dir_c", filepath.Join(wd, "tree", "in", "back"))

	for _, cmd := range []string{"cp -rL C D", "cp -r --dereference C D", "cp -rH C D"} {
		a := analyze(t, wd, cmd, false)
		got := rel(wd, a)
		for _, want := range []string{"create D/C", "create D/C/f"} {
			if !contains(got, want) {
				t.Errorf("%s: %v, want %q among them", cmd, got, want)
			}
		}
	}
	for _, cmd := range []string{
		"cp -rLP C D", // the last of -L and -P decides
		"cp -rLa C D",
		"cp -rH --no-dereference C D",
		"cp -rL tree D", // a link to a folder inside the tree
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: %v, want it to ask", cmd, v.Class)
		}
	}
}

// ln -n (--no-dereference) and -T (--no-target-directory) treat a destination that is a link
// to a folder as the name to replace, not as the folder to enter.
func TestLnDestinationThatIsALinkToAFolder(t *testing.T) {
	wd := fixture(t)
	os.Symlink("src", filepath.Join(wd, "lnk"))
	for _, tc := range []struct {
		cmd  string
		want string
	}{
		{"ln -sf a.txt lnk", "create lnk/a.txt"}, // enters the folder
		{"ln -sfn a.txt lnk", "remove lnk"},
		{"ln -sf --no-dereference a.txt lnk", "remove lnk"},
		{"ln -sfT a.txt lnk", "remove lnk"},
		{"ln -sf --no-target-directory a.txt lnk", "remove lnk"},
	} {
		got := rel(wd, analyze(t, wd, tc.cmd, false))
		if !contains(got, tc.want) {
			t.Errorf("%s: %v, want %q among them", tc.cmd, got, tc.want)
		}
		if tc.want == "remove lnk" && contains(got, "create lnk/a.txt") {
			t.Errorf("%s: %v, entered the folder the link names", tc.cmd, got)
		}
	}
}

// The same holds for a link this line made: it is not on the disk, so the overlay is
// what tells "ln -n" that the destination is a link to replace and not a folder to
// enter (#398, merged with main's -n rule).
func TestLnNoDereferenceOverALinkTheLineMade(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"ln -s src lnk && ln -sfn a.txt lnk",
		"ln -s src lnk && ln -sfT a.txt lnk",
		"ln -s src lnk && ln -sf --no-dereference a.txt lnk",
	} {
		a := analyze(t, wd, cmd, false)
		if got := rel(wd, a); contains(got, "create lnk/a.txt") {
			t.Errorf("%s: %v, entered the folder the link names", cmd, got)
		}
		// Treating the link as a folder to enter would ask whether it leads to one.
		if v := a.Verdict(); v.Class == Unrecoverable {
			t.Errorf("%s: asks, but the link is the name the line replaces", cmd)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
