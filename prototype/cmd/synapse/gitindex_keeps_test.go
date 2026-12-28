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
	"synapseos/internal/undo"
)

// A git add, rm --cached or mv on a line must not cost the line its other copies,
// whether git's index can be copied or not (review of #591). Every row's line is
// asked with the warning that undo may not bring things back; what a row does not
// check is what it leaves behind without the index command being the cause.
func TestAnIndexCommandKeepsTheOtherCopies(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		for _, n := range []string{"AUTHOR", "COMMITTER"} {
			t.Setenv("GIT_"+n+"_NAME", "t")
			t.Setenv("GIT_"+n+"_EMAIL", "t@t.com")
		}
		put(t, filepath.Join(dir, "important"), "committed\n")
		put(t, filepath.Join(dir, "c.txt"), "c\n")
		put(t, filepath.Join(dir, "sub", "f"), "f\n")
		put(t, filepath.Join(dir, ".gitignore"), "p/\nmirror/\n")
		runGit(t, dir, "init", "-q")
		runGit(t, dir, "add", ".")
		runGit(t, dir, "commit", "-q", "-m", "one")
		put(t, filepath.Join(dir, "important"), "dirtied\n")
		p := filepath.Join(dir, "p")
		put(t, filepath.Join(p, "f"), "old\n")
		runGit(t, p, "init", "-q")
		runGit(t, p, "add", "f")
		put(t, filepath.Join(p, "f"), "dirtied\n")
		put(t, filepath.Join(dir, "mirror", "f"), "older copy\n")
		put(t, filepath.Join(dir, "mirror", "extra"), "extra\n")
		put(t, filepath.Join(dir, "index.txt"), "c.txt\n")
		put(t, filepath.Join(dir, "..", "bak", "extra"), "extra\n")
	}
	staged := func(t *testing.T, dir string) {
		setup(t, dir)
		put(t, filepath.Join(dir, "important"), "staged\n")
		runGit(t, dir, "add", "important")
		put(t, filepath.Join(dir, "important"), "dirtied\n")
	}
	// work is every file outside git's own folders, which the line's git rewrites.
	work := func(t *testing.T, dir string) treesnap.Snapshot {
		s := takeTree(t, dir)
		for p := range s {
			if strings.Contains("/"+p+"/", "/.git/") {
				delete(s, p)
			}
		}
		return s
	}
	entries := func(t *testing.T, dir string) string {
		cmd := exec.Command("git", "ls-files", "-s")
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	for _, r := range []struct {
		line   string
		staged bool // important holds a staged change before the line
		index  bool // the index is copied, so undo puts its entries back
		leaves bool // the line leaves a folder that undo cannot empty
		backup bool // the line copies the folder onto ../bak
	}{
		{line: "git add important && find . -name c.txt -delete", index: true},
		// A file whose name holds "index", and a copy that runs beside git's
		// write of its index, are not changed by that write (#606).
		{line: "git add important && rm $(cat index.txt)", index: true},
		{line: "git add important && cat index.txt | xargs rm", index: true},
		{line: "git add important && truncate -s 0 $(cat index.txt)", index: true},
		{line: "git add important | rsync -a --delete ./ ../bak/", backup: true, leaves: true},
		{line: "rsync -a --delete ./ ../bak/ & git add important; wait", backup: true, leaves: true},
		{line: "git -C p add f | rsync -a --delete p/ mirror/", leaves: true},
		{line: "git add -A && git commit -qm two && find . -name c.txt -delete"},
		{line: "git rm -q --cached important && find . -name c.txt -delete", index: true},
		{line: "git -C p add f && rsync -a --delete p/ mirror/", leaves: true},
		{line: "git mv important moved && echo clobber > c.txt", index: true},
		{line: "echo clobber > c.txt && mkdir out && touch out/r && cd out && git add r"},
		{line: "find . -name c.txt -delete && mkdir out && touch out/r && git -C out add r"},
		{line: "echo more >> c.txt && GIT_DIR=.git git add important"},
		{line: "find . -name c.txt -delete && ln -s . l && git -C l add important"},
		{line: "chmod 000 c.txt && mkdir out && touch out/r && git -C out add r"},
		{line: "echo clobber > c.txt && git init -q other && cd other && git add -A", leaves: true},
		{line: "git rm -q -f important && mkdir out && echo r > out/report && git -C out add report", staged: true},
		{line: "git add important && git init -q other && git -C other add -A && git rm -q -f important", staged: true, leaves: true},
		{line: "ln -s . l && echo clobber > c.txt && git -C l add important"},
		{line: "echo clobber > c.txt && mkdir out && touch out/r && git -C out rm -q --cached r"},
		{line: "echo clobber > c.txt && mkdir out && mv important out/i && git -C out mv i j"},
	} {
		for _, mode := range []string{"strict", "capture"} {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~").Replace(r.line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "auto")
				if r.staged {
					staged(t, dir)
				} else {
					setup(t, dir)
				}
				t.Chdir(dir)
				before, index := work(t, dir), entries(t, dir)
				backup := filepath.Join(dir, "..", "bak", "extra")

				server := scriptedOllamaServer(t, []string{r.line, "DONE"})
				defer server.Close()
				var out, errOut, questions bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(q string) bool { questions.WriteString(q + "\n"); return true }
				runLoop(context.Background(), ollama.New(server.URL), "m", "copy", confirm, &out, &errOut, journal)
				said := questions.String() + errOut.String()

				if !strings.Contains(said, r.line) {
					t.Fatalf("the line was not asked about:\n%s", said)
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: ok=%v err=%v\nout=%s\n%s", ok, err, out.String(), said)
				}
				errs := undo.Apply(entry)
				for _, e := range errs {
					if !r.leaves || !strings.Contains(e.Error(), "directory not empty") {
						t.Errorf("undo error: %v", e)
					}
				}
				after := work(t, dir)
				if r.leaves {
					delete(after, "other")
				}
				if d := treesnap.Diff(before, after); len(d) != 0 {
					t.Errorf("after undo the folder differs: %q\n%s", d, said)
				}
				if got := entries(t, dir); r.index && got != index {
					t.Errorf("after undo the index holds\n%sand held\n%s%s", got, index, said)
				}
				if data, err := os.ReadFile(backup); r.backup && string(data) != "extra\n" {
					t.Errorf("after undo ../bak/extra holds %q (%v)\n%s", data, err, said)
				}
				// The staged change must outlive the line, even where the index
				// keeps an entry the line added.
				if r.staged && !strings.Contains(entries(t, dir), stagedEntry(index)) {
					t.Errorf("after undo the index holds\n%sand lost %q\n%s", entries(t, dir), stagedEntry(index), said)
				}
				_ = os.Chmod(filepath.Join(dir, "c.txt"), 0o644) // so the folder can be removed
			})
		}
	}
}

// stagedEntry is important's line in what git ls-files -s listed.
func stagedEntry(entries string) string {
	for _, l := range strings.SplitAfter(entries, "\n") {
		if strings.HasSuffix(l, "\timportant\n") {
			return l
		}
	}
	return "no entry for important"
}
