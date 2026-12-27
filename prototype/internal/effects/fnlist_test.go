package effects

import "testing"

// #415: the parser reads `f() { ...; } && f` as a function whose body is the whole
// list, so the call was never seen and the removal inside ran unasked. Bash defines f
// from the block alone and then calls it. Such a line asks.
func TestFunctionDefinedInAListIsAskedAbout(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		"f() { rm a.txt; } && f",
		"true && f() { rm a.txt; } && f",
		"f() { rm a.txt; } || f",
		"false || f() { rm a.txt; } && f",
		"f() { rm a.txt; } & f",
		"f() { rm a.txt; } | cat; f",
		"! f() { rm a.txt; } && f",
		"f() { rm a.txt; } 2>/dev/null && f",
		"f() ( rm a.txt ) && f",
		"function f { rm a.txt; } && f",
		"function f() { rm a.txt; } && f",
		"f() { rm a.txt; } && g() { :; } && f",
		"cd . && f() { rm a.txt; } && f",
		"f() { rm a.txt; }; f",
		"f() { rm a.txt; }\nf",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class == Recoverable {
			t.Errorf("%q: recoverable, want it asked about", cmd)
		}
	}
}
