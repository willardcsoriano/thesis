package precapture

import (
	"os"
	"path/filepath"
	"testing"
)

// #631: a loop runs its commands again, so a move inside one is not one move.
// The second pass of `for i in 1 2; do mv a sub/deep; touch a; done` moves the
// new, empty a over the file the first pass moved, and nothing holds that one.
func TestKnownMoveInsideLoop(t *testing.T) {
	wd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wd, "sub", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(wd, name), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for line, want := range map[string]bool{
		// The same moves, once: known.
		"mv a sub/deep; touch a": true,
		"mv a sub/deep":          true,
		"ln a new":               true,
		// A loop around something else, and a move outside it.
		"for i in 1 2; do ls; done; mv a sub/deep":               true,
		"mv a sub/deep; for i in 1 2; do ls; done":               true,
		"while test -e none; do ls; done; mv a new":              true,
		"for i in 1 2; do cp a b; done":                          true,
		"for i in 1 2; do echo more >> a; done":                  true,
		"if test -e a; then mv a sub/deep; fi":                   true,
		"{ mv a sub/deep; }":                                     true,
		"(mv a sub/deep)":                                        true,
		"for i in 1; do for j in 1; do ls; done; done; mv a new": true,
		// The loops still open after one inside them has ended.
		"for i in 1 2; do for j in 1; do ls; done; mv a sub/deep; touch a; done":  false,
		"for i in 1 2; do while false; do ls; done; mv a sub/deep; touch a; done": false,
		"for i in 1 2; do mv a sub/deep; touch a; done":                           false,
		"for i in 1 2; do mv a sub/deep; done":                                    false,
		"for i in 1; do mv a sub/deep; done":                                      false,
		"for i in 1 2; do mv a b; touch a; done":                                  false,
		"for i in 1 2; do mv -f a sub/deep; touch a; done":                        false,
		"for i in 1 2; do touch a; mv a new; done":                                false,
		"for i in 1 2; do (mv a sub/deep); touch a; done":                         false,
		"for i in 1 2; do { mv a sub/deep; touch a; }; done":                      false,
		"for i in 1 2; do if true; then mv a sub/deep; fi; touch a; done":         false,
		"for i in 1 2; do test -e a && mv a sub/deep; touch a; done":              false,
		"for i in 1 2; do mv a sub/deep | cat; touch a; done":                     false,
		"for i in 1 2; do echo $(mv a sub/deep); touch a; done":                   false,
		"for i in 1 2; do cat <(mv a sub/deep); touch a; done":                    false,
		"for i in 1 2; do command mv a sub/deep; touch a; done":                   false,
		"for i in 1; do for j in 1 2; do mv a sub/deep; touch a; done; done":      false,
		"for i in 1 2; do while mv a sub/deep; do touch a; done; done":            false,
		"while mv a sub/deep; do touch a; done":                                   false,
		"while test -e a; do mv a sub/deep; done":                                 false,
		"while true; do mv a sub/deep; touch a; done":                             false,
		"until mv a none/x; do touch a; done":                                     false,
		"until test -e stop; do mv a sub/deep; touch a stop; done":                false,
		"for i in 1 2; do ln -f a b; done":                                        false,
		"for i in 1 2; do ln a new; done":                                         false,
		"for i in 1 2; do ln -sf a b; done":                                       false,
		"ls; for i in 1 2; do mv a sub/deep; touch a; done; ls":                   false,
		"for i in 1 2; do mv a sub/deep; touch a; done &":                         false,
	} {
		if got := Known(line, wd); got != want {
			t.Errorf("Known(%q) = %v, want %v", line, got, want)
		}
	}
}
