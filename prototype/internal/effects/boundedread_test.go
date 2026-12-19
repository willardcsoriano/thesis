package effects

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A file the line names for the analyzer to read may be a FIFO, whose open waits
// for a writer, or too large to read whole. Both ask, without blocking.
func TestUnreadableNamedFileAsks(t *testing.T) {
	// Each reason shows the line asks because of this read. rsync's merge file is
	// read only after an earlier part of the line has changed files.
	cases := map[string]struct{ command, reason string }{
		"xargs -a":    {"xargs -a named rm", "cannot read xargs' argument file"},
		"rsync merge": {"touch x; rsync -a --delete --filter='merge named' src/ dst/", "rsync reads a merge file"},
	}
	places := map[string]func(t *testing.T, path string){
		"fifo": func(t *testing.T, path string) {
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
			// A reader left blocked on it by a failing case is let go.
			t.Cleanup(func() {
				if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
					f.Close()
				}
			})
		},
		"too large": func(t *testing.T, path string) {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(path, poptLimit+1); err != nil {
				t.Fatal(err)
			}
		},
	}
	for reader, tc := range cases {
		for kind, place := range places {
			t.Run(reader+" "+kind, func(t *testing.T) {
				wd := t.TempDir()
				for _, d := range []string{"src", "dst"} {
					if err := os.Mkdir(filepath.Join(wd, d), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				place(t, filepath.Join(wd, "named"))
				done := make(chan Verdict, 1)
				go func() { done <- analyze(t, wd, tc.command, false).Verdict() }()
				select {
				case v := <-done:
					if v.Class != Unrecoverable || !strings.Contains(strings.Join(v.Reasons, "; "), tc.reason) {
						t.Errorf("%q: %v %q, want unrecoverable because %q", tc.command, v.Class, v.Reasons, tc.reason)
					}
				case <-time.After(10 * time.Second):
					t.Fatalf("%q: the analysis is blocked", tc.command)
				}
			})
		}
	}
}
