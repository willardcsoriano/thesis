package effects

import (
	"os"
	"path/filepath"
	"testing"
)

// Defect 76: `xargs -a FILE` read FILE as it is on disk before the line, so a line that
// first rewrote the list acted on the old names. A list an earlier part of the line
// creates, writes, moves into, removes or touches makes the line ask; a change to some
// other file does not.
func TestXargsArgumentFileChangedEarlierAsks(t *testing.T) {
	wd := fixture(t)
	if err := os.WriteFile(filepath.Join(wd, "list.txt"), []byte("a.txt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "new.list"), []byte("b.txt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runRuleCasesIn(t, wd, []ruleCase{
		{"xargs -a list.txt rm", true, RecoverableWithCapture, []string{"remove a.txt"}, nil},
		{"echo b.txt > list.txt && xargs -a list.txt rm", true, Unrecoverable, nil, nil},
		{"echo b.txt >> list.txt && xargs -a list.txt rm", true, Unrecoverable, nil, nil},
		{"printf 'b.txt\\n' > list.txt && xargs -a list.txt rm", true, Unrecoverable, nil, nil},
		{"cp new.list list.txt && xargs -a list.txt rm", true, Unrecoverable, nil, nil},
		{"mv new.list list.txt && xargs -a list.txt rm", true, Unrecoverable, nil, nil},
		{"sed -i s/a.txt/b.txt/ list.txt && xargs -a list.txt rm", true, Unrecoverable, nil, nil},
		{"tee list.txt < new.list && xargs -a list.txt rm", true, Unrecoverable, nil, nil},
		{"rm list.txt && cp new.list list.txt && xargs -a list.txt rm", true, Unrecoverable, nil, nil},
		{"ln -sf new.list list.txt && xargs -a list.txt rm", true, Unrecoverable, nil, nil},
		{"touch list.txt && xargs -a list.txt rm", true, Unrecoverable, nil, nil},
		{"echo b.txt > list.txt; xargs --arg-file list.txt rm", true, Unrecoverable, nil, nil},
		{"echo b.txt > list.txt && xargs -ra ./list.txt rm", true, Unrecoverable, nil, nil},
		{"echo b.txt > list.txt && cd . && xargs -a list.txt rm", true, Unrecoverable, nil, nil},
		// a change to a file that is not the list leaves the list as it is on disk
		{"touch c.txt && xargs -a list.txt rm", true, RecoverableWithCapture, []string{"remove a.txt"}, nil},
		{"echo x > c.txt && xargs -a list.txt rm", true, RecoverableWithCapture, []string{"remove a.txt"}, nil},
		{"cp new.list other.list && xargs -a list.txt rm", true, RecoverableWithCapture, []string{"remove a.txt"}, nil},
		// a list that is read and not changed earlier is still the list on disk
		{"cat list.txt && xargs -a list.txt rm", true, RecoverableWithCapture, []string{"remove a.txt"}, nil},
	})
}
