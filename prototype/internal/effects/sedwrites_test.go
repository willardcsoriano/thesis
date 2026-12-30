package effects

import (
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The question about an in-place sed script that writes or runs keeps the plan: the
// file edited is still listed, so an approved line has that file brought back.
func TestInPlaceSedThatWritesElsewhereKeepsThePlan(t *testing.T) {
	wd := t.TempDir()
	for _, name := range []string{"README", "notes.md"} {
		if err := os.WriteFile(filepath.Join(wd, name), []byte("MINE\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for line, asks := range map[string]bool{
		`sed -i 'w notes.md' README`:       true,
		`sed -i '1e rm notes.md' README`:   true,
		`sed -i 's/M/x/w notes.md' README`: true,
		`sed -i 's/M/x/' README`:           false,
	} {
		an := analyze(t, wd, line, false)
		asked := false
		for _, is := range an.Issues {
			asked = asked || strings.Contains(is.Reason, "the sed script writes files or runs commands")
		}
		if asked != asks {
			t.Errorf("%s: asked about the script = %v, want %v: %+v", line, asked, asks, an.Issues)
		}
		if !an.PlanStands() {
			t.Errorf("%s: the plan does not stand: %+v", line, an.Issues)
		}
		edits := false
		for _, e := range an.Effects {
			edits = edits || e.Kind == Write && e.Path == filepath.Join(wd, "README")
		}
		if !edits {
			t.Errorf("%s: README is not listed as written: %+v", line, an.Effects)
		}
	}
	// Without -i nothing is edited, and the line is one the analysis cannot read.
	if an := analyze(t, wd, `sed 'w notes.md' README`, false); an.PlanStands() {
		t.Errorf("sed w without -i: the plan stands: %+v", an.Issues)
	}
}

// A script is read command by command, and is safe only when all of it is read and
// nothing in it writes a file or runs a command.
func TestSedScriptMayWrite(t *testing.T) {
	for _, s := range []string{
		``, `p`, `s/a/b/`, `s/a/b/g`, `1,3d`, `/x/,/y/p`, `$!N;P;D`, `s|a|b|;s#c#d#2`,
		`y/abc/xyz/`, `/a/{s/x/y/;p}`, `1i\ text`, `r other`, `R other`, `s/w/e/`, `s/e/w/g`,
		`/w/p`, `/a/Ip`, `/a/I,/b/Mp`, `0,/a/p`, `1~2p`, `0~3d`, `5,+2p`, `5,~4p`, `$d`,
		`1 !p`, `1! p`, ` 1 , 3 p `, `\,a,p`, `\%w%,\%e%d`, `s/a/b/ g`, `s/a/b/gpI2`,
		`s/a/b/;p`, `{s/a/b/}`, `s/a/b/ # w b`, `# w b`, `p # e`, `p;#w b`,
		`:a;s/x//;ta;T a`, `:a` + "\n" + `ba`, `{:a;ba}`, `b;p`, `b end` + "\n" + `:end`,
		`a w b`, `a\` + "\n" + `w b`, `a x\` + "\n" + `w b`, `i\` + "\n" + `e date`,
		`c w b; w b`, `$!{a text` + "\n" + `}`, `q 1`, `Q`, `l 5;p`, `=;F;z;l`,
		`/x/{n;N};P;D`, `h;G;H;g;x`, `s/a\/w b/x/`, `s/[^/]*\///`, `s|[^/]*/|w|`,
		`s/[\/]/x/`, `s/[[:space:]]*$//`, `s/[]w]/x/`, `s/[^]]*]/x/`, `s/\[/x/`,
		`/^[[:alpha:]]/,/[0-9.=:]$/d`, `s/a` + `\` + "\n" + `b/c/`, `1{p` + "\n" + `}`, `s/[/]/x/`, `s/a[/]w b/x/`,
	} {
		if sedScriptMayWrite(s) {
			t.Errorf("%q: read as writing or unread, and it does neither", s)
		}
	}
	for _, s := range []string{
		// the three commands and the two flags, plainly
		`w b`, `W b`, `e`, `e date`, `1e rm b`, `s/a/b/w b`, `s/a/b/e`,
		// the spellings the search for them missed
		`s/a/z/ w b`, `s!a!z!w b`, `s_a_z_gw b`, `s%a%z%w b`, `1,/a/w b`, `/a/,/b/w b`,
		`\,a,w b`, `1~2w b`, `0,/a/w b`, `/a/Iw b`, `1,+2w b`, `1 !w b`, `/a/,$w b`,
		`bx;:x w b`, `s/a/cp a b/ e`, `1~1e cp a b`, `s!a!cp a b!e`,
		// after what sed reads as part of the line before
		`r x` + "\n" + `w b`, `a x` + "\n" + `w b`, `a` + "\n" + `w b`, `a\\` + "\n" + `w b`,
		`#` + "\n" + `w b`, `# \` + "\n" + `w b`, `b end w b`, `t x;w b`, `p};w b`,
		// after a bracket holding the delimiter, and brackets that do not close
		`s/[/]/x/w b`, `s/[a\\/]/x/w b`, `s/[\]/x/w b`, `s/[/x/`, `/[/p`, `s/[[:/x/`,
		// cut short, or not a script
		`s`, `s/a`, `s/a/b`, `y/a/b`, `/a`, `\`, `\,a`, `1`, `1,`, `1!`, `s/a/b/z`,
		`s\a\b\`, `s` + "\n" + `a` + "\n" + `b` + "\n", `k`, `v`, `p p`, `1,3 p x`, `{}`, `+3p`,
	} {
		if !sedScriptMayWrite(s) {
			t.Errorf("%q: read as safe", s)
		}
	}
}

// What the reader calls safe is put to the installed sed: with --sandbox, GNU sed
// refuses a script holding e, r, w or a w or e flag before it runs any of it, so
// nothing is written whatever the scripts hold. The pieces leave out r and R.
func TestSedScriptReadAsSafeIsSafeToSed(t *testing.T) {
	need(t, "sed")
	if out, err := exec.Command("sed", "--version").Output(); err != nil || !strings.Contains(string(out), "GNU sed") {
		t.Skip("needs GNU sed")
	}
	pieces := []string{
		"w x", "W x", "e", "e x", "s/", "s|", "s,", "a", "b", "t", ":", "y/", "i", "c",
		"/", "|", ",", "\\", "\n", ";", " ", "{", "}", "#", "!", "$", "0", "1", "~", "+",
		"[", "]", "^", ".", "=", "I", "M", "g", "p", "d", "q", "l", "w", "x", "[:alpha:]",
		"/a/", "1,3", "0,/a/", "\\,a,", "s/a/b/", "s/[", "]/x/",
	}
	rng := rand.New(rand.NewPCG(1, 2))
	ran := 0
	for n := 0; n < 200000 && ran < 1500; n++ {
		var b strings.Builder
		for k := 1 + rng.IntN(7); k > 0; k-- {
			b.WriteString(pieces[rng.IntN(len(pieces))])
		}
		script := b.String()
		if !strings.ContainsAny(script, "wWe") || sedScriptMayWrite(script) {
			continue
		}
		ran++
		cmd := exec.Command("sed", "--sandbox", "-n", "-e", script, "/dev/null")
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
		if out, _ := cmd.CombinedOutput(); strings.Contains(string(out), "disabled in sandbox mode") {
			t.Errorf("%q: read as safe, and sed finds e, r or w in it: %s", script, out)
		}
	}
	if ran < 100 {
		t.Errorf("only %d scripts were put to sed", ran)
	}
}

// Each of these overwrote a file with nothing saved, or ran a command unseen, so
// each asks, alone, through find and through a pipe.
func TestSedSpellingsThatWriteOrRunAreAsked(t *testing.T) {
	wd := t.TempDir()
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(wd, name), []byte("a\nb\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lines := []string{
		`sed -i 's/a/z/ w b' a`, `sed -i 's!a!z!w b' a`, `sed -i 's_a_z_gw b' a`,
		`sed -i 's%a%z%w b' a`, `sed -i '1,/a/w b' a`,
		`sed -n '/a/,/b/w b' a`, `sed -n '\,a,w b' a`, `sed -n '1~2w b' a`, `sed -n '0,/a/w b' a`,
		`sed -n '/a/Iw b' a`, `sed -n '1,+2w b' a`, `sed -n '1 !w b' a`, `sed -n '/a/,$w b' a`,
		`sed -n 'bx;:x w b' a`,
		`sed 's/a/cp a b/ e' a`, `sed '1~1e cp a b' a`, `sed 's!a!cp a b!e' a`,
		`find . -name a -exec sed -n '1~2w b' {} \;`, `find . -name a -exec sed -i 's/a/z/ w b' {} \;`,
		`cat a | sed -n '1~2w b'`, `sed -n -f script a`, `sed -i -f script a`,
		// find puts a name where the script goes, and the name may be any script
		`find . -name a -exec sed -n {} a \;`,
	}
	for _, line := range lines {
		if v := analyze(t, wd, line, true).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%s: not asked about: %v %v", line, v.Class, v.Reasons)
		}
	}
	for _, line := range []string{
		`sed -n '/a/,/b/p' a`, `sed -i 's/a/z/' a`, `sed -i -e 1d -e 's/b/y/g' a`, `cat a | sed 's|a|w|'`,
		`sed --line-length 20 -n l a`, `sed -n -- '1p' a`,
	} {
		if v := analyze(t, wd, line, true).Verdict(); v.Class == Unrecoverable {
			t.Errorf("%s: asked about: %v", line, v.Reasons)
		}
	}
}

// With -f no operand is the script, so every file named is one edited and saved.
func TestInPlaceSedWithAScriptFileListsEveryFile(t *testing.T) {
	wd := t.TempDir()
	for _, name := range []string{"a", "b", "s.sed"} {
		if err := os.WriteFile(filepath.Join(wd, name), []byte("a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, line := range []string{`sed -i -f s.sed a b`, `sed -i --file=s.sed a b`, `sed -i --file s.sed a b`} {
		an := analyze(t, wd, line, false)
		got := strings.Join(rel(wd, an), ", ")
		if got != "write a, write b" || !an.PlanStands() || an.Verdict().Class != Unrecoverable {
			t.Errorf("%s: effects %q, issues %+v", line, got, an.Issues)
		}
	}
}
