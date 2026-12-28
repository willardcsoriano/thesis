package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// #310: every way of writing git clean's options must leave each removed byte
// restored by undo, or warned about before the line ran. restored marks the
// lines that must do the first: a warning on everything would pass otherwise.
var cleanOptionLines = []struct {
	line     string
	restored bool
}{
	{"git clean -f", true},
	{"git clean -fq", true},
	{"git clean -qfd", true},
	{"git clean -q -f -d", true},
	{"git clean -f --quiet", true},
	{"git clean --quiet --force -d", true},
	{"git clean -f -q -d; eval true", false},
	{"rm important; git clean -fdq", false},
	{"git clean -fdx -e '*.log'", true},
	{"git clean -fdx -e'*.log'", true},
	{"git clean -e '*.log' -fdx", true},
	{"git clean -fdxe '*.log'", true},
	{"git clean -fdx -qe '*.log'", true},
	{"git clean -fdx --exclude='*.log'", true},
	{"git clean -fdx --exclude '*.log'", true},
	{"git clean -f -efoo.d", true},
	{"git clean -f -e qXdx", true},
	{"git clean -f -e -n", true},
	{"git clean -f --exclude -n", true},
	{"git clean -f -e --", true},
	{"git clean -fe u -- important", true},
	{"git clean -ffd", true},
	{"git clean -f -f -d -q", true},
	{"git -C sub clean -fq", true},
	{"git -C sub -C .. clean -fdq", true},
	{"cd newdir && git clean -fdq", true},
	{"git clean -f --qui", false},
	{"git clean -f -n --no-dry-run", false},
	{"git -c core.excludesFile=/dev/null clean -f", false},
	{"git -c core.quotePath=false clean -f", false},
	// #485: the parser and bash read these words differently, so the dry run
	// listed something other than what the line removes. A carriage return
	// not before a newline is an ordinary character to bash; a tilde after =
	// is expanded by it.
	{"git clean -fd -e keep\rzz", false},
	{"git clean -fd -e a=~", false},
	{"git clean -fd -e keep:~", false},
	{"git clean -fd --exclude=a=~", false},
}

func TestGitCleanOptionsAreUndoneOrSaidNotToBe(t *testing.T) {
	for _, mode := range []string{"strict", "off"} {
		for _, c := range cleanOptionLines {
			t.Run(mode+"/"+c.line, func(t *testing.T) {
				dir, _ := cleanRepo(t)
				// Names git quotes, and a repository that only -ff removes.
				for _, name := range []string{"café", `a"b`, `back\slash`, "trail ", "new\nline", "keep", "a=~", "keep:~"} {
					put(t, filepath.Join(dir, name), "content of "+name)
				}
				put(t, filepath.Join(dir, "nested", "f"), "content of nested/f")
				runGit(t, filepath.Join(dir, "nested"), "init", "-q")
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("LANGUAGE", "de")
				t.Setenv("LANG", "de_DE.UTF-8")
				before := takeTree(t, dir)
				journal := filepath.Join(t.TempDir(), "undo.log")
				server := scriptedOllamaServer(t, []string{c.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", func(string) bool { return true }, &out, &errOut, journal)
				warned := strings.Contains(errOut.String(), "undo will NOT")
				if warned {
					if c.restored && mode == "strict" {
						t.Errorf("warned, want the line undone:\n%s", errOut.String())
					}
					return
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil {
					t.Fatal(err)
				}
				if ok {
					if errs := undo.Apply(entry); len(errs) != 0 {
						t.Errorf("undo errors: %v", errs)
					}
				}
				var lost []string
				for _, p := range treesnap.Diff(before, takeTree(t, dir)) {
					if !strings.Contains(p, " .git/") && !strings.HasSuffix(p, " .git") {
						lost = append(lost, p)
					}
				}
				if len(lost) != 0 {
					t.Errorf("not warned, and after undo the folder differs: %q\n%s", lost, errOut.String())
				}
			})
		}
	}
}
