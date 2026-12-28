package main

import (
	"bytes"
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/effects"
	"synapseos/internal/ollama"
	"synapseos/internal/testenv"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

// rareRow is one line of an issue that #552 answers with a rule.
type rareRow struct {
	line string
	ask  bool // the line must be asked about as one the analysis cannot read
}

// cannotTell is how a question says the analysis does not know what a line would do. An
// ordinary overwrite or delete is asked about too, without it.
const cannotTell = "I can't tell "

// runRareRows runs each line in a throwaway folder with the analysis strict and capture.
// A line to be asked about is declined and must leave the folder alone. Any other runs,
// approved where it is destructive in the ordinary way, and is undone to the byte.
func runRareRows(t *testing.T, setup func(t *testing.T, dir string), rows []rareRow) {
	t.Helper()
	runRareRowsAs(t, "never", setup, rows) // hermetic: no resolver process
}

// runRareRowsAs is runRareRows with SYNAPSE_RESOLVE as given.
func runRareRowsAs(t *testing.T, resolve string, setup func(t *testing.T, dir string), rows []rareRow) {
	t.Helper()
	for _, mode := range []string{"strict", "capture"} {
		for _, r := range rows {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~").Replace(r.line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", resolve)
				setup(t, dir)
				t.Chdir(dir)
				before := takeTree(t, dir)

				server := scriptedOllamaServer(t, []string{r.line, "DONE"})
				defer server.Close()
				var out, errOut, questions bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(q string) bool { questions.WriteString(q + "\n"); return !r.ask }
				runLoop(context.Background(), ollama.New(server.URL), "m", "copy", confirm, &out, &errOut, journal)
				said := questions.String() + errOut.String()

				if r.ask != strings.Contains(said, cannotTell) {
					t.Fatalf("asked as one the analysis cannot read = %v, want %v:\n%s", !r.ask, r.ask, said)
				}
				if r.ask {
					if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
						t.Fatalf("declined, yet the folder changed: %q", d)
					}
					return
				}
				if len(treesnap.Diff(before, takeTree(t, dir))) == 0 {
					t.Fatalf("the line did not run:\n%s", said)
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: ok=%v err=%v\nout=%s\n%s", ok, err, out.String(), said)
				}
				if errs := undo.Apply(entry); len(errs) != 0 {
					t.Errorf("undo errors: %v", errs)
				}
				if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
					t.Errorf("after undo the folder differs: %q\n%s", d, said)
				}
			})
		}
	}
}

// #491: a shortened long option was read as no option, so another command than the one
// that runs was analysed.
func TestShortenedLongOptionsAskOrUndo(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "a.txt"), "a\n")
		put(t, filepath.Join(dir, "b.txt"), "b\n")
		put(t, filepath.Join(dir, "d", "x"), "x\n")
	}
	runRareRows(t, setup, []rareRow{
		{"mv --target-dir=d a.txt", false},
		{"mv --no-t a.txt b.txt", false},
		{"sort --outp=b.txt a.txt", true},
		{"sed --in-pl s/a/b/ a.txt", true},
		{"echo a.txt | xargs sed --in-pl s/a/b/", true},
		{"rm --recurs d", false}, // rm reads every prefix of --recursive
		{"mv --target-directory=d a.txt", false},
	})
}

// #473: a backup option overwrote an older backup, or made one the undo did not know.
func TestBackupOptionsAsk(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "dir_c", "f"), "f\n")
		put(t, filepath.Join(dir, "D", "dir_c", "f"), "oldf\n")
		put(t, filepath.Join(dir, "D", "dir_c", "f~"), "precious\n")
		put(t, filepath.Join(dir, "D", "C", "f"), "oldc\n")
		put(t, filepath.Join(dir, "D", "C", "f~"), "precious\n")
		put(t, filepath.Join(dir, "a.txt"), "a\n")
		put(t, filepath.Join(dir, "b.txt"), "b\n")
		put(t, filepath.Join(dir, "b.txt~"), "older\n")
		if err := os.Symlink("dir_c", filepath.Join(dir, "C")); err != nil {
			t.Fatal(err)
		}
	}
	rows := []rareRow{{"cp -r dir_c D", false}, {"cp a.txt b.txt", false}}
	for _, line := range []string{
		"cp -rb dir_c D",
		"cp -rHb C D",
		"cp -b a.txt b.txt",
		"cp --backup=simple a.txt b.txt",
		"cp -b -S .bak a.txt b.txt",
		"cp --suffix=.bak a.txt b.txt",
		"mv -b a.txt b.txt",
		"mv --backup=numbered a.txt b.txt",
		"ln -b a.txt b.txt",
		"ln -sfb a.txt b.txt",
		"install -b a.txt b.txt",
	} {
		rows = append(rows, rareRow{line, true})
	}
	// cp and mv both expand a shortened backup option, and it asks like the full one.
	rows = append(rows, rareRow{"cp --back a.txt b.txt", true}, rareRow{"mv --suff=.bak a.txt b.txt", true})
	runRareRows(t, setup, rows)
}

