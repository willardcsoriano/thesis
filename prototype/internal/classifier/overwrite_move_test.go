package classifier

import (
	"os"
	"path/filepath"
	"testing"
)

// #568: what a line replaces that its text does not name, or names in a folder
// the reading does not follow it to. Each is asked about, since a file lost
// unasked cannot be brought back.
func TestClassifyForDirAsksAboutWhatItCannotResolve(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"keep", "a", "sub/a"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("keep", filepath.Join(dir, "lnk")); err != nil {
		t.Fatal(err)
	}
	cases := map[string]Verdict{
		"mv keep a":                      Irreversible, // a is there
		"mv keep fresh":                  Reversible,
		"mv keep sub":                    Reversible, // into a folder
		"ln -sf keep a":                  Irreversible,
		"ln -sf keep lnk":                Irreversible,
		"ln -sf keep fresh":              Reversible,
		"ln -s keep a":                   Reversible, // without -f ln fails and replaces nothing
		"ln -sf keep sub":                Reversible, // sub/keep is not there
		"cd sub && truncate -s0 a":       Irreversible,
		"cd sub && cp ../keep a":         Irreversible,
		"cd sub && mv ../keep a":         Irreversible,
		"cd sub && sed -i s/x/y/ a":      Irreversible,
		"cd sub && echo x | tee a":       Irreversible,
		"sudo -n sh -c 'cd sub; cp k a'": Irreversible,
		"cp -t sub keep":                 Irreversible, // the folder is named by an option
		"cd sub && ls":                   Reversible,
		"cd sub && cat a":                Reversible,
		"sed s/x/y/ a":                   Reversible,
	}
	for cmd, want := range cases {
		if got, why := ClassifyForDir(cmd, dir); got != want {
			t.Errorf("ClassifyForDir(%q) = %v (%s), want %v", cmd, got, why, want)
		}
	}
}

func TestMvOverwriteTargetAndSources(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"keep", "a"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if dst, ok := MvOverwriteTarget("mv keep a", dir); !ok || dst != filepath.Join(dir, "a") {
		t.Errorf("MvOverwriteTarget = %q, %v", dst, ok)
	}
	if srcs := MvSources("mv keep a", dir); len(srcs) != 1 || srcs[0] != filepath.Join(dir, "keep") {
		t.Errorf("MvSources = %v", srcs)
	}
	if _, ok := MvOverwriteTarget("mv keep fresh", dir); ok {
		t.Error("an mv to a new name replaces nothing")
	}
	if srcs := MvSources("mv keep fresh", dir); srcs != nil {
		t.Errorf("MvSources for a new name = %v, want none", srcs)
	}
}
