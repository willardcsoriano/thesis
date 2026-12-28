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
	for _, f := range []string{"keep", "a", "sub/a", "sub2/keep"} {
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
		"mv keep sub":                    Reversible, // into a folder that holds no keep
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
		"env -C sub cp ../keep a":        Irreversible, // a wrapper's option value is not the command
		"sudo -u root cp keep sub/a":     Irreversible,
		"cp --target-dir=sub keep":       Irreversible, // an abbreviated long option
		"mv new fresh && mv keep a":      Irreversible, // the second one replaces a file
		"ln -s x y; ln -sf keep a":       Irreversible,
		"mv keep sub2":                   Irreversible, // sub2 holds a keep
		"ln -sf k1 keep sub2":            Irreversible, // sub2/keep is replaced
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
	if got := MvOverwriteTargets("mv keep a", dir); len(got) != 1 || got[0] != filepath.Join(dir, "a") {
		t.Errorf("MvOverwriteTargets = %v", got)
	}
	if srcs := MvSources("mv keep a", dir); len(srcs) != 1 || srcs[0] != filepath.Join(dir, "keep") {
		t.Errorf("MvSources = %v", srcs)
	}
	if got := MvOverwriteTargets("mv keep fresh", dir); got != nil {
		t.Error("an mv to a new name replaces nothing")
	}
	if srcs := MvSources("mv keep fresh", dir); srcs != nil {
		t.Errorf("MvSources for a new name = %v, want none", srcs)
	}
}
