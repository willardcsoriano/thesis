package effects

import (
	"slices"
	"testing"
)

// Which file a backup option writes the old destination to depends on the order and
// spelling of the options, the suffix, VERSION_CONTROL and the backups already there,
// and predicting it kept leaving a file out of what is saved (#293, #473). Every
// backup option is asked about instead (#552): here every ordered pair of them.
func TestEveryBackupOptionAsks(t *testing.T) {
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
	w := fixture(t)
	for _, first := range options {
		for _, second := range options {
			for _, name := range []string{"cp", "mv"} {
				line := name
				for _, a := range slices.Concat(first, second) {
					line += " '" + a + "'"
				}
				line += " a.txt b.txt"
				if v := analyze(t, w, line, false).Verdict(); v.Class != Unrecoverable {
					t.Errorf("%s: class = %s, want %s", line, v.Class, Unrecoverable)
				}
			}
		}
	}
}
