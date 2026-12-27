package effects

import (
	"archive/tar"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTarLongName(t *testing.T) {
	for _, tc := range []struct {
		in        string
		want      string
		ambiguous bool
	}{
		{"one-top-level", "one-top-level", false},
		{"one-top", "one-top-level", false},           // a unique prefix resolves
		{"strip", "strip-components", false},          // so does the common abbreviation
		{"one", "one", true},                          // --one-file-system and --one-top-level
		{"no", "no", true},                            // many --no-* options
		{"posix", "posix", false},                     // an exact name wins over longer ones
		{"portability", "portability", false},         // an exact name that is also a prefix of nothing
		{"extract", "extract", false},                 // exact, though --extract has a longer neighbour
		{"nonsense-option", "nonsense-option", false}, // unknown: left as typed for the rule to refuse
	} {
		got, amb := tarLongName(tc.in)
		if got != tc.want || amb != tc.ambiguous {
			t.Errorf("tarLongName(%q) = %q, %v; want %q, %v", tc.in, got, amb, tc.want, tc.ambiguous)
		}
	}
}

func TestTarArchiveDir(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
		ok   bool
	}{
		{"a.tar", "a", true},
		{"sub/dir/s.tar", "s", true},
		{"my.v1.tar", "my.v1", true},
		// GNU tar derives a name from other suffixes too, by rules this analysis does
		// not read, so it must not guess.
		{"b.tar.gz", "", false},
		{"c.tgz", "", false},
		{"x.tar.xz", "", false},
		{".tar", "", false},
		{"noext", "", false},
		{"", "", false},
	} {
		got, ok := tarArchiveDir(tc.in)
		// The folder name means something only when ok is true.
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("tarArchiveDir(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// writeOneTopArchive writes an archive holding the one member x.log, so extracting it
// over the fixture's logs folder meets the existing logs/x.log.
func writeOneTopArchive(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tw := tar.NewWriter(f)
	defer tw.Close()
	if err := tw.WriteHeader(&tar.Header{Name: "x.log", Typeflag: tar.TypeReg, Mode: 0o644, Size: 1}); err != nil {
		t.Fatal(err)
	}
	tw.Write([]byte("n"))
}

// TestTarOneTopLevel: --one-top-level moves the extraction into a folder, so what the
// archive overwrites is in that folder and not in the working folder. The rule used to
// ignore the option, and to miss an abbreviation of it.
func TestTarOneTopLevel(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("tar is not installed")
	}
	wd := archiveFixture(t)
	writeOneTopArchive(t, filepath.Join(wd, "logs.tar"))
	writeOneTopArchive(t, filepath.Join(wd, "logs.tar.gz"))
	runRuleCasesIn(t, wd, []ruleCase{
		// Controls: without the option the member lands in the working folder.
		{"tar -xf logs.tar", true, Recoverable, []string{"create x.log"}, []string{"write logs/x.log"}},
		// A named folder: the member overwrites logs/x.log, which is captured.
		{"tar --one-top-level=logs -xf logs.tar", true, RecoverableWithCapture, []string{"write logs/x.log"}, []string{"create x.log"}},
		{"tar -xf logs.tar --one-top-level=logs", true, RecoverableWithCapture, []string{"write logs/x.log"}, nil},
		// The bare form derives the folder from the archive's name.
		{"tar --one-top-level -xf logs.tar", true, RecoverableWithCapture, []string{"write logs/x.log"}, []string{"create x.log"}},
		// Abbreviations GNU tar accepts.
		{"tar --one-top=logs -xf logs.tar", true, RecoverableWithCapture, []string{"write logs/x.log"}, nil},
		{"tar --one-top -xf logs.tar", true, RecoverableWithCapture, []string{"write logs/x.log"}, nil},
		// A fresh folder only creates.
		{"tar --one-top-level=fresh -xf logs.tar", true, Recoverable, []string{"create fresh", "create fresh/x.log"}, []string{"write logs/x.log"}},
		// The folder is made under the last -C.
		{"tar --one-top-level=logs -C tmp -xf logs.tar", true, Recoverable, []string{"create tmp/logs"}, []string{"write logs/x.log"}},
		// An empty value means no folder at all.
		{"tar --one-top-level= -xf logs.tar", true, Recoverable, []string{"create x.log"}, []string{"write logs/x.log"}},
		// --one is a prefix of --one-file-system too: what it does is not known.
		{"tar --one -xf logs.tar", true, Unrecoverable, nil, nil},
		// A name the analysis does not read the derivation rules for asks.
		{"tar --one-top-level -xf logs.tar.gz", true, Unrecoverable, nil, nil},
	})
}
