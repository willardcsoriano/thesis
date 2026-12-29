package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

const noFilesBack = "undo will NOT be able to bring your files back either"

// #640: the sentence about what is sent took the place of the warning that the
// files changed on the same line cannot be brought back. Nothing is run: each
// line is read at its prompt.
func TestPromptForASendStillSaysFilesCannotBeBroughtBack(t *testing.T) {
	for _, c := range []struct {
		line string
		warn bool
	}{
		{"shred u.txt; wget -q --post-data=x=1 URL", true},
		{"shred u.txt; curl -s -d x=1 URL", true},
		{"test -e nope && mkdir new; mv u.txt new; wget -q --post-data=x=1 URL", true},
		{"git checkout -- a.txt; wget -q --post-data=x=1 URL", true},
		{"git checkout -- a.txt; curl -s -d x=1 URL", true},
		{"curl -s @list; rm u.txt", true},
		{"curl -s -d x=1 URL; python3 -c pass", true},
		{"echo x > pipe; curl -s -d x=1 URL", true},
		{"ssh example.invalid ls", true},
		{"wget -q --post-data=x=1 URL", false},
		{"rm u.txt; wget -q --post-data=x=1 URL", false},
		{"curl -s -d x=1 URL", false},
		{"sort -o a.txt u.txt; curl -s -d x=1 URL", false},
		{"sudo rm u.txt", false},
	} {
		for _, policy := range []string{"strict", "capture"} {
			t.Run(policy+"/"+c.line, func(t *testing.T) {
				dir := t.TempDir()
				writeFile(t, filepath.Join(dir, "a.txt"), "a\n")
				writeFile(t, filepath.Join(dir, "u.txt"), "u\n")
				writeFile(t, filepath.Join(dir, "list"), "http://127.0.0.1:1/u.txt\n")
				if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
					t.Fatal(err)
				}
				for _, argv := range [][]string{{"init", "-q"}, {"add", "a.txt"}, {"-c", "user.name=p", "-c", "user.email=p@example.invalid", "commit", "-qm", "a"}} {
					git := exec.Command("git", argv...)
					git.Dir = dir
					if out, err := git.CombinedOutput(); err != nil {
						t.Fatalf("git %v: %v\n%s", argv, err, out)
					}
				}
				line := strings.ReplaceAll(c.line, "URL", "http://127.0.0.1:1/x")
				m := newFakeModel(t, runStep(line))
				env := append(m.env(), "SYNAPSE_ANALYSIS="+policy)
				r := execSynapse(t, synapseRun{args: []string{"run", "--json", "do it"}, env: env, dir: dir})
				if r.code == exitOK {
					t.Fatalf("ran without asking")
				}
				text := approvalFromJSON(t, r.stdout)
				if !strings.Contains(text, "can't recall what is sent") {
					t.Errorf("the send is not named:\n%s", text)
				}
				if got := strings.Contains(text, noFilesBack); got != c.warn {
					t.Errorf("says files cannot be brought back = %v, want %v:\n%s", got, c.warn, text)
				}
			})
		}
	}
}

// With no undo history kept, the sentence about the send does not hide that.
func TestPromptForASendSaysWhenNoUndoHistoryIsKept(t *testing.T) {
	text := buildConsent(false, "", nil, riskExtras{network: true}, false, false, t.TempDir()).text()
	if !strings.Contains(text, "Undo is not available right now either") {
		t.Errorf("does not say that undo is not available:\n%s", text)
	}
}
