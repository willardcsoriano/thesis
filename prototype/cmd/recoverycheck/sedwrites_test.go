package main

import "testing"

// sed writes a file with w, W and the w flag of s, and runs a command with e and
// the e flag, under any address and any delimiter. The search for those spellings
// missed most of them: the line ran unasked and undo did not bring b back.

const sedSetup = `printf 'a\nb\nc\n' > a && echo keep > b`

func TestSedThatWritesOrRunsIsAsked(t *testing.T) {
	asked(t, sedSetup, []string{
		// With -i only a was saved, and b was overwritten.
		`sed -i 's/a/z/ w b' a`,
		`sed -i 's!a!z!w b' a`,
		`sed -i 's_a_z_gw b' a`,
		`sed -i 's%a%z%w b' a`,
		`sed -i '1,/a/w b' a`,
		// Without -i the line was classed recoverable with nothing saved.
		`sed -n '/a/,/b/w b' a`,
		`sed -n '\,a,w b' a`,
		`sed -n '1~2w b' a`,
		`sed -n '0,/a/w b' a`,
		`sed -n '/a/Iw b' a`,
		`sed -n '1,+2w b' a`,
		`sed -n '1 !w b' a`,
		`sed -n '/a/,$w b' a`,
		`sed -n 'bx;:x w b' a`,
		// A command run unseen.
		`sed 's/a/cp a b/ e' a`,
		`sed '1~1e cp a b' a`,
		`sed 's!a!cp a b!e' a`,
		// Through find and through a pipe.
		`find . -name a -exec sed -n '1~2w b' {} \;`,
		`find . -name a -exec sed -i 's/a/z/ w b' {} \;`,
		`find . -name a -exec sed 's!a!cp a b!e' {} \;`,
		`cat a | sed -n '1~2w b'`,
		// A script in a file is not on the line.
		`printf 'w b\n' > s && sed -n -f s a`,
		`printf 'w b\n' > s && sed -i --file=s a`,
	})
}

func TestOrdinarySedEditsRunAndRestore(t *testing.T) {
	ranAndRestored(t, sedSetup, []string{
		`sed -i 's/a/z/' a`,
		`sed -i -e 1d -e 's/b/y/g' a`,
		`sed -i '/a/,/b/d' a b`,
		`sed -i.bak 's|a|w e|2' a`,
		`sed -i '$!N;P;D' a`,
		`sed -i '/a/{s/a/x/;p}' a`,
		`sed -i '1i\ text' a`,
		`sed -i 'y/abc/xyz/' a`,
		`sed -i -E 's/[[:alpha:]]+$/w/g' a`,
		`sed -i ':a;s/a//;ta' a`,
		`sed -i -- 's/[^/]*\///' a`,
		`find . -name a -exec sed -i 's/a/z/' {} \;`,
	})
}

func TestBorderlineSedRestoresOrAsks(t *testing.T) {
	askOrRestore(t, sedSetup, []string{
		// A delimiter inside brackets, which not every sed reads alike.
		`sed -i 's/[/]/x/' a`,
		`sed -i 's/a/b/;v' a`,
		`sed -i --expression='s/a/z/' a`,
		`sed -i --line-length 5 'l' a`,
		`sed -i --posix 's/a/z/' a`,
		`sed -i --sandbox 's/a/z/' a`,
		`sed -i --debug 's/a/z/' a`,
		`sed -i -s -z -r 's/a/z/' a b`,
		`sed -i 'r b' a`,
		`sed -i 's/a/z/' a; sed -n p b`,
		// With -e the first word is a file, so the script is only }, which sed refuses.
		`sed -n '$!{/a/w b' -e '}' a`,
		`sed -i '1{w b' -e '}' a`,
	})
}

// Spellings the reader was not written against: other delimiters, addresses and
// flag orders, several -e, several lines, and other ways of reaching sed.
func TestFurtherSedSpellingsThatWriteOrRunAreAsked(t *testing.T) {
	asked(t, sedSetup, []string{
		`sed -i 's/a/b/gpw b' a`,
		`sed -n 's/a/b/Iw b' a`,
		`sed 's/a/touch c/2e' a`,
		`sed -n '/a/{p};w b' a`,
		`sed -n ':top;$!{N;btop};w b' a`,
		`sed -i -e 's/a/z/' -e 'w b' a`,
		`sed -i --expression=1d --expression='w b' a`,
		"sed -n 'p\nw b' a",
		`sed -n -e '$!{/a/w b' -e '}' a`,
		`sed --in-place=.bak 's/a/z/w b' a`,
		`sed -ni 'w b' a`,
		`sed 'e' a`,
		`sed '1e' a`,
		`sed 'w /dev/stdout' a`,
		`sed -n 's,a,z,M w b' a`,
		`sed -n 's@a@z@  w b' a`,
		`sed -n '\#a#M,+1 W b' a`,
		`sed -n -e '2 , $ { y/a/b/ ; w b' -e '}' a`,
		`sed -nE 's:(a):\1:mgw b' a`,
		`sed -n '/[]/]/w b' a`,
		`sed -n '/a/ I , /c/ M ! w b' a`,
		`sed -n -e '1{h};${x;w b' -e '}' a`,
		`sed -zn 'w b' a`,
		"sed -n '# note\nw b' a",
		"sed -n 'i\\\nhead\nw b' a",
		`sed -ne 'a\' -e 'text' -e 'w b' a`,
		`sed 's;a;date;ge' a`,
		`sed -f /dev/stdin a <<< 'w b'`,
		`printf 'a\n' | sed -n 'w b'`,
		`sed -n --expression 'w b' a`,
		`sed -n -- 'w b' a`,
		`sed -s -n '$w b' a b`,
		`x='w b'; sed -n "$x" a`,
		`sed -n "1$(echo w) b" a`,
		`bash -c "sed -n '1~3w b' a"`,
		`env sed -n '0~1w b' a`,
		`find . -name a | xargs sed -n '$w b'`,
		`find . -name a -execdir sed -i 's|a|z|w ../b' {} +`,
		`sed -l 5 -n 'l;w b' a`,
		`sed -n 's/a/z/;T;w b' a`,
		`sed --line-length=3 -n -e '/a/!{=;w b' -e '}' a`,
		`sed -n -e 'r a' -e 'w b' a`,
		`find . -name a -exec sed -n -e p -e 'w b' {} +`,
		`for f in a; do sed -n '/b/,+1w b' "$f"; done`,
		`sed -n -e '1~2{s/a/b/;w b' -e '}' a`,
	})
}
