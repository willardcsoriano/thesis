package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// A directory a line removes and makes again, a name a line frees and fills, and
// something made inside a directory the line moved (#416). Each is run through the
// loop in both analysis modes, and the folder after `synapse undo` must equal the
// folder before, kind by kind and content by content: a name listing alone passes a
// directory that came back as a file. A line the system cannot take back must ask
// and say so, never promise a copy it did not keep.

// tree records every path under the current folder with its kind and content.
func tree(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(".", func(p string, fi os.FileInfo, err error) error {
		if err != nil || p == "." {
			return err
		}
		switch {
		case fi.IsDir():
			out[p] = "dir"
		case fi.Mode()&os.ModeSymlink != 0:
			dest, _ := os.Readlink(p)
			out[p] = "link " + dest
		default:
			b, _ := os.ReadFile(p)
			out[p] = "file " + string(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRemadeDirectoryUndoRestoresTheFolder(t *testing.T) {
	mk := func(dirs []string, files map[string]string) func(t *testing.T) {
		return func(t *testing.T) {
			for _, d := range dirs {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for p, c := range files {
				if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	cases := []struct {
		name  string
		setup func(t *testing.T)
		line  string
		// restores: undo must bring the folder back exactly. Otherwise the line
		// cannot be taken back, so it must have asked and said undo will not help.
		restores bool
	}{
		{"remove, make and remove again", mk([]string{"emptyd"}, nil), "rmdir emptyd && mkdir emptyd && rmdir emptyd", true},
		{"the same inside a directory", mk([]string{"dir_x/sub"}, nil), "rmdir dir_x/sub && mkdir dir_x/sub && rmdir dir_x/sub", true},
		{"a full directory removed, made, removed", mk([]string{"emptyd"}, map[string]string{"emptyd/x": "keep"}), "rm -r emptyd && mkdir emptyd && rmdir emptyd", true},
		{"a directory removed, a file made in its place", mk([]string{"emptyd"}, nil), "rmdir emptyd; touch emptyd", true},
		{"a directory removed, one made in its place", mk([]string{"emptyd"}, nil), "rmdir emptyd; mkdir emptyd", true},
		{"a directory removed, a file made after &&", mk([]string{"emptyd"}, nil), "rmdir emptyd && touch emptyd", true},
		{"a file removed, a directory made in its place", mk(nil, map[string]string{"a": "data"}), "unlink a; mkdir a", true},
		{"a directory moved, a directory made inside, removed", mk([]string{"emptyd"}, nil), "mv emptyd emptyd2 && mkdir emptyd2/x && rmdir emptyd2", true},
		{"a directory moved, a directory made inside", mk([]string{"emptyd"}, nil), "mv emptyd emptyd2 && mkdir emptyd2/x", true},
		{"a directory moved, a file made inside", mk([]string{"emptyd"}, nil), "mv emptyd emptyd2 && touch emptyd2/x", true},
		{"a directory moved, a file written inside", mk([]string{"emptyd"}, nil), "mv emptyd emptyd2 && echo hi > emptyd2/x", true},
		// Writing to a file that already exists under a folder the line moved is a write
		// to the original, never a creation: undo must not delete the original.
		{"a folder moved, an existing file touched inside", mk([]string{"src"}, map[string]string{"src/main.go": "keep"}), "mv src src_old && touch src_old/main.go", true},
		{"a folder moved, touched with a date", mk([]string{"logs"}, map[string]string{"logs/x.log": "keep"}), "mv logs logs.bak && touch -d 2020-01-01 logs.bak/x.log", true},
		{"a folder moved, touched after ;", mk([]string{"src"}, map[string]string{"src/main.go": "keep"}), "mv src src_old; touch src_old/main.go", true},
		{"a folder moved, touched in a subshell", mk([]string{"src"}, map[string]string{"src/main.go": "keep"}), "mv src src_old && (touch src_old/main.go)", true},
		{"a folder moved, an existing file copied over with -n", mk([]string{"src"}, map[string]string{"src/main.go": "keep", "other": "o"}), "mv src src_old && cp -n other src_old/main.go", true},
		{"a folder moved, a link made over an existing name", mk([]string{"fulld"}, map[string]string{"fulld/y": "keep", "a.txt": "a"}), "mv fulld f2 && ln -s ../a.txt f2/y", true},
		{"a folder moved, a new link inside", mk([]string{"fulld"}, map[string]string{"fulld/x": "keep", "a.txt": "a"}), "mv fulld f2 && ln -s ../a.txt f2/y", true},
		{"a folder moved, an existing folder made again with -p", mk([]string{"fulld/sub"}, nil), "mv fulld f2 && mkdir -p f2/sub", true},
		{"a folder moved, a deeper folder made", mk([]string{"fulld/sub"}, nil), "mv fulld f2 && mkdir -p f2/sub/deep", true},
		{"a folder moved, a file touched in a nested folder", mk([]string{"fulld/sub/deep"}, map[string]string{"fulld/sub/deep/z": "keep"}), "mv fulld f2 && touch f2/sub/deep/z", true},
		{"a folder moved twice, an existing file touched", mk([]string{"src"}, map[string]string{"src/main.go": "keep"}), "mv src s2 && mv s2 s3 && touch s3/main.go", true},
		{"a directory removed, a link made at its name", mk([]string{"emptyd"}, map[string]string{"a.txt": "a"}), "rmdir emptyd; ln -s a.txt emptyd", false},
		{"an empty directory removed with rm -d, then its parent", mk([]string{"dir_x/sub"}, nil), "rm -d dir_x/sub && rmdir dir_x", false},
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, tc := range cases {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				withAnalysis(t, mode)
				chdir(t, t.TempDir())
				tc.setup(t)
				before := tree(t)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{tc.line, "DONE"})
				defer server.Close()
				asked := 0
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "task", func(string) bool { asked++; return true }, &out, &errOut, journal)

				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil {
					t.Fatal(err)
				}
				if !ok {
					if tc.restores {
						t.Fatalf("no undo entry was kept for %q", tc.line)
					}
					if asked == 0 {
						t.Fatalf("%q cannot be undone, yet it ran without asking", tc.line)
					}
					if strings.Contains(errOut.String(), "can put things back") {
						t.Fatalf("%q was not recorded, but the prompt promised undo:\n%s", tc.line, errOut.String())
					}
					return
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Fatalf("undo of %q failed: %v", tc.line, errs)
				}
				if after := tree(t); !reflect.DeepEqual(before, after) {
					t.Fatalf("undo of %q did not restore the folder\nbefore: %v\nafter:  %v", tc.line, before, after)
				}
			})
		}
	}
}