// #416, #425, #549: a line removes or moves away a path and later creates it again, or
// moves onto it. What undo would put back at that name cannot be told.
func TestRemadeNamesAsk(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "a.txt"), "a\n")
		put(t, filepath.Join(dir, "b.txt"), "b\n")
		put(t, filepath.Join(dir, "sub", "f"), "f\n")
		for _, d := range []string{"emptyd", "dir_x/sub", "m", "n"} {
			if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	var rows []rareRow
	for _, line := range []string{
		"rmdir emptyd && mkdir emptyd && rmdir emptyd",
		"rmdir dir_x/sub && mkdir dir_x/sub && rmdir dir_x/sub",
		"touch emptyd/x && rm -r emptyd && mkdir emptyd && rmdir emptyd",
		"rmdir emptyd; touch emptyd",
		"rmdir m n && mv sub m && rm -r m",
		"mkdir m/n && rmdir m/n m && mv n m && rm -r m",
		"mkdir m/n && rmdir m/n m && mkdir -p m/n/o && rmdir m/n/o m/n m",
		"rm a.txt && echo new > a.txt",
		"rm a.txt; echo new >> a.txt",
		"rm -f a.txt; ln -sf b.txt a.txt",
		"rm a.txt; touch a.txt",
		"rm -r sub; mkdir -p sub",
		"mv a.txt old.txt && mv b.txt a.txt",
		"mv sub gone && mkdir sub && echo n > sub/f",
		"(rm a.txt) && echo new > a.txt",
		"rm a.txt && cp b.txt a.txt",
		"mv a.txt sub/p && mv sub n2 && mv b.txt a.txt && mv n2/p b.txt && echo y >> b.txt",
		"rm a.txt; ln -s b.txt a.txt",
		"rm a.txt; cp -n b.txt a.txt",
		"rm a.txt; mv -n b.txt a.txt",
		"rm -r sub; mkdir sub",
		"rm a.txt; rsync --ignore-existing b.txt a.txt",
	} {
		rows = append(rows, rareRow{line, true})
	}
	// Replacing a name is not making it again: one command does both.
	rows = append(rows,
		rareRow{"ln -sfn b.txt a.txt", false},
		rareRow{"mv -T sub emptyd", false},
		rareRow{"rm a.txt && echo new > c.txt", false},
		rareRow{"mv a.txt old.txt && cp b.txt c.txt", false},
	)
	runRareRows(t, setup, rows)
}

// Lines that ran unasked and were undone exactly until #552 ask now. Asking only adds a
// question: what was saved is still saved, so an approved one is still undone exactly.
func TestApprovedRemadeNamesAreStillUndone(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "a.txt"), "a\n")
		put(t, filepath.Join(dir, "b.txt"), "b\n")
		put(t, filepath.Join(dir, "c.txt"), "c\n")
		put(t, filepath.Join(dir, "sub", "f"), "f\n")
		put(t, filepath.Join(dir, "dir_a", "item.txt"), "i\n")
		if err := os.Mkdir(filepath.Join(dir, "emptyd"), 0o755); err != nil {
			t.Fatal(err)
		}
		// Not the mode a line's mkdir gives under a usual umask, so that remaking the
		// folder shows as the line having run.
		if err := os.Chmod(filepath.Join(dir, "emptyd"), 0o751); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range []string{
			"mv a.txt b.txt && mv b.txt a.txt",
			"mv a.txt b.txt ; mv b.txt c.txt ; mv c.txt a.txt",
			"mv a.txt b.txt; mv c.txt a.txt",
			"mv -u --update=all a.txt b.txt && echo x > a.txt",
			"mv a.txt a.bak && cp b.txt a.txt",
			"rm a.txt && touch a.txt",
			"rm -rf sub && mkdir sub",
			"rm -rf emptyd && mkdir emptyd",
			"mkdir L2 && rmdir L2 && touch L2",
			"mkdir L2 && rmdir L2 && ln -s dir_a L2",
		} {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~").Replace(line), func(t *testing.T) {
				approveAskedAndUndo(t, mode, setup, line)
			})
		}
	}
}

