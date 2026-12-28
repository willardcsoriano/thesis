package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #612: with SYNAPSE_ANALYSIS=off a line that is not a plain shape the copy is
// shown to save asks, and says undo will not bring files back, instead of each
// misread spelling being fixed on its own. The lines are the ones that lost a
// file in #589, #594, #595, #596, #597, #600, #609 and #611, and the three the
// reviewer of #589 named.

// offFolder holds what those issues set up, in one folder.
var offFolder = map[string]string{
	"a":           "a\n",
	"important":   "important\n",
	"b2":          "b2\n",
	"f":           "IMPORTANT-F\n",
	"h":           "IMPORTANT-H\n",
	"sub/a":       "sub a\n",
	"sub/l":       "OLD-L\n",
	"sub/deep/x":  "deep x\n",
	"outside/a":   "outside a\n",
	"dst/present": "present\n",
}

// runOff runs one approved line with the analysis off in a fresh copy of
// offFolder. It reports whether the person was asked and warned, and gives
// every file back by undo when the entry holds one.
func runOff(t *testing.T, line string) (asked, warned bool, before, after map[string]string, errText string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SYNAPSE_ANALYSIS", "off")
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-q")
	for name, content := range offFolder {
		put(t, filepath.Join(dir, name), content)
	}
	t.Chdir(dir)
	before = fileContents(t, dir)
	journal := filepath.Join(t.TempDir(), "undo.log")
	server := scriptedOllamaServer(t, []string{line, "DONE"})
	defer server.Close()
	var out, errOut bytes.Buffer
	runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { asked = true; return true }, &out, &errOut, journal)
	warned = strings.Contains(errOut.String(), "undo will NOT")
	if entry, ok, err := undo.PeekLastJournal(journal); err == nil && ok {
		// A warned line told the person undo may not restore it, so an undo
		// that cannot is no failure there.
		if errs := undo.Apply(entry); len(errs) != 0 && !warned {
			t.Errorf("undo errors: %v", errs)
		}
	}
	return asked, warned, before, fileContents(t, dir), errOut.String()
}

func kept(t *testing.T, line string, before, after map[string]string, errText string) {
	t.Helper()
	for name, want := range before {
		if strings.HasPrefix(name, ".git/") {
			continue
		}
		if got, ok := after[name]; !ok || got != want {
			t.Errorf("%q: %q after the line and undo = %q (there: %v), want %q\n%s", line, name, got, ok, want, errText)
		}
	}
}

func TestOffUnknownLinesAskWithTheWarningOrAreUndone(t *testing.T) {
	for _, line := range []string{
		// #594: two operands, the file named last is the only one read.
		"truncate -s0 a important",
		"sed -i d a important",
		// #595: the -a of ls is not tee's.
		"ls -la | tee important",
		// #596: options joined with -i.
		"sed -Ei d important",
		"sed -ri d important",
		// #597: a script with a separator, and -e.
		"sed -e 'd;p' -i a",
		"sed -e 's/.*/x/;p' -i a",
		// #600: quotes and a comment that a pattern reads as the end of the line.
		`sed -i "s/a/\"/" a; echo "done"`,
		`sed -i s/a/\'/ a`,
		`sed -i "s/\"//g;s/^/z/" a`,
		`truncate -s0 a \"`,
		"sed -i d a # keep the header's twin; echo 'x'",
		// #609: a move, then a write into what it moved.
		"mv sub sub2 && mv -f f sub2/l",
		"mv sub sub2 && cp h sub2/l",
		"mv -f f sub/l",
		// #611: an edit, then a move.
		"sed -i d a && mv b2 sub",
		"truncate -s0 a && mv b2 sub",
		// #589 and what its reviewer named.
		"truncate -s0 a && truncate -s0 important",
		"sed -i d a; sed -i d important",
		"truncate -s0 new && sed -n p a; sed -i d a && mv b2 dst/",
		"sed -n p a; sed -i d sub/a && mv sub new",
		"sed -i d sub/a && mv sub new && ln -s ../outside sub",
		// The delivery review of #616: lines nothing saves, spelled so that a
		// word read as plain text misses them.
		"unlink b2",
		"command unlink b2",
		"mv b2 sub; unlink a",
		"find . -name b2 '-delete'",
		`find . -name b2 "-delete"`,
		`find . -name b2 -dele\te`,
		"find . -name b2 -dele''te",
		"find . -name b2 '-fprint' a",
		"x=-delete; find . -name b2 $x",
		"sort b2 --out=a",
		"sort b2 --o=a",
		"sort b2 --outpu a",
		"x=-oa; sort $x b2",
		"git log '--output=a'",
		"git diff '--output' a",
		`git -C . log "--output=a"`,
		`x=--output=a; git log "$x"`,
		"echo x 1<> a",
		"cat b2 1<> a",
	} {
		t.Run(strings.NewReplacer("/", "_", " ", "_", "\n", "<LF>").Replace(line), func(t *testing.T) {
			asked, warned, before, after, errText := runOff(t, line)
			if !asked {
				t.Fatalf("%q did not ask\n%s", line, errText)
			}
			if warned {
				return // the person was told before the line ran
			}
			kept(t, line, before, after, errText)
		})
	}
}

// A plain shape is saved whole: it asks as before, and says nothing false.
func TestOffPlainShapesStillSaveAndRestore(t *testing.T) {
	for _, line := range []string{
		"truncate -s0 important",
		"truncate -s 0 a",
		"sed -i d a",
		"sed -i s/a/z/ a",
		"sed -i -E s/a/z/ a",
		"cp important a",
		"cp -f important sub/a",
		"mv f h",
		"mv -f f sub/l",
		"echo x | tee important",
		"echo x > important",
		"cat a > important",
		"ls -la > important",
		"dd if=a of=important",
		"sed -n p a; sed -i d a",
		"rm a",
		"rm a important",
	} {
		t.Run(strings.NewReplacer("/", "_", " ", "_").Replace(line), func(t *testing.T) {
			asked, warned, before, after, errText := runOff(t, line)
			if !asked {
				t.Fatalf("%q did not ask", line)
			}
			if warned {
				t.Errorf("%q is a plain shape that is saved whole, but the question said undo will NOT bring files back\n%s", line, errText)
			}
			kept(t, line, before, after, errText)
		})
	}
}

// Lines that change nothing a copy would need, or only add, run unasked.
func TestOffReadingAndAddingLinesAreNotAsked(t *testing.T) {
	for _, line := range []string{
		"ls -la",
		"sed -E d important",
		"sed -n p a",
		"cat a | grep a",
		"echo x | tee -a important",
		"echo x >> important",
		"mkdir d && mv b2 d/",
		"cp a new",
		"touch new",
		"git status",
	} {
		t.Run(strings.NewReplacer("/", "_", " ", "_").Replace(line), func(t *testing.T) {
			asked, _, _, _, errText := runOff(t, line)
			if asked {
				t.Errorf("%q asked, but it changes nothing a copy would need\n%s", line, errText)
			}
		})
	}
}
