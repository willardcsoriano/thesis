package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
	"synapseos/internal/treesnap"
)

// #471: a git subcommand that only reads was let through unasked when something
// else on the line made it run a program or write a file: a -c setting naming a
// program git runs (core.fsmonitor), or an xargs argument that arrives only at run
// time (--output=FILE). Each line below is declined at its question, and the folder
// must be exactly as it was.
var gitConfigOptionLines = []struct {
	line  string
	asked bool // false: a harmless setting, no question wanted
}{
	{line: "git -c core.fsmonitor='rm -f untracked.txt;:' status", asked: true},
	{line: "git -C . -c core.fsmonitor=./fsm.sh status", asked: true},
	{line: "git --git-dir=.git -c core.fsmonitor=./fsm.sh status", asked: true},
	{line: "git --namespace=n -c core.fsmonitor=./fsm.sh status", asked: true},
	{line: "git -c CORE.FSMonitor=./fsm.sh status", asked: true},
	{line: "git -c core.fsmonitor=./fsm.sh diff", asked: true},
	{line: "git -c core.pager=./fsm.sh -p status", asked: true},
	{line: "git --config-env=core.fsmonitor=FSM status", asked: true},
	{line: "git --config-env core.fsmonitor=FSM status", asked: true},
	{line: "git -c core.fsmonitor=true -c color.ui=always status", asked: true},
	{line: "git -c color.ui=always status", asked: false},
	{line: "git -c core.quotepath=off -c core.abbrev=12 log --oneline", asked: false},
	{line: "echo --output=untracked.txt | xargs git diff", asked: true},
	{line: "echo --output=untracked.txt | xargs -n1 git diff", asked: true},
	{line: "echo --output=untracked.txt | xargs git log", asked: true},
	{line: "echo untracked.txt | xargs -I{} git diff --output={}", asked: true},
	{line: "echo --output=untracked.txt | xargs -0 git diff", asked: true},
	{line: "echo keep.txt | xargs git diff --", asked: false},
	{line: "echo keep.txt | xargs git log --oneline --", asked: false},
}

func TestGitConfigOptionAndXargsArgumentAreAskedAbout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in this environment")
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, c := range gitConfigOptionLines {
			t.Run(mode+"/"+c.line, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				dir := t.TempDir()
				put(t, filepath.Join(dir, "keep.txt"), "base\n")
				runGit(t, dir, "init", "-q")
				runGit(t, dir, "config", "user.email", "t@t")
				runGit(t, dir, "config", "user.name", "t")
				runGit(t, dir, "add", "keep.txt")
				runGit(t, dir, "commit", "-q", "-m", "one")
				put(t, filepath.Join(dir, "keep.txt"), "precious\n")
				put(t, filepath.Join(dir, "untracked.txt"), "new\n")
				// The program the setting names. The first line below spells the
				// deletion out in the setting, which is easy to see; this hides it.
				put(t, filepath.Join(dir, "fsm.sh"), "#!/bin/sh\nrm -f untracked.txt\n")
				if err := os.Chmod(filepath.Join(dir, "fsm.sh"), 0o755); err != nil {
					t.Fatal(err)
				}
				// --config-env reads the setting's value from this variable.
				t.Setenv("FSM", "./fsm.sh")
				t.Chdir(dir)
				before := takeTree(t, dir)

				asked := 0
				server := scriptedOllamaServer(t, []string{c.line, "DONE"})
				defer server.Close()
				var out, errOut bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(string) bool { asked++; return false }
				runLoop(context.Background(), ollama.New(server.URL), "m", "look", confirm, &out, &errOut, journal)

				if c.asked && asked == 0 {
					t.Errorf("the line was not asked about:\n%s", errOut.String())
				}
				if !c.asked && asked != 0 {
					t.Errorf("a harmless setting was asked about:\n%s", errOut.String())
				}
				if c.asked {
					var changed []string
					for _, p := range treesnap.Diff(before, takeTree(t, dir)) {
						if !strings.Contains(p, ".git/") {
							changed = append(changed, p)
						}
					}
					if len(changed) != 0 {
						t.Errorf("declined, yet the folder changed: %q", changed)
					}
				}
			})
		}
	}
}