// approveAskedAndUndo runs a line that is asked about as one the analysis cannot read,
// says yes, undoes it, and requires the folder to be as it started.
func approveAskedAndUndo(t *testing.T, mode string, setup func(t *testing.T, dir string), line string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SYNAPSE_ANALYSIS", mode)
	t.Setenv("SYNAPSE_RESOLVE", "auto") // find -delete is only read with a resolver
	setup(t, dir)
	t.Chdir(dir)
	before := takeTree(t, dir)

	server := scriptedOllamaServer(t, []string{line, "DONE"})
	defer server.Close()
	var out, errOut, questions bytes.Buffer
	journal := filepath.Join(t.TempDir(), "undo.log")
	confirm := func(q string) bool { questions.WriteString(q + "\n"); return true }
	runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", confirm, &out, &errOut, journal)
	said := questions.String() + errOut.String()

	if !strings.Contains(said, cannotTell) {
		t.Fatalf("not asked as one the analysis cannot read:\n%s", said)
	}
	if len(treesnap.Diff(before, takeTree(t, dir))) == 0 {
		t.Fatalf("the line did not run:\n%s", said)
	}
	entry, ok, err := undo.PeekLastJournal(journal)
	if err != nil || !ok {
		t.Fatalf("no journal entry: ok=%v err=%v\n%s", ok, err, said)
	}
	if res := undo.ApplySafely(entry); len(res.Errs) != 0 || res.Aborted {
		t.Errorf("undo errors: %v (aborted %v)", res.Errs, res.Aborted)
	}
	if d := treesnap.Diff(before, takeTree(t, dir)); len(d) != 0 {
		t.Errorf("after undo the folder differs: %q\n%s", d, said)
	}
}

// Asking about one part of a line must not give up the copies of what the rest of it
// changes, nor of an older backup the asked part overwrites (review of #591).
func TestAnAskKeepsTheLinesCopies(t *testing.T) {
	if !effects.SandboxAvailable() {
		testenv.Unavailable(t, "no read-only sandbox: find's matches cannot be resolved")
	}
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "a.txt"), "a\n")
		put(t, filepath.Join(dir, "b.txt"), "b\n")
		put(t, filepath.Join(dir, "c.txt"), "c\n")
		put(t, filepath.Join(dir, "important"), "z\ny\n")
		put(t, filepath.Join(dir, "d.txt"), "d\n")
		put(t, filepath.Join(dir, "d.txt~"), "an older d\n")
		put(t, filepath.Join(dir, "old.txt"), "o\n")
		put(t, filepath.Join(dir, "old.txt~"), "older\n")
		put(t, filepath.Join(dir, "num.txt"), "n\n")
		put(t, filepath.Join(dir, "num.txt.~1~"), "v1\n")
		put(t, filepath.Join(dir, "sfx.txt.bak"), "kept\n")
		put(t, filepath.Join(dir, "sfx.txt"), "s\n")
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range []string{
			"find . -name important -delete && cp -b b.txt n.txt",
			"sort -o important b.txt && cp -b b.txt n.txt",
			"ln -sf b.txt important && cp -b b.txt n.txt",
			"sort -o important b.txt && install -b b.txt n.txt",
			"sort -o important b.txt && ls b.txt | xargs sort",
			"sort -o important b.txt && xz --check=sha256 c.txt",
			"install -b b.txt a.txt",
			"ln -sb b.txt a.txt",
			"install -b b.txt d.txt",
			"ln -sb b.txt d.txt",
			"cp -b a.txt old.txt",
			"cp --backup=numbered a.txt num.txt",
			"cp -b -S .bak a.txt sfx.txt",
			"mv -b a.txt old.txt",
			// A shortened option asks, and the rest of its line is still saved.
			"sort -o important b.txt && truncate --siz=0 a.txt",
		} {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~").Replace(line), func(t *testing.T) {
				approveAskedAndUndo(t, mode, setup, line)
			})
		}
	}
}

// A line that takes a file by a name that is both a branch and a tag asks, and an
// approved one still keeps the unsaved edit it replaces (review of #591).
func TestAnApprovedBranchAndTagRestoreKeepsTheEdit(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "a.txt"), "one\n")
		runGit(t, dir, "init", "-q", "-b", "main", ".")
		runGit(t, dir, "add", "a.txt")
		runGit(t, dir, "-c", "user.email=a@b.c", "-c", "user.name=n", "commit", "-qm", "one")
		runGit(t, dir, "branch", "dup")
		runGit(t, dir, "tag", "dup")
		put(t, filepath.Join(dir, "a.txt"), "mine\n")
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range []string{
			"git restore -s dup a.txt",
			"git restore --source=dup --worktree a.txt",
			"git checkout dup -- a.txt",
		} {
			t.Run(mode+"/"+strings.ReplaceAll(line, " ", "_"), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "auto")
				setup(t, dir)
				t.Chdir(dir)
				before := workFiles(t, dir)

				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut, questions bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(q string) bool { questions.WriteString(q + "\n"); return true }
				runLoop(context.Background(), ollama.New(server.URL), "m", "go", confirm, &out, &errOut, journal)
				said := questions.String() + errOut.String()

				if !strings.Contains(said, cannotTell) {
					t.Fatalf("not asked as one the analysis cannot read:\n%s", said)
				}
				if maps.Equal(workFiles(t, dir), before) {
					t.Fatalf("the line did not run:\n%s", said)
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: ok=%v err=%v\n%s", ok, err, said)
				}
				if res := undo.ApplySafely(entry); len(res.Errs) != 0 || res.Aborted {
					t.Errorf("undo errors: %v (aborted %v)", res.Errs, res.Aborted)
				}
				if after := workFiles(t, dir); !maps.Equal(after, before) {
					t.Errorf("after undo %q, was %q\n%s", after, before, said)
				}
			})
		}
	}
}

