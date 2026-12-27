package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// linkTreeFixture is a folder with two directories, dir_a and dir_c, each holding
// item.txt (dir_c also only.txt), and a link L to dir_a.
func linkTreeFixture(t *testing.T) string {
	t.Helper()
	wd := t.TempDir()
	for _, d := range []string{"dir_a", "dir_b", "dir_c"} {
		if err := os.Mkdir(filepath.Join(wd, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"dir_a/item.txt", "dir_c/item.txt", "dir_c/only.txt", "a.txt"} {
		if err := os.WriteFile(filepath.Join(wd, f), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("dir_a", filepath.Join(wd, "L")); err != nil {
		t.Fatal(err)
	}
	return wd
}

// find lists its matches from the disk before the line runs. A start point that is,
// or lies under, a link the line makes or repoints is searched on the disk as it is
// now, so the matches it acts on are not the ones listed (#397).
func TestFindThroughALinkTheLineMakesAsks(t *testing.T) {
	wd := linkTreeFixture(t)
	for _, cmd := range []string{
		"ln -s dir_c C && find C/item.txt -delete",
		`ln -s dir_c C && find C/only.txt -exec shred -u {} \;`,
		`ln -s dir_c C && find C/only.txt -exec sed -i s/only/x/ {} +`,
		"ln -s dir_c C && find dir_b C/only.txt -type f -delete",
		"mkdir x && ln -s ../dir_c x/C && find x/C/item.txt -delete",
		"ln -sfn dir_c L && find L/only.txt -delete",
		"cp -a L D && find D/item.txt -delete",
		"mv L M && find M/item.txt -delete",
	} {
		if got := analyze(t, wd, cmd, true).Verdict().Class; got != Unrecoverable {
			t.Errorf("%s: class %v, want Unrecoverable", cmd, got)
		}
	}
	// A start point that no link leads through is listed and acted on as before.
	for _, cmd := range []string{
		"find dir_c/only.txt -delete",
		"ln -s dir_c C && find dir_c/only.txt -delete",
	} {
		if got := analyze(t, wd, cmd, true).Verdict().Class; got == Unrecoverable {
			t.Errorf("%s: asks, though no link is in the way of its start point", cmd)
		}
	}
}

// ln, cp and mv take any unambiguous prefix of a long option. The link check has to
// see the option under every spelling, or the line that makes the link by an
// abbreviated option is treated as one that made nothing (#397).
func TestAbbreviatedLongOptionsOnLnCpMvStillRecordTheLink(t *testing.T) {
	wd := linkTreeFixture(t)
	for _, cmd := range []string{
		"ln -s dir_c C && cp --recurs C D && rm -rf D/",
		"ln -s dir_c C && cp --arc C D && rm -rf D/",
		"ln -s dir_c C && cp --arch C D && rm -rf D/",
		"ln -s dir_c C && cp --no-deref C D && rm -rf D/",
		"ln -s --target-dir=dir_b ../dir_c && rm -rf dir_b/dir_c/",
		"ln -s --target-dir dir_b ../dir_c && rm -rf dir_b/dir_c/",
		"ln -sfn dir_c M && mv --no-target-dir M N && rm -rf N/",
		"ln -s \"$PWD/dir_c\" C && mv --target-dir=dir_b C && rm -rf dir_b/C/",
		"cp --no-deref L M && echo x > M/item.txt",
		"cp --symb \"$PWD/a.txt\" C && echo x > C",
		"cp --lin a.txt C && echo x > C",
	} {
		if got := analyze(t, wd, cmd, false).Verdict().Class; got != Unrecoverable {
			t.Errorf("%s: class %v, want Unrecoverable", cmd, got)
		}
	}
}

func TestExpandLong(t *testing.T) {
	for _, c := range []struct {
		name string
		want []string
	}{
		{"recursive", []string{"recursive"}},
		{"recurs", []string{"recursive"}},
		{"arc", []string{"archive"}},
		{"no-deref", []string{"no-dereference"}},
		{"no-", []string{"no-clobber", "no-dereference", "no-preserve", "no-target-directory"}},
		{"zzz", []string{"zzz"}},
	} {
		got := expandLong(c.name, cpLongs)
		if len(got) != len(c.want) {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: got %v want %v", c.name, got, c.want)
			}
		}
	}
}
