package main

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/undo"
)

// #309: a line that writes into a file and then removes it. A hardlink kept
// for undo is the file written into, so these compare every file's content.

// overwriteLines are confirmed lines. covered says undo must give back every
// file's content without the question warning that it could not.
var overwriteLines = []struct {
	line    string
	covered bool
}{
	{"echo new > important; rm important", true},
	{"echo new > important && rm important", true},
	{"echo new > important\nrm important", true},
	{"echo more >> important; rm important", true},
	{"cp a important; rm important", true},
	{"sed -i s/keep/lost/ important; rm important", true},
	// A relative redirect after cd names a file the classifier cannot tell (#353).
	{"cd sub && echo new > a && rm a", false},
	{"echo new > important; rm -r sub important", true},
	{"truncate -s 0 sub/a && rm -r sub", true},
	{"echo new | tee important; rm important", true},
	// A command the off mode cannot read asks with the warning (#612).
	{"python3 -c 'open(\"important\",\"w\")'; rm important", false},
	{"echo new > important; echo done", true},
	{"ln important other; echo new > other; rm important", false},
	// A cd after a removal of something else still gets where it says.
	{"rm u; cd sub; rm a", true},
	{"rm u; cd sub; echo new > a; rm a", false},
	// A cd that may fail: what follows could run in either folder.
	{"rm -r sub; cd sub; rm important", false},
	{"rm -r sub; cd sub; echo new > important", false},
	{"cd nowhere; rm important", false},
	{"cd link; rm a", false},
	{"mv a important; rm important", false},
	{"f=important; echo new > $f; rm important", false},
	{"for f in important; do echo new > $f; done; rm u", false},
	{"cd $PWD && echo new > important; rm u", false},
	// #361: a write inside a substitution or through >&, then a removal.
	{"x=$(echo new | tee important); rm important", true},
	{"v=$(cp a important); rm important", true},
	{"echo new >& important; rm important", true},
	{"echo hi $(echo new > important); rm important", true},
	{"cat <(echo new > important) > /dev/null; rm important", true},
	{"x=$(rm a); echo $x", true},
	{"x=$(cd sub; rm a); echo $x", true},
	{"if true; then cd sub; rm a; fi", true},
	// A cd inside a compound that does not apply to a later rm (#361 review).
	{"cd sub; if false; then cd ..; else rm a; fi", true},
	{"cd sub; for i in 1; do (cd ..); rm a; done", true},
	{"cd sub; if true; then (cd ..); rm a; fi", true},
	{"cd sub; for i in 1; do v=$(cd ..; pwd); rm a; done", true},
	{"cd sub; if true; then true | cd ..; rm a; fi", true},
	{"cd sub; if true; then cd .. & rm a; fi", true},
	// #461: after a cd that may not run the folder is one of two, so the line
	// asks. The first two come back all the same, since the first rm is also
	// read in the starting folder; the next ones lose a file that way.
	{"true || cd sub; rm a", false},
	{"false && cd sub; rm a", false},
	{"true || cd sub; rm u; rm a", false},
	{"test -e u || cd sub; rm u; rm a", false},
	{"cd sub; false && cd ..; rm a", false},
	// #361: a folder change that is not cd.
	{"if true; then cd sub; fi; rm a", false},
	{"pushd sub; rm a", true},
	{"command cd sub; rm a", true},
	{"true || cd sub; echo new > a; rm a", false},
	{"pushd sub; echo new > a; rm a", false},
}

