package main

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// When a moved file cannot be moved back, nothing later in the undo may write
// over it or remove it: it is the only copy of what the move carried (#605, and
// the restore of a replaced link, #560). The move back fails here because the
// folder the file came from is read-only when the undo gets to it.
func TestAFileThatCannotBeMovedBackIsNotDestroyed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root moves a file into a read-only folder, so the move back does not fail")
	}
	k := map[string]string{"sub/k": "K\n"}
	x := map[string]string{"x": "OLD X\n"}
	xk := map[string]string{"x": "OLD X\n", "sub/k": "K\n"}
	oldL := map[string]string{"sub/l": "OLD L\n"}
	oldF := map[string]string{"sub/f": "OLD F\n"}
	cases := []struct {
		name string
		link string // what l links to, when the line uses l
		line string
		then bool              // the folder is made read-only by hand, after the line
		also map[string]string // files that exist as well, before the line
	}{
		{name: "onto a file", line: "mv d/f g && chmod 500 d"},
		{name: "onto a file, forced, u-w", line: "mv -f d/f g && chmod u-w d"},
		{name: "folder shut", line: "mv d/f g && chmod 000 d"},
		{name: "chmod by hand", line: "mv d/f g", then: true},
		{name: "onto a link to a file", link: "g", line: "mv d/f l && chmod 500 d"},
		{name: "onto a link to a device", link: os.DevNull, line: "mv d/f l && chmod 500 d"},
		{name: "onto a link to a pipe", link: "pipe", line: "mv d/f l && chmod 500 d"},
		{name: "onto a link to a folder", link: "e", line: "mv -T d/f l && chmod 500 d"},
		{name: "onto a dangling link", link: "missing", line: "mv d/f l && chmod 500 d"},
		{name: "two moves", link: os.DevNull, line: "mv d/f l && mv d/h g && chmod 500 d"},
		{name: "a second move back lands on it", line: "mv g old && mv d/f g && chmod 500 d"},
		{name: "a removed file is restored there", line: "rm g && mv d/f g && chmod 500 d"},
		{name: "moved aside to an earlier name", line: "mv g aa && mv d/f g && chmod 500 d"},
		{name: "moved aside to a later name", line: "mv g zz && mv d/f g && chmod 500 d"},
		{name: "a second name for it gets old content", line: "mv d/f g && ln -f g j && chmod 500 d"},
		// The folder that holds the stuck file is moved back, taking it along.
		{name: "in a folder moved back", also: k, line: "mv sub sub2 && mv -f d/f sub2/l && chmod 500 d"},
		{name: "in a folder moved twice", also: k, line: "mv sub s2 && mv s2 s3 && mv -f d/f s3/l && chmod 500 d"},
		{name: "over an old file in a moved folder", also: oldL, line: "mv sub sub2 && mv -f d/f sub2/l && chmod 500 d"},
		{name: "where a removed file was, in a moved folder", also: oldL, line: "rm sub/l && mv sub sub2 && mv d/f sub2/l && chmod 500 d"},
		{name: "touched first, in a moved folder", also: k, line: "mv sub sub2 && touch sub2/l && mv -f d/f sub2/l && chmod 500 d"},
		{name: "written first, in a moved folder", also: k, line: "mv sub sub2 && echo x > sub2/l && mv -f d/f sub2/l && chmod 500 d"},
		{name: "copied to first, in a moved folder", also: k, line: "mv sub sub2 && cp e/x sub2/l && mv -f d/f sub2/l && chmod 500 d"},
		{name: "removed first, in a moved folder", also: oldL, line: "mv sub sub2 && rm -f sub2/l && mv d/f sub2/l && chmod 500 d"},
		// A removed file made again as a folder that holds the stuck file.
		{name: "in a folder made where a file was", also: x, line: "rm x && mkdir x && mv d/f x/l && chmod 500 d"},
		{name: "in a folder moved where a file was", also: xk, line: "rm x && mv sub x && mv d/f x/l && chmod 500 d"},
		// The saved copy that could not be restored is a second name of the file.
		{name: "moved on inside a folder", also: oldF, line: "mv d/f sub/f && mv sub sub2 && chmod 500 d"},
		{name: "shut before the folder move", also: oldF, line: "mv d/f sub/f && chmod 500 d && mv sub sub2"},
		{name: "written through a link first", also: oldF, link: "sub/f", line: "echo new > l && mv d/f sub/f && mv sub sub2 && chmod 500 d"},
	}
	for _, mode := range []string{"strict", "capture", "off"} {
		for _, c := range cases {
			t.Run(mode+" "+c.name, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("HOME", home)
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := filepath.Join(t.TempDir(), "work")
				d := filepath.Join(dir, "d")
				put(t, filepath.Join(d, "f"), "IMPORTANT F\n")
				put(t, filepath.Join(d, "h"), "IMPORTANT H\n")
				put(t, filepath.Join(dir, "g"), "OLD\n")
				put(t, filepath.Join(dir, "e", "x"), "X\n")
				put(t, filepath.Join(dir, "j"), "OLD J\n")
				for name, content := range c.also {
					put(t, filepath.Join(dir, name), content)
				}
				t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
				if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o644); err != nil {
					t.Fatal(err)
				}
				if c.link != "" {
					if err := os.Symlink(c.link, filepath.Join(dir, "l")); err != nil {
						t.Fatal(err)
					}
				}
				t.Chdir(dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{c.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", func(string) bool { return true }, &out, &errOut, journal)
				entry, ok, _ := undo.PeekLastJournal(journal)
				if !ok {
					t.Skipf("nothing to undo in this mode\n%s", errOut.String())
				}
				if c.then {
					if err := os.Chmod(d, 0o500); err != nil {
						t.Fatal(err)
					}
				}
				res := undo.ApplySafely(entry)
				_ = os.Chmod(d, 0o755)

				held := contentsUnder(t, dir, home)
				want := []string{"IMPORTANT F\n"}
				if strings.Contains(c.line, "d/h") {
					want = append(want, "IMPORTANT H\n")
				}
				for _, w := range want {
					if !held[w] {
						t.Errorf("after undo no file holds %q; errors %v\n%s", w, res.Errs, errOut.String())
					}
				}
			})
		}
	}
}

// contentsUnder reads every regular file under the roots, the trash included,
// and returns what they hold. A pipe is not opened, so the walk cannot wait.
func contentsUnder(t *testing.T, roots ...string) map[string]bool {
	t.Helper()
	held := map[string]bool{}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err == nil && e.Type().IsRegular() {
				if b, err := os.ReadFile(p); err == nil {
					held[string(b)] = true
				}
			}
			return nil
		})
	}
	return held
}