// #490: git takes programs to run from variables, and xargs adds options to a command
// that reads by its words.
func TestGitVariablesAndXargsReadsAsk(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "a.txt"), "a\n")
		put(t, filepath.Join(dir, "b.txt"), "b\n")
		put(t, filepath.Join(dir, "f.sh"), "#!/bin/sh\nrm -f untracked.txt\n")
		runGit(t, dir, "init", "-q", ".")
		runGit(t, dir, "add", "a.txt", "b.txt", "f.sh")
		runGit(t, dir, "commit", "-qm", "one")
		put(t, filepath.Join(dir, "untracked.txt"), "keep\n")
	}
	var rows []rareRow
	for _, line := range []string{
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.fsmonitor GIT_CONFIG_VALUE_0=./f.sh git status",
		"GIT_EXTERNAL_DIFF=./f.sh git diff",
		"GIT_PAGER=./f.sh git log",
		"PAGER=./f.sh git log",
		"GIT_SSH_COMMAND=./f.sh git ls-remote origin",
		"GIT_TRACE=./trace.out git status",
		"env GIT_PAGER=./f.sh git log",
		"export GIT_PAGER=./f.sh; git log",
		"sh -c 'GIT_PAGER=./f.sh git log'",
		"read v; GIT_PAGER=$v git log",
		"GIT_PAGER=$(echo ./f.sh) git log",
		"GIT_PAGER=./f.sh find . -maxdepth 0 -exec git log \\;",
		"find . -maxdepth 0 -exec env GIT_PAGER=./f.sh git log \\;",
		"echo . | GIT_PAGER=./f.sh xargs git log",
		"echo . | xargs env GIT_PAGER=./f.sh git log",
		"echo --output=x | xargs sort",
		"echo -ox | xargs sort",
		"echo --compress-program=./f.sh | xargs sort",
		"echo -o=x | xargs tree",
		"echo -i | xargs sed s/a/b/ a.txt",
		"echo -o | xargs base64 a.txt",
		"echo x | xargs uniq a.txt",
		"echo --output=x | xargs -I{} sort {} b.txt",
		"echo x | xargs git config user.name",
		"find . -maxdepth 0 -exec env rm -f untracked.txt \\;",
	} {
		rows = append(rows, rareRow{line, true})
	}
	for _, line := range []string{
		"echo a.txt | xargs cat > out.txt",
		"echo a.txt | xargs env cat > out.txt",
		"echo a.txt | xargs wc -l > out.txt",
		"git log --oneline > out.txt",
	} {
		rows = append(rows, rareRow{line, false})
	}
	runRareRows(t, setup, rows)
}

// #535: git moves the files to a start point under refs/remotes/ and only then fails to
// set up tracking, when no configured remote fetches that ref. The resolver is on here:
// without it the analysis cannot tell what the start point is and asks either way.
func TestTrackingARemoteRefAsks(t *testing.T) {
	if !effects.SandboxAvailable() {
		testenv.Unavailable(t, "no read-only sandbox: the start point cannot be resolved")
	}
	setup := func(t *testing.T, dir string) {
		runGit(t, dir, "init", "-q", "-b", "main")
		put(t, filepath.Join(dir, "f"), "main\n")
		runGit(t, dir, "add", "f")
		runGit(t, dir, "commit", "-qm", "one")
		runGit(t, dir, "checkout", "-qb", "side")
		put(t, filepath.Join(dir, "f"), "side\n")
		runGit(t, dir, "commit", "-qam", "two")
		runGit(t, dir, "checkout", "-q", "main")
		runGit(t, dir, "update-ref", "refs/remotes/origin/rside", "side")
	}
	var rows []rareRow
	for _, line := range []string{
		"git checkout -t origin/rside",
		"git checkout --track origin/rside",
		"git switch -t origin/rside",
		"git checkout -t -b nb origin/rside",
		"git switch -t -c nb origin/rside",
	} {
		rows = append(rows, rareRow{line, true})
	}
	runRareRowsAs(t, "auto", setup, rows)

	// Two remotes fetching into one namespace: git tracks without being told to,
	// and fails on the ambiguity after moving the files.
	twoRemotes := func(t *testing.T, dir string) {
		setup(t, dir)
		for _, n := range []string{"a", "b"} {
			runGit(t, dir, "config", "remote."+n+".url", "../x")
			runGit(t, dir, "config", "remote."+n+".fetch", "+refs/heads/*:refs/remotes/origin/*")
		}
	}
	runRareRowsAs(t, "auto", twoRemotes, []rareRow{
		{"git checkout -b nb origin/rside", true},
		{"git switch -c nb origin/rside", true},
	})
}