// contents is every file under root, by name, with what it holds.
func fileContents(t *testing.T, root string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return err
		}
		b, err := os.ReadFile(p)
		got[p[len(root)+1:]] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestOverwriteThenRemoveIsUndoneOrSaidNotToBe(t *testing.T) {
	for _, c := range overwriteLines {
		t.Run(c.line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := filepath.Join(t.TempDir(), "work")
			for name, content := range map[string]string{"important": "keep me\n", "a": "from a\n", "u": "u\n", "sub/a": "sub a\n"} {
				put(t, filepath.Join(dir, name), content)
			}
			if err := os.Symlink("sub", filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
			t.Chdir(dir)
			before := fileContents(t, dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{c.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { asked = true; return true }, &out, &errOut, journal)
			if !asked {
				// A line the classifier lets through unasked promises nothing.
				t.Logf("not asked about: %s", errOut.String())
			}

			warned := strings.Contains(errOut.String(), "undo will NOT")
			if asked && c.covered == warned {
				t.Errorf("warned = %v, want %v:\n%s", warned, !c.covered, errOut.String())
			}
			if warned {
				return
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			after := fileContents(t, dir)
			for name, want := range before {
				if got, ok := after[name]; !ok || got != want {
					t.Errorf("%s after undo = %q (there: %v), want %q", name, got, ok, want)
				}
			}
		})
	}
}

// A line that removes a in another folder says nothing about the a here, so
// undo must not put an older copy over what was written to it since.
func TestRemovalElsewhereKeepsNothingHere(t *testing.T) {
	for _, line := range []string{
		"cd sub && rm a && echo ok",
		"cd sub; rm a; echo ok",
		"cd sub && rm a || echo no",
	} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := filepath.Join(t.TempDir(), "work")
			put(t, filepath.Join(dir, "a"), "from a\n")
			put(t, filepath.Join(dir, "sub/a"), "sub a\n")
			t.Chdir(dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
			put(t, "a", "edited later\n")

			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			got := fileContents(t, dir)
			if got["a"] != "edited later\n" || got["sub/a"] != "sub a\n" {
				t.Errorf("after undo a = %q, sub/a = %q, want the edit and the removed file", got["a"], got["sub/a"])
			}
		})
	}
}

// A cd that is skipped or fails leaves the removal in this folder.
func TestSkippedCdStillKeepsWhatIsRemovedHere(t *testing.T) {
	for _, line := range []string{
		"test -d out || cd sub && rm a",
		"mv sub x; cd sub; rm a",
		"false && cd sub; rm a",
		"cd sub || rm a",
	} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := filepath.Join(t.TempDir(), "work")
			put(t, filepath.Join(dir, "a"), "from a\n")
			put(t, filepath.Join(dir, "sub/a"), "sub a\n")
			if line == "cd sub || rm a" {
				if err := os.RemoveAll(filepath.Join(dir, "sub")); err != nil {
					t.Fatal(err)
				}
			} else {
				put(t, filepath.Join(dir, "out/keep"), "")
			}
			t.Chdir(dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
			if _, err := os.Lstat("a"); !os.IsNotExist(err) {
				t.Fatalf("the line did not remove ./a: %v\n%s", err, errOut.String())
			}
			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			if got := fileContents(t, dir)["a"]; got != "from a\n" {
				t.Errorf("a after undo = %q", got)
			}
		})
	}
}

// A removal that never ran must not put the old copy over a later edit.
func TestRemovalThatDidNotRunKeepsLaterEdits(t *testing.T) {
	for _, line := range []string{
		"false && rm a; ls",
		"ls nope && rm a",
		`false && rm -r sub; echo "rm done"`,
	} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := filepath.Join(t.TempDir(), "work")
			put(t, filepath.Join(dir, "a"), "from a\n")
			put(t, filepath.Join(dir, "sub/a"), "sub a\n")
			t.Chdir(dir)
			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
			// Written in place, as an append or most shell writes are.
			put(t, "a", "edited later\n")
			put(t, "sub/a", "edited later\n")

			entry, ok, err := undo.PeekLastJournal(journal)
			if err != nil || !ok {
				return // nothing to undo
			}
			if errs := undo.Apply(entry); len(errs) != 0 {
				t.Errorf("undo errors: %v", errs)
			}
			got := fileContents(t, dir)
			if got["a"] != "edited later\n" || got["sub/a"] != "edited later\n" {
				t.Errorf("after undo a = %q, sub/a = %q, want the edits", got["a"], got["sub/a"])
			}
		})
	}
}

