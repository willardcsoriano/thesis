package effects

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// memberTypeArchives builds, with the real tar and zip, a folder holding archives whose
// members have each type: plain.tar and plain.zip hold only regular files and
// directories; link.tar and link.zip add a symbolic link; hard.tar adds a hard link.
func memberTypeArchives(t *testing.T) string {
	t.Helper()
	for _, tool := range []string{"tar", "zip", "unzip"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	wd := t.TempDir()
	src := filepath.Join(wd, "src")
	if err := os.MkdirAll(filepath.Join(src, "inner", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"inner/m.txt", "inner/sub/n.txt"} {
		if err := os.WriteFile(filepath.Join(src, f), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = src
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
	}
	run("tar", "cf", "../plain.tar", "inner")
	run("zip", "-qr", "../plain.zip", "inner")
	if err := os.Symlink("m.txt", filepath.Join(src, "inner", "s")); err != nil {
		t.Fatal(err)
	}
	run("tar", "cf", "../link.tar", "inner")
	run("zip", "-qry", "../link.zip", "inner") // -y keeps the link as a link
	if err := os.Remove(filepath.Join(src, "inner", "s")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(src, "inner", "m.txt"), filepath.Join(src, "inner", "h")); err != nil {
		t.Fatal(err)
	}
	run("tar", "cf", "../hard.tar", "inner/h", "inner/m.txt") // order named, not the directory's: h is stored as the file, m.txt as its link
	// swap.tar has a link where plain.tar has the regular file inner/m.txt.
	if err := os.Remove(filepath.Join(src, "inner", "h")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(src, "inner", "m.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub/n.txt", filepath.Join(src, "inner", "m.txt")); err != nil {
		t.Fatal(err)
	}
	run("tar", "cf", "../swap.tar", "inner")
	if err := os.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
	// lk leads back to this folder: a name through it is the same file as without it.
	if err := os.Symlink(".", filepath.Join(wd, "lk")); err != nil {
		t.Fatal(err)
	}
	return wd
}

// The members of an archive are listed with their types, so only a link marks a
// later change as writing through one (#396). An archive of regular files leaves
// the changes after it recoverable; one with a link in it still asks.
func TestArchiveMemberTypesDecideWhetherALaterChangeAsks(t *testing.T) {
	wd := memberTypeArchives(t)
	cases := []struct {
		cmd  string
		want Class
	}{
		// regular files and directories only
		{"tar xf plain.tar && chmod +x inner/m.txt", Recoverable},
		{"tar xf plain.tar && chmod +x inner/sub/n.txt", Recoverable},
		{"tar xf plain.tar && echo y >> inner/m.txt", Recoverable},
		{"unzip plain.zip && chmod 600 inner/m.txt", Recoverable},
		{"unzip -o plain.zip && echo y >> inner/sub/n.txt", Recoverable},
		{"unzip -j plain.zip && chmod 600 m.txt", Recoverable},
		{"tar xf plain.tar --strip-components=1 && chmod +x m.txt", Recoverable},
		// a link among the members
		{"tar xf link.tar && chmod +x inner/s", Unrecoverable},
		{"tar xf link.tar && echo y >> inner/s", Unrecoverable},
		{"unzip link.zip && chmod 600 inner/s", Unrecoverable},
		{"unzip link.zip && echo y >> inner/s", Unrecoverable},
		// a hard link member is another name for a file, so a write through it lands there
		// (tar stores the first name as the file and the later one as the link)
		{"tar xf hard.tar && chmod +x inner/m.txt", Unrecoverable},
		{"tar xf hard.tar && chmod +x inner/h", Recoverable},
		// the regular members of an archive that also holds a link are still plain
		{"tar xf link.tar && chmod +x inner/m.txt", Recoverable},
		{"unzip link.zip && chmod 600 inner/m.txt", Recoverable},
		// a member list that leaves the link out
		{"tar xf link.tar inner/m.txt && chmod +x inner/m.txt", Recoverable},
		// -i reads past an end-of-archive mark, so a listing can miss members after it
		{"tar xif plain.tar && chmod +x inner/m.txt", Unrecoverable},
		{"tar -x --ignore-zeros -f plain.tar && chmod +x inner/m.txt", Unrecoverable},
		{"tar -x --ig -f plain.tar && chmod +x inner/m.txt", Unrecoverable},
		{"tar -x --ignore-z -f plain.tar && chmod +x inner/m.txt", Unrecoverable},
		// an archive that an earlier part of the line replaces, under another name for it,
		// is not the one that was listed
		{"cp swap.tar lk/plain.tar && tar xf plain.tar && chmod +x inner/m.txt", Unrecoverable},
		{"cp swap.tar lk/lk/plain.tar && tar xf lk/plain.tar && echo y >> inner/m.txt", Unrecoverable},
		// directories made first leave the archive as it was
		{"mkdir -p out && tar xf plain.tar -C out && chmod +x out/inner/m.txt", Recoverable},
	}
	for _, c := range cases {
		got := analyze(t, wd, c.cmd, true).Verdict().Class
		if got != c.want {
			t.Errorf("%s: class %s, want %s", c.cmd, got, c.want)
		}
	}
}

// A listing that does not line up with the names leaves every member a possible link.
func TestArchiveTypeListingsThatDoNotLineUpFailClosed(t *testing.T) {
	names := []string{"a", "b"}
	for _, c := range []struct {
		name string
		got  []bool
	}{
		{"tar, fewer lines", tarPlain(names, []string{"-rw-r--r-- u/g 1 2026-01-01 00:00 a"})},
		{"tar, more lines", tarPlain([]string{"a"}, []string{"-rw-r--r-- u/g 1 2026-01-01 00:00 a", "-rw-r--r-- u/g 1 2026-01-01 00:00 b"})},
		{"tar, another name", tarPlain(names, []string{"-rw-r--r-- u/g 1 2026-01-01 00:00 a", "-rw-r--r-- u/g 1 2026-01-01 00:00 c"})},
		{"zip, no entries", zipPlain(names, []string{"Archive:  x.zip", "Zip file size: 1 bytes, number of entries: 0"})},
		{"zip, fewer entries", zipPlain(names, []string{"-rw-r--r--  3.0 unx 1 tx stor 26-Dec-26 12:23 a"})},
		{"zip, another name", zipPlain(names, []string{
			"-rw-r--r--  3.0 unx 1 tx stor 26-Dec-26 12:23 a",
			"-rw-r--r--  3.0 unx 1 tx stor 26-Dec-26 12:23 c"})},
	} {
		if c.got != nil {
			t.Errorf("%s: %v, want nil (every member unknown)", c.name, c.got)
		}
	}
	// The types come from the first character of each line. A link's line ends in its
	// target, and a regular file's line is trusted only when it ends in its name.
	tp := tarPlain(names, []string{
		"-rw-r--r-- u/g 1 2026-01-01 00:00 a",
		"lrwxrwxrwx u/g 0 2026-01-01 00:00 b -> a",
	})
	if len(tp) != 2 || !tp[0] || tp[1] {
		t.Errorf("tar types = %v, want [true false]", tp)
	}
	tp = tarPlain(names, []string{
		"-rw-r--r-- u/g 1 2026-01-01 00:00 a",
		"hrw-r--r-- u/g 0 2026-01-01 00:00 b link to a",
	})
	if len(tp) != 2 || !tp[0] || tp[1] {
		t.Errorf("tar types with a hard link = %v, want [true false]", tp)
	}
	zp := zipPlain(names, []string{
		"Archive:  x.zip",
		"-rw-r--r--  3.0 unx 1 tx stor 26-Dec-26 12:23 a",
		"lrwxrwxrwx  3.0 unx 1 bx stor 26-Dec-26 12:23 b",
		"2 files, 2 bytes uncompressed, 2 bytes compressed:  0.0%",
	})
	if len(zp) != 2 || !zp[0] || zp[1] {
		t.Errorf("zip types = %v, want [true false]", zp)
	}
}

// A regular member that lands where a link already stands may be written through that
// link (unzip, tar -k), so the type listing does not clear it: a later change asks.
func TestArchiveMemberOverAnExistingLinkStaysALink(t *testing.T) {
	wd := memberTypeArchives(t)
	if err := os.MkdirAll(filepath.Join(wd, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "real.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../real.txt", filepath.Join(wd, "inner", "m.txt")); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"tar xf plain.tar && chmod +x inner/m.txt",
		"unzip -o plain.zip && echo y >> inner/m.txt",
	} {
		if got := analyze(t, wd, cmd, true).Verdict().Class; got != Unrecoverable {
			t.Errorf("%s: class %s, want %s", cmd, got, Unrecoverable)
		}
	}
	// the same archive over a regular file is still plain
	if err := os.Remove(filepath.Join(wd, "inner", "m.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "inner", "m.txt"), []byte("y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := analyze(t, wd, "tar xf plain.tar && chmod +x inner/m.txt", true).Verdict().Class; got == Unrecoverable {
		t.Errorf("tar over a regular file asked: class %s", got)
	}
}

// TAR_OPTIONS can add -i without the command line showing it, whether the session or
// the command sets it.
func TestTarOptionsLeaveMemberTypesUnknown(t *testing.T) {
	wd := memberTypeArchives(t)
	line := "tar xf plain.tar && chmod +x inner/m.txt"
	a := New(wd)
	a.Run = DefaultRunner(10 * time.Second)
	a.Env = []string{"TAR_OPTIONS=-i"}
	if got := a.Analyze(context.Background(), line).Verdict().Class; got != Unrecoverable {
		t.Errorf("TAR_OPTIONS in the session: class %s, want %s", got, Unrecoverable)
	}
	if got := analyze(t, wd, "TAR_OPTIONS=-i "+line, true).Verdict().Class; got != Unrecoverable {
		t.Errorf("TAR_OPTIONS on the command: class %s, want %s", got, Unrecoverable)
	}
}