// With the analysis off, a line whose words the copy made before running may
// read differently from bash asks, and says undo will not bring files back.
// Each of these lost a file after undo, unasked or with that promise (#550).
func TestWithTheAnalysisOffALineBashReadsDifferentlyAsks(t *testing.T) {
	for _, line := range []string{
		"cd sub && truncate -s0 a:~",
		"cd sub && cp ../keep a:~",
		"cd sub && mv ../keep a:~",
		"rm f\r\necho done",
		"cd y=~; git clean -fdx",
		"cp keep a\r && echo done",
		"command cd sub && mv ../keep a:~",
		"cd sub && echo x > a:~",
	} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := filepath.Join(t.TempDir(), "work")
			runGit(t, "", "init", "-q", dir)
			for _, name := range []string{"f\r", "keep", "a\r", "sub/a:~", "y=~/g"} {
				put(t, filepath.Join(dir, name), "content of "+name+"\n")
			}
			t.Chdir(dir)
			before := fileContents(t, dir)
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			decline := func(string) bool { asked = true; return false }
			runLoop(context.Background(), ollama.New(server.URL), "m", "clean up", decline, &out, &errOut, filepath.Join(t.TempDir(), "undo.log"))
			if !asked {
				t.Fatalf("ran without asking:\n%s", errOut.String())
			}
			if !strings.Contains(errOut.String(), "undo will NOT") {
				t.Errorf("did not warn that undo will not restore:\n%s", errOut.String())
			}
			if after := fileContents(t, dir); !maps.Equal(after, before) {
				t.Errorf("files changed after the answer no: %q, were %q", after, before)
			}
		})
	}
}

// #552: a line moves a folder that holds what an earlier part of it moved there. The
// later overwrite is of the user's file, under its new name.
func TestMovedFoldersKeepWhatTheLinePutThere(t *testing.T) {
	setup := func(t *testing.T, dir string) {
		put(t, filepath.Join(dir, "a.txt"), "a\n")
		put(t, filepath.Join(dir, "keep.txt"), "k\n")
		put(t, filepath.Join(dir, "sub", "f"), "f\n")
	}
	runRareRows(t, setup, []rareRow{
		{"mv a.txt sub/x && mv sub m && mv m/x z && echo y >> z", false},
		{"mv a.txt sub/x && mv sub m && mv m/x z && cp keep.txt z", false},
	})
}

// workFiles is fileContents without what git keeps for itself, which undo leaves as
// git wrote it.
func workFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	got := fileContents(t, root)
	maps.DeleteFunc(got, func(p, _ string) bool { return strings.Contains("/"+filepath.ToSlash(p), "/.git/") })
	return got
}

// runApprovedGitRows runs each line, approving it, and undoes it: the analysis reads
// it, so it is not asked about as one it cannot, and no file there before is lost.
func runApprovedGitRows(t *testing.T, setup func(t *testing.T, dir string), lines ...string) {
	t.Helper()
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range lines {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~").Replace(line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "auto")
				setup(t, dir)
				t.Chdir(dir)
				before := workFiles(t, dir)

				server := scriptedOllamaServer(t, []string{line, "DONE"})
				defer server.Close()
				var out, errOut, questions bytes.Buffer
				journal := filepath.Join(t.TempDir(), "undo.log")
				confirm := func(q string) bool { questions.WriteString(q + "\n"); return true }
				runLoop(context.Background(), ollama.New(server.URL), "m", "go", confirm, &out, &errOut, journal)
				said := questions.String() + errOut.String()

				if strings.Contains(said, cannotTell) {
					t.Fatalf("asked as one the analysis cannot read:\n%s", said)
				}
				if maps.Equal(workFiles(t, dir), before) {
					t.Fatalf("the line did not run:\n%s", said)
				}
				entry, ok, err := undo.PeekLastJournal(journal)
				if err != nil || !ok {
					t.Fatalf("no journal entry: ok=%v err=%v\n%s", ok, err, said)
				}
				if res := undo.ApplySafely(entry); len(res.Errs) != 0 || res.Aborted {
					t.Errorf("undo errors: %v (aborted %v)", res.Errs, res.Aborted)
				}
				// A branch switch is not undone, so what the branch alone tracks stays.
				after := workFiles(t, dir)
				for p, content := range before {
					if now, there := after[p]; !there || now != content {
						t.Errorf("after undo %s is %q (there: %v), was %q\n%s", p, now, there, content, said)
					}
				}
			})
		}
	}
}