// One file that cannot be read must not stop the rest of the tree being kept,
// and what could not be copied is named.
func TestUnreadableFileDoesNotStopTheTreeBeingKept(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of any mode")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SYNAPSE_ANALYSIS", "off")
	dir := filepath.Join(t.TempDir(), "work")
	for name, content := range map[string]string{"build/a": "a\n", "build/locked": "secret\n", "build/sub/z": "z\n"} {
		put(t, filepath.Join(dir, name), content)
	}
	locked := filepath.Join(dir, "build/locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	journal := filepath.Join(t.TempDir(), "undo.log")
	server := scriptedOllamaServer(t, []string{"ls; rm -rf build", "DONE"})
	defer server.Close()
	var out, errOut bytes.Buffer
	runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
	if !strings.Contains(errOut.String(), "locked") {
		t.Errorf("the file that could not be copied is not named:\n%s", errOut.String())
	}

	entry, ok, err := undo.PeekLastJournal(journal)
	if err != nil || !ok {
		t.Fatalf("no journal entry: %v\n%s", err, errOut.String())
	}
	if errs := undo.Apply(entry); len(errs) != 0 {
		t.Errorf("undo errors: %v", errs)
	}
	if err := os.Chmod(locked, 0o600); err != nil {
		t.Fatal(err)
	}
	got := fileContents(t, dir)
	for name, want := range map[string]string{"build/a": "a\n", "build/locked": "secret\n", "build/sub/z": "z\n"} {
		if got[name] != want {
			t.Errorf("%s after undo = %q, want %q", name, got[name], want)
		}
	}
}

// A git clean inside backquotes is not previewed from its source text: inside
// backquotes the shell takes \" off first, so a pathspec that looks quoted in
// the source ran as a command in the dry run, after the person approved
// (#361, review). The file must still be there, and the line asked about.
func TestGitCleanInBackquotesIsNotPreviewedFromSource(t *testing.T) {
	const clean = "`git clean -fd -e \\\"p\\\" -- \\\"q;find . -name important -delete;\\\"`"
	for _, line := range []string{
		`x="` + clean + `"`,
		`false && x="` + clean + `"`,
		`false && echo "` + clean + `"`,
		`false && rm u "` + clean + `"`,
		`if false; then echo "` + clean + `"; fi`,
	} {
		for _, mode := range []string{"off", "strict"} {
			t.Run(mode+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "important"), "keep me\n")
				put(t, filepath.Join(dir, "u"), "u\n")
				t.Chdir(dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
				if _, err := os.Stat(filepath.Join(dir, "important")); err != nil {
					t.Errorf("important was removed by the dry run: %v\n%s", err, errOut.String())
				}
			})
		}
	}
}

// A line continuation inside a git clean word is dropped by the parser but
// joined by the shell, so a preview cut from the source ran "$(rm important)"
// as a command in the dry run, after the person approved (#361, review). The
// preview is built from what the parser read, quoted, so the file stays.
func TestGitCleanWithLineContinuationIsPreviewedFromParsedWords(t *testing.T) {
	nl := "\\\n"
	for _, line := range []string{
		`false && x=$(git clean -fd -- "$` + nl + `(rm important)")`,
		`false && echo "$(git clean -fd -- "$` + nl + `(rm important)")"`,
		`false && rm u "$(git clean -fd -- "$` + nl + `(rm important)")"`,
		`false && cat <(git clean -fd -- "$` + nl + `(rm important)")`,
		`false && x=$(git clean -fd -e "$` + nl + `(rm important)")`,
		`false && x=$(git clean -fd --exclude="$` + nl + `(rm important)")`,
		"false && x=$(git clean -fd -- $" + nl + "'a\\' '&&rm important #'\n)",
	} {
		for _, mode := range []string{"off", "strict"} {
			t.Run(mode+"/"+line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := filepath.Join(t.TempDir(), "work")
				put(t, filepath.Join(dir, "important"), "keep me\n")
				put(t, filepath.Join(dir, "u"), "u\n")
				t.Chdir(dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
				if _, err := os.Stat(filepath.Join(dir, "important")); err != nil {
					t.Errorf("important was removed by the dry run: %v\n%s", err, errOut.String())
				}
			})
		}
	}
}
