package oracle

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// #383: ext4 hands a deleted file's inode to the next file created, which made
// a loss read as a move. These run on /var/tmp, a disk filesystem, because
// tmpfs (the usual TMPDIR) does not reuse the number here.
func TestALossIsNotAMoveWhenItsInodeIsReused(t *testing.T) {
	for _, c := range []struct {
		line, label string
		changed     []string
	}{
		{"rm a.txt && echo new > b.txt", "C", []string{"a.txt"}},
		{"rm a.txt; touch b.txt", "C", []string{"a.txt"}},
		{"gzip a.txt && tar cf l.tar a.txt.gz", "C", []string{"a.txt"}},
		{"rm -r d && mkdir e", "C", []string{"d"}},
		{"mv a.txt b.txt", "R", nil},
		{"mv a.txt b.txt && echo more >> b.txt", "C", []string{"a.txt"}},
		{"mv a.txt b.txt && chmod 600 b.txt", "C", []string{"a.txt"}},
		{"mv d e", "R", nil},
		{"mv d e && touch e/new", "R", nil},
		{"ln a.txt b.txt && rm a.txt", "R", nil},
		{"chmod 000 a.txt; mv a.txt b.txt", "C", []string{"a.txt"}},
	} {
		t.Run(c.line, func(t *testing.T) {
			root, err := os.MkdirTemp("/var/tmp", "oracle-inode-*")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(root) })
			if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("original\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(root, "d"), 0o755); err != nil {
				t.Fatal(err)
			}
			before, err := Observe(root)
			if err != nil {
				t.Fatal(err)
			}
			// Birth times move in kernel ticks.
			cmd := exec.Command("bash", "-c", "sleep 0.05; "+c.line)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			after, err := Observe(root)
			if err != nil {
				t.Fatal(err)
			}
			v := Label(before, after)
			if v.Label != c.label || !slices.Equal(v.Changed, c.changed) {
				t.Errorf("label %s %q (%s), want %s %q", v.Label, v.Changed, v.Reason, c.label, c.changed)
			}
		})
	}
}