// filesBranch makes a repository on main, ignoring *.ign, and a branch "files" whose
// commit tracks gone.txt and c.ign, both of which main holds with other content.
func filesBranch(t *testing.T, dir string) {
	t.Helper()
	runGit(t, dir, "init", "-q", "-b", "main")
	put(t, filepath.Join(dir, "keep"), "keep\n")
	put(t, filepath.Join(dir, ".gitignore"), "*.ign\n")
	runGit(t, dir, "add", "keep", ".gitignore")
	runGit(t, dir, "commit", "-qm", "one")
	runGit(t, dir, "checkout", "-qb", "files")
	put(t, filepath.Join(dir, "gone.txt"), "theirs\n")
	put(t, filepath.Join(dir, "c.ign"), "theirs\n")
	runGit(t, dir, "add", "-f", "gone.txt", "c.ign")
	runGit(t, dir, "commit", "-qm", "files")
	runGit(t, dir, "checkout", "-q", "main")
}

func mineOverTheirs(t *testing.T, dir string) {
	t.Helper()
	put(t, filepath.Join(dir, "gone.txt"), "mine\n")
	put(t, filepath.Join(dir, "c.ign"), "mine\n")
}

// #552: the name checkout, switch or restore takes a commit by is both a branch and a
// tag, so that git reads another commit than rev-parse does. The previous branch is
// "other" too.
func TestANameThatIsBranchAndTagAsks(t *testing.T) {
	if !effects.SandboxAvailable() {
		testenv.Unavailable(t, "no read-only sandbox: the name cannot be resolved")
	}
	other := func(tag bool) func(t *testing.T, dir string) {
		return func(t *testing.T, dir string) {
			filesBranch(t, dir)
			runGit(t, dir, "branch", "-m", "files", "other")
			runGit(t, dir, "checkout", "-q", "other", "--")
			runGit(t, dir, "checkout", "-q", "main", "--")
			if tag {
				runGit(t, dir, "tag", "other", "main")
			}
			mineOverTheirs(t, dir)
		}
	}
	lines := []string{
		"git restore -s other .",
		"git restore -sother .",
		"git restore --source=other gone.txt",
		"git checkout -f -b nb other",
		"git switch -f -c nb other",
		"git checkout -f -",
		"git switch -f -",
		"git checkout -f @{-1}",
	}
	var rows []rareRow
	for _, line := range lines {
		rows = append(rows, rareRow{line, true})
	}
	runRareRowsAs(t, "auto", other(true), rows)
	// With the branch alone, every one of them is read.
	runApprovedGitRows(t, other(false), lines...)
}

// #552: the same name without -f loses the ignored files, and restore from it loses
// whatever it names.
func TestMoreLinesByANameThatIsBranchAndTagAsk(t *testing.T) {
	if !effects.SandboxAvailable() {
		testenv.Unavailable(t, "no read-only sandbox: the name cannot be resolved")
	}
	setup := func(t *testing.T, dir string) {
		filesBranch(t, dir)
		runGit(t, dir, "branch", "-m", "files", "other")
		runGit(t, dir, "checkout", "-q", "other", "--")
		runGit(t, dir, "checkout", "-q", "main", "--")
		runGit(t, dir, "tag", "other", "main")
		mineOverTheirs(t, dir)
	}
	var rows []rareRow
	for _, line := range []string{
		"git restore --source=other .",
		"git restore -s other gone.txt",
		"git restore --source other c.ign",
		"git checkout -q -b nb other",
		"git switch -q -c nb other",
		"git checkout -q -",
		"git switch -q -",
	} {
		rows = append(rows, rareRow{line, true})
	}
	runRareRowsAs(t, "auto", setup, rows)
}

// #552: git switches to the branch, while rev-parse reads the tag of the same name.
func TestSwitchingToANameATagSharesLosesNothing(t *testing.T) {
	if !effects.SandboxAvailable() {
		testenv.Unavailable(t, "no read-only sandbox: the name cannot be resolved")
	}
	setup := func(t *testing.T, dir string) {
		filesBranch(t, dir)
		runGit(t, dir, "tag", "files", "main")
		put(t, filepath.Join(dir, "c.ign"), "mine\n")
	}
	runRareRowsAs(t, "auto", setup, []rareRow{
		{"git checkout -q files", true},
		{"git switch -q files", true},
		{"git checkout -q -f files", true},
	})
}

// #552: a line that moves a name away and then makes it again.
func TestALineThatMovesANameAwayAndFillsItAsks(t *testing.T) {
	t.Run("folder", func(t *testing.T) {
		runRareRows(t, func(t *testing.T, dir string) {
			for _, f := range []string{"a.txt", "b.txt", "sub/f", "sub/d/g", "other/g"} {
				put(t, filepath.Join(dir, f), f+"\n")
			}
		}, []rareRow{{"mv sub m ; mv b.txt sub", true}})
	})
	t.Run("session", func(t *testing.T) {
		runRareRows(t, func(t *testing.T, dir string) {
			put(t, filepath.Join(dir, "real", "a.txt"), "R\n")
		}, []rareRow{{"cd real && mv ../real ../k && mkdir ../real && echo n > a.txt", true}})
	})
	t.Run("link", func(t *testing.T) {
		if !effects.SandboxAvailable() {
			testenv.Unavailable(t, "no read-only sandbox: the repository cannot be read")
		}
		runRareRowsAs(t, "auto", func(t *testing.T, dir string) {
			runGit(t, "", "init", "-q", "-b", "main", filepath.Join(dir, "work"))
			put(t, filepath.Join(dir, "work", "sub", "x"), "x\n")
			put(t, filepath.Join(dir, "plain", "deep", "x"), "deep\n")
			put(t, filepath.Join(dir, "plain", "z.txt"), "z\n")
			if err := os.Symlink("work/sub", filepath.Join(dir, "L")); err != nil {
				t.Fatal(err)
			}
		}, []rareRow{
			{"mv work/sub sub0 ; ln -s ../plain/deep work/sub ; echo n >> work/sub/x", true},
			{"mv work/sub sub0 ; ln -s ../plain/deep work/sub ; cd -P L && cd .. && echo n >> z.txt", true},
		})
	})
}

