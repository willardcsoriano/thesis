package effects

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// cp and mv are run with every ordered pair of backup options, and the file they
// put the old destination in is compared with the one backupPath predicts: a
// wrong name leaves the file really written over out of what is saved. Which of
// two spellings of an option counts is their order on the line (#293).
func TestBackupNameMatchesCpAndMv(t *testing.T) {
	if out, err := exec.Command("cp", "--version").Output(); err != nil || !strings.Contains(string(out), "GNU") {
		t.Skip("cp is not GNU cp")
	}
	t.Setenv("VERSION_CONTROL", "")
	t.Setenv("SIMPLE_BACKUP_SUFFIX", "")
	options := [][]string{
		{"-b"},
		{"--backup"},
		{"--backup="},
		{"--backup=simple"},
		{"--backup=never"},
		{"--backup=numbered"},
		{"--backup=t"},
		{"--backup=existing"},
		{"--backup=nil"},
		{"--backup=none"},
		{"--backup=off"},
		{"-S", ".one"},
		{"-S.three"},
		{"-bS", ".five"},
		{"--suffix=.two"},
		{"--suffix", ".four"},
		{"-S", ""},
		{"--suffix=x/y"},
	}
	ran := 0
	for _, numberedBefore := range []bool{false, true} {
		for _, first := range options {
			for _, second := range options {
				for _, name := range []string{"cp", "mv"} {
					args := slices.Concat(first, second)
					dir := t.TempDir()
					src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
					files := map[string]string{src: "new\n", dst: "precious\n"}
					if numberedBefore {
						files[dst+".~1~"] = "v1\n"
					}
					for p, content := range files {
						if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
							t.Fatal(err)
						}
					}
					o := parseOpts(slices.Concat(args, []string{src, dst}), "tS", "target-directory", "suffix")
					predicted, _ := backupPath(o, dst)
					if exec.Command(name, slices.Concat(args, []string{src, dst})...).Run() != nil {
						continue // refused: nothing is written
					}
					ran++
					written := ""
					entries, err := os.ReadDir(dir)
					if err != nil {
						t.Fatal(err)
					}
					for _, e := range entries {
						p := filepath.Join(dir, e.Name())
						if got, err := os.ReadFile(p); err == nil && string(got) == "precious\n" {
							written = p
						}
					}
					if written != predicted {
						t.Errorf("%s %q (numbered backup there: %v): the old file went to %q, predicted %q",
							name, args, numberedBefore, filepath.Base(written), filepath.Base(predicted))
					}
				}
			}
		}
	}
	if ran == 0 {
		t.Fatal("no line ran")
	}
}
