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
		{"a removal that may not have run, then a move onto the name", mk([]string{"emptyd", "x"}, map[string]string{"a.txt": "precious", "x/k": "keep"}), "rm -d emptyd ; mv a.txt emptyd", false},
		{"the same, then the name removed", mk([]string{"emptyd", "x"}, map[string]string{"a.txt": "precious", "x/k": "keep"}), "rm -d emptyd ; mv a.txt emptyd ; rm -f emptyd", false},
		{"the same, then the name truncated", mk([]string{"emptyd", "x"}, map[string]string{"a.txt": "precious", "x/k": "keep"}), "rm -d emptyd ; mv x/k emptyd ; truncate -s 0 emptyd", false},
		{"a removal that may not have run, then a copy onto the name", mk([]string{"emptyd", "x"}, map[string]string{"a.txt": "precious", "x/k": "keep"}), "rm -d emptyd ; cp a.txt emptyd", false},
		{"a removal after ||, then a move onto the name", mk([]string{"emptyd", "x"}, map[string]string{"a.txt": "precious", "x/k": "keep"}), "false || rm -d emptyd && mv a.txt emptyd", false},
		{"the same with mv -T", mk([]string{"emptyd", "x"}, map[string]string{"a.txt": "precious", "x/k": "keep"}), "false || rm -d emptyd && mv -T a.txt emptyd", false},
		{"a file moved onto a removed directory, then the name removed", mk([]string{"emptyd", "x"}, map[string]string{"a.txt": "precious", "x/k": "keep"}), "rm -d emptyd && mv a.txt emptyd ; rm -f emptyd", false},
		{"a file moved onto a removed directory, then truncated", mk([]string{"emptyd", "x"}, map[string]string{"a.txt": "precious", "x/k": "keep"}), "rm -d emptyd && mv x/k emptyd ; truncate -s 0 emptyd", false},
		{"a file moved onto a removed directory, then copied over", mk([]string{"emptyd", "x"}, map[string]string{"a.txt": "precious", "x/k": "keep"}), "rm -d emptyd && mv a.txt emptyd ; cp x/k emptyd", false},
		{"a file moved onto a removed directory (certain removal)", mk([]string{"emptyd", "x"}, map[string]string{"a.txt": "precious", "x/k": "keep"}), "rm -d emptyd && mv a.txt emptyd", true},
		{"a file written onto a removed directory (certain removal)", mk([]string{"emptyd", "x"}, map[string]string{"a.txt": "precious", "x/k": "keep"}), "rm -d emptyd && echo y > emptyd", true},
		{"an empty directory removed with rm -d, then its parent", mk([]string{"dir_x/sub"}, nil), "rm -d dir_x/sub && rmdir dir_x", true},
		{"rm -d on an empty directory", mk([]string{"emptyd"}, nil), "rm -d emptyd", true},
		{"rm -d on a directory the line emptied", mk([]string{"emptyd"}, map[string]string{"emptyd/x": "keep"}), "rm emptyd/x && rm -d emptyd", true},
		{"rm -d on a directory the line moved", mk([]string{"emptyd"}, nil), "mv emptyd emptyd2 && rm -d emptyd2", true},
		{"rmdir on a directory the line moved", mk([]string{"emptyd"}, nil), "mv emptyd emptyd2 && rmdir emptyd2", true},
		{"rm -d on a full directory the line moved", mk([]string{"emptyd"}, map[string]string{"emptyd/x": "keep"}), "mv emptyd emptyd2 && rm -d emptyd2", false},
		{"rm -d on a directory that is not empty", mk([]string{"emptyd"}, map[string]string{"emptyd/x": "keep"}), "rm -d emptyd", false},
		{"rm -d on a directory the line fills first", mk([]string{"emptyd"}, nil), "touch emptyd/x && rm -d emptyd", false},
		{"rm -d on a directory the line puts a directory in", mk([]string{"emptyd"}, nil), "mkdir emptyd/y && rm -d emptyd", false},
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

				if !tc.restores && asked > 0 {
					// The line cannot be taken back and it asked, as it must; whether
					// a journal entry was kept for what did run is not the point.
					if strings.Contains(errOut.String(), "can put things back") {
						t.Fatalf("%q was not recorded, but the prompt promised undo:\n%s", tc.line, errOut.String())
					}
					return
				}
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