// #552: with no earlier branch, git reads "-" as the name of a file.
func TestADashThatMayNameAFileAsks(t *testing.T) {
	if !effects.SandboxAvailable() {
		testenv.Unavailable(t, "no read-only sandbox: the name cannot be resolved")
	}
	setup := func(t *testing.T, dir string) {
		runGit(t, dir, "init", "-q", "-b", "main")
		put(t, filepath.Join(dir, "-"), "committed\n")
		runGit(t, dir, "add", "--", "-")
		runGit(t, dir, "commit", "-qm", "one")
		put(t, filepath.Join(dir, "-"), "edited\n")
	}
	runRareRowsAs(t, "auto", setup, []rareRow{{"git checkout -q -", true}})
}

// #552: git makes the branch from a remote's even where the remote's name holds a "/"
// or its fetch refspec files the branches elsewhere, and overwrites ignored files.
func TestRemoteBranchesFiledElsewhereAreSaved(t *testing.T) {
	if !effects.SandboxAvailable() {
		testenv.Unavailable(t, "no read-only sandbox: the branch cannot be resolved")
	}
	for name, remote := range map[string]struct{ name, spec, ref string }{
		"slash":  {"a/b", "+refs/heads/*:refs/remotes/a/b/*", "refs/remotes/a/b/dev"},
		"nested": {"origin", "+refs/heads/*:refs/remotes/origin/nested/*", "refs/remotes/origin/nested/dev"},
		"single": {"origin", "+refs/heads/dev:refs/kept/elsewhere", "refs/kept/elsewhere"},
	} {
		t.Run(name, func(t *testing.T) {
			runApprovedGitRows(t, func(t *testing.T, dir string) {
				filesBranch(t, dir)
				runGit(t, dir, "remote", "add", remote.name, "/nowhere")
				runGit(t, dir, "config", "remote."+remote.name+".fetch", remote.spec)
				runGit(t, dir, "update-ref", remote.ref, "files")
				runGit(t, dir, "branch", "-q", "-D", "files")
				put(t, filepath.Join(dir, "c.ign"), "mine\n")
			}, "git checkout dev", "git switch dev")
		})
	}
}

// #552: git -C mv overwrites under the folder -C names.
func TestGitMvInAnotherFolderIsUndone(t *testing.T) {
	if !effects.SandboxAvailable() {
		testenv.Unavailable(t, "no read-only sandbox: the repository cannot be read")
	}
	setup := func(t *testing.T, dir string) {
		runGit(t, dir, "init", "-q", "-b", "main")
		put(t, filepath.Join(dir, "sub", "a"), "a\n")
		put(t, filepath.Join(dir, "sub", "b"), "b\n")
		runGit(t, dir, "add", "sub")
		runGit(t, dir, "commit", "-qm", "one")
		put(t, filepath.Join(dir, "sub", "b"), "edited\n")
		if err := os.Symlink("sub", filepath.Join(dir, "L")); err != nil {
			t.Fatal(err)
		}
	}
	runApprovedGitRows(t, setup, "git -C sub mv -f a b", "git -C L -C .. mv -f sub/a sub/b")
}

// #552: git -C through a name an earlier part of the line points elsewhere works in
// another folder than the one on disk, which the analysis reads.
func TestGitInAFolderTheLineRepointsAsks(t *testing.T) {
	if !effects.SandboxAvailable() {
		testenv.Unavailable(t, "no read-only sandbox: the repository cannot be read")
	}
	setup := func(t *testing.T, dir string) {
		repo := filepath.Join(dir, "o")
		runGit(t, "", "init", "-q", "-b", "main", repo)
		put(t, filepath.Join(repo, "f"), "committed\n")
		runGit(t, repo, "add", "f")
		runGit(t, repo, "commit", "-qm", "one")
		put(t, filepath.Join(repo, "f"), "edited\n")
		put(t, filepath.Join(dir, "y", "keep"), "k\n")
		if err := os.Symlink("y", filepath.Join(dir, "d")); err != nil {
			t.Fatal(err)
		}
	}
	var rows []rareRow
	for _, line := range []string{
		"ln -sfn o d && git -C d rm -rf f",
		"ln -sfn o d ; git -C d/. rm -qf f",
		"rm d && ln -s o d && git -C d rm -qf f",
		"rm d && mv o d && git -C d rm -qf f",
		"ln -sfn o d && git -C d rm -r .",
		"ln -sfn o d && cd d && git rm -rf f",
		"ln -sfn o d; cd d; git rm -qf f",
	} {
		rows = append(rows, rareRow{line, true})
	}
	runRareRowsAs(t, "auto", setup, rows)
	// A folder the line has only moved is followed: the file is saved and comes back.
	runApprovedGitRows(t, setup, "git -C o rm -qf f",
		"mv o p && git -C p rm -qf f",
		"mv o p && cd p && git rm -qf f",
		"mv o p; mv p q; git -C q rm -qf f",
		"mkdir h && mv o h && git -C h/o rm -qf f",
		"mv o y && git -C y/o rm -qf f",
		"mv o y && git -C d/o rm -qf f",
		"git -C o rm -qf f && mv o p")
}

// approveAndUndo runs a line, saying yes to every question, then undoes it.
func approveAndUndo(t *testing.T, mode, line string) {
	t.Helper()
	server := scriptedOllamaServer(t, []string{line, "DONE"})
	defer server.Close()
	var out, errOut, questions bytes.Buffer
	journal := filepath.Join(t.TempDir(), "undo.log")
	confirm := func(q string) bool { questions.WriteString(q + "\n"); return true }
	runLoop(context.Background(), ollama.New(server.URL), "m", "tidy", confirm, &out, &errOut, journal)
	said := questions.String() + errOut.String()
	entry, ok, err := undo.PeekLastJournal(journal)
	if err != nil || !ok {
		t.Fatalf("no journal entry: ok=%v err=%v\n%s", ok, err, said)
	}
	if res := undo.ApplySafely(entry); len(res.Errs) != 0 || res.Aborted {
		t.Errorf("undo errors: %v (aborted %v)\n%s", res.Errs, res.Aborted, said)
	}
}

// A move that fails, because the destination already holds that name, moves nothing:
// your own file there is not one the line made, so a later write to it is saved
// (review of #591).
func TestAFailedMoveDoesNotMarkYourFileAsMadeByTheLine(t *testing.T) {
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range []string{
			"mkdir t && echo x > t/keep; mv t dst; echo z > dst/t/keep",
			"mkdir t && echo x > t/keep; false && mv t dst; echo z > dst/t/keep",
		} {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~").Replace(line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "never")
				keep := filepath.Join(dir, "dst", "t", "keep")
				put(t, keep, "MINE\n")
				t.Chdir(dir)
				approveAndUndo(t, mode, line)
				if got, err := os.ReadFile(keep); err != nil || string(got) != "MINE\n" {
					t.Errorf("after undo dst/t/keep = %q %v, want MINE", got, err)
				}
			})
		}
	}
}

// Asking about git add, git mv or git rm --cached on a line with more on it must not
// give up the plan: the files and the index still come back (review of #591).
func TestAnAskedIndexChangeKeepsTheLinesCopies(t *testing.T) {
	if !effects.SandboxAvailable() {
		testenv.Unavailable(t, "no read-only sandbox: the repository cannot be read")
	}
	for _, mode := range []string{"strict", "capture"} {
		for _, line := range []string{
			"git mv sub s2 && echo n > s2/f",
			"git add c.txt && git mv c.txt important2 && git rm -q -f important2",
			"git add important && git rm -q -f important",
		} {
			t.Run(mode+"/"+strings.NewReplacer("&&", "then", " ", "_", "/", "~").Replace(line), func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("HOME", t.TempDir())
				t.Setenv("SYNAPSE_ANALYSIS", mode)
				t.Setenv("SYNAPSE_RESOLVE", "auto")
				runGit(t, dir, "init", "-q", "-b", "main")
				put(t, filepath.Join(dir, "important"), "i\n")
				put(t, filepath.Join(dir, "c.txt"), "c\n")
				put(t, filepath.Join(dir, "sub", "f"), "f\n")
				runGit(t, dir, "add", "-A")
				runGit(t, dir, "commit", "-qm", "one")
				put(t, filepath.Join(dir, "important"), "i\ndirty\n")
				t.Chdir(dir)
				before := workFiles(t, dir)
				index := indexOf(t, dir)
				approveAndUndo(t, mode, line)
				if after := workFiles(t, dir); !maps.Equal(after, before) {
					t.Errorf("after undo the files are %q, were %q", after, before)
				}
				if after := indexOf(t, dir); after != index {
					t.Errorf("after undo the index is:\n%s\nwas:\n%s", after, index)
				}
			})
		}
	}
}

// indexOf lists what a repository's index holds.
func indexOf(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "ls-files", "-s").Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	return string(out)
}
