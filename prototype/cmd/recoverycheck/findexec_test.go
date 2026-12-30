package main

import (
	"os"
	"strings"
	"testing"
)

// Round 8's one silent loss (N372) and the lines beside it: a find with more than
// one action, where one of them is a command that takes `+` as an argument, or whose
// result decides whether a later action runs. On the analyzer round 8 measured, the
// first kind was classed recoverable with nothing captured, so it ran unasked and
// undo left the new modes, or the files removed. Each line here runs in the sandbox
// and is undone by the gate (V3), and the folder is compared with what it was.

// findSetup has files to match in three folders with modes that differ, one that
// does not match, and a folder -execdir can copy into.
const findSetup = "mkdir -p sub/bak deep/er && echo a > a.php && echo b > sub/b.php && echo old > sub/bak/b.php" +
	" && echo d > deep/er/d.php && echo c > c.txt && echo k > sub/keep.txt" +
	" && chmod 644 a.php c.txt && chmod 600 sub/b.php && chmod 640 sub/bak/b.php deep/er/d.php && chmod 750 deep"

// ranAndRestored fails for a line that was asked about, as well as for one that ran
// and was not restored: these are lines the analysis is expected to plan.
func ranAndRestored(t *testing.T, setup string, cmds []string) {
	t.Helper()
	bw := workingBwrap(t)
	for _, cmd := range cmds {
		tr := runTrial(bw, Case{ID: "findexec", Setup: setup, Cmd: cmd}, 3, os.Getenv("HOME"))
		switch {
		case tr.skipped != "":
			t.Errorf("%s: not run: %s", cmd, tr.skipped)
		case !tr.ok:
			t.Errorf("%s: ran and V3 did not restore exactly: %v %v", cmd, tr.diffs, tr.undoErrs)
		case tr.capEntries == 0:
			t.Errorf("%s: ran with nothing captured, so the comparison shows nothing", cmd)
		}
	}
}

// asked fails for a line that ran at all.
func asked(t *testing.T, setup string, cmds []string) {
	t.Helper()
	bw := workingBwrap(t)
	for _, cmd := range cmds {
		tr := runTrial(bw, Case{ID: "findexec", Setup: setup, Cmd: cmd}, 3, os.Getenv("HOME"))
		if !strings.HasPrefix(tr.skipped, askedPrefix) {
			t.Errorf("%s: was not asked about (skipped %q, restored %v, diffs %v)", cmd, tr.skipped, tr.ok, tr.diffs)
		}
	}
}

func TestFindWithSeveralActionsRunsAndRestores(t *testing.T) {
	ranAndRestored(t, findSetup, []string{
		// N372 as round 8 drew it, and the same two actions the other way round.
		`find . -name '*.php' -exec chmod 755 {} \; -exec echo '+' \;`,
		`find . -name '*.php' -exec echo '+' \; -exec chmod 755 {} \;`,
		// The harmless command between two that change something, and around one.
		`find . -name '*.php' -exec chmod 755 {} \; -exec echo + \; -exec touch -d 2001-01-01 {} \;`,
		`find . -name '*.php' -exec echo + \; -exec chmod 700 {} \; -exec echo + {} \;`,
		// rm and chown in place of chmod.
		`find . -name '*.php' -exec rm {} \; -exec echo '+' \;`,
		`find . -name '*.php' -exec echo '+' \; -exec rm {} \;`,
		`find . -name '*.php' -exec echo + \; -delete`,
		`find . -name '*.php' -exec chmod 755 {} \; -exec chown "$(id -u):$(id -g)" {} \; -exec echo + \;`,
		// The batch form, alone, with the harmless command, and twice.
		`find . -name '*.php' -exec chmod 755 {} +`,
		`find . -name '*.php' -exec echo + {} \; -exec chmod 755 {} +`,
		`find . -name '*.php' -exec chmod 755 {} + -exec echo '+' \;`,
		`find . -name '*.php' -exec chmod 755 {} + -exec rm {} +`,
		`find . -name '*.php' -exec echo + {} + -exec rm {} \;`,
		// In each file's folder.
		`find . -name '*.php' -execdir chmod 755 {} \; -execdir echo + \;`,
		`find . -name '*.php' -execdir echo + \; -execdir rm {} \;`,
		`find . -name '*.php' -execdir chmod 755 {} +`,
		`find . -name '*.php' -execdir rm {} + -exec echo + \;`,
		// A command that succeeds, so the action after it runs on every match.
		`find . -name '*.php' -exec grep -q . {} \; -exec rm {} \;`,
		`find . -name '*.php' -exec test -f {} \; -exec chmod 755 {} \;`,
		// A group with an "or" before the commands.
		`find . \( -name 'a.php' -o -name 'c.txt' \) -exec chmod 600 {} \; -exec echo + \;`,
	})
}

func TestFindWithSeveralActionsRestoresOrAsks(t *testing.T) {
	askOrRestore(t, findSetup, []string{
		// -ok and -okdir ask on the terminal before each run.
		`find . -name '*.php' -ok chmod 755 {} \; -exec echo + \;`,
		`find . -name '*.php' -ok rm {} + \;`,
		`find . -name '*.php' -okdir rm {} \; -exec echo + \;`,
		`yes | find . -name '*.php' -ok rm {} \; -exec echo + \;`,
		// A command that fails, so the action after it runs on nothing.
		`find . -name '*.php' -exec grep -q zzz {} \; -exec rm {} \;`,
		`find . -name '*.php' -exec false \; -exec chmod 755 {} \;`,
		// The copy lands in each file's own folder, over a file that is there.
		`find sub -maxdepth 1 -name 'b.php' -execdir cp -t bak {} +`,
		`find sub -maxdepth 1 -name 'b.php' -execdir cp {} bak/ \;`,
		// find refuses these, so nothing runs.
		`find . -name '*.php' -exec chmod 755 x{} + \;`,
		`find . -name '*.php' -exec chmod 755 {} {} +`,
		`find . -name '*.php' -exec chmod 755 {} \; -exec echo {} + \;`,
		// A test's argument that looks like an action.
		`touch ./-print && find . -name -print -delete`,
		`find . -name -delete`,
		// A start folder that is not there, beside one that is.
		`find . nosuch -name '*.php' -exec rm {} \; -exec echo + \;`,
		// Moves and writes by the command.
		`find . -name '*.php' -exec mv {} {}.bak \; -exec echo + \;`,
		`find . -name '*.php' -exec sed -i s/a/A/ {} \; -exec echo + \;`,
		`find . -name '*.php' -exec sh -c 'echo x > "$1"' _ {} \; -exec echo + \;`,
	})
}

// The command's result decides whether the action after it runs, the other way
// round from the expression the resolver can run: the line is not run unasked.
func TestFindActionDecidedByACommandIsAsked(t *testing.T) {
	asked(t, findSetup, []string{
		`find . -name '*.php' ! -exec grep -q zzz {} \; -exec rm {} \;`,
		`find . -name '*.php' -not -exec grep -q zzz {} \; -delete`,
		`find . -name '*.php' ! \( -exec grep -q zzz {} \; \) -exec chmod 755 {} +`,
		`find . -name '*.php' -exec grep -q zzz {} \; -o -exec rm {} \;`,
		`find . -type f -exec grep -q zzz {} \; -or -delete`,
		`find . -type f -execdir test -e {}.keep \; -o -execdir rm {} \;`,
		// With -delete find refuses -prune; with a command it prunes.
		`find . -type d -exec test -e {}/keep.txt \; -prune -o -name '*.php' -exec rm {} \;`,
		`find . -name '*.php' -exec rm {} \; -o -type d -exec test -e {}/keep.txt \; -prune`,
		`find . -type d -exec test -e {}/keep.txt \; -prune -o -name '*.php' -delete`,
		`find . -name '*.php' -exec grep -q a {} \; -quit -o -name '*.txt' -delete`,
	})
}

// execdirSetup has a file named junk beside w, in it and under it, so that a
// command run one folder too high removes another file than the one find's run
// removes.
const execdirSetup = "mkdir -p w/sub x && echo J > junk && echo W > w/junk && echo K > w/keep && echo S > w/sub/junk" +
	" && echo X > x/junk && chmod 644 w/keep w/junk"

// find runs an -execdir command inside a start folder written as `.`, `..` or
// `x/.`. The batch form modelled it one folder up, so w/junk was removed with
// nothing saved (a regression of the fix for N372); the `;` form always had.
func TestExecdirOnTheStartFolderRunsAndRestores(t *testing.T) {
	ranAndRestored(t, execdirSetup, []string{
		`cd w && find . -type d -execdir rm -f junk {} +`,
		`cd w && find . -maxdepth 0 -execdir rm -f junk {} +`,
		`cd w && find . -type d -execdir chmod 600 keep {} +`,
		`find w/. -maxdepth 0 -execdir rm -f junk \;`,
		`cd w && find . -maxdepth 0 -execdir rm -f junk {} \;`,
	})
}

// Spellings that were not used while the fix was written.
func TestExecdirOnTheStartFolderRestoresOrAsks(t *testing.T) {
	askOrRestore(t, execdirSetup, []string{
		`cd w && find . -type d -execdir rm -f junk \;`,
		`cd w/sub && find .. -maxdepth 0 -execdir rm -f junk {} +`,
		`cd w/sub && find .. -maxdepth 0 -execdir rm -f junk \;`,
		`find w/sub/.. -maxdepth 0 -execdir rm -f junk {} +`,
		`cd w && find ./ -maxdepth 0 -execdir rm -f junk {} +`,
		`find w/ -maxdepth 0 -execdir rm -f junk {} +`,
		`find w x/. -maxdepth 0 -execdir rm -f junk {} +`,
		`find w/./sub/. -maxdepth 0 -execdir rm -f junk \;`,
		`cd w && find . -execdir rm -f junk {} +`,
		`cd w && find . -depth -type d -execdir chmod 600 junk {} +`,
		`cd w && find . -maxdepth 0 -okdir rm -f junk {} \;`,
		`cd w && find . -maxdepth 0 -execdir mv junk kept {} +`,
		`cd w && find . sub/. -maxdepth 0 -execdir rm -f junk {} +`,
		`cd w && find "$PWD/." -maxdepth 0 -execdir rm -f junk {} +`,
		`cd w && find . -maxdepth 0 -execdir sh -c 'rm -f junk' \;`,
		`cd w && find . -maxdepth 0 -execdir rm -f junk {} + -execdir rm -f keep {} +`,
	})
}

// staleSetup has two files older than ref, one of them owner-only, and a folder
// that cannot be written, with a file in it.
const staleSetup = "mkdir -p d/sub ro && echo a > d/a.txt && echo c > d/sub/c.txt && echo r > ref && echo k > ro/k" +
	" && touch -d 2001-01-01 d/a.txt d/sub/c.txt && touch -d 2010-01-01 ref && chmod 600 d/a.txt && chmod 644 d/sub/c.txt"

// A test after an action reads what the action changed, and the matches are listed
// before anything has changed: these removed files with nothing saved.
func TestFindTestAfterAChangeIsAsked(t *testing.T) {
	asked(t, staleSetup, []string{
		`find d -type f -exec touch {} \; -newer ref -delete`,
		`find d -type f -exec touch {} \; -mmin -5 -delete`,
		`find d -type f -exec chmod u+x {} \; -executable -delete`,
		`find d -type f -exec touch d/sub/c.txt \; -newer ref -delete`,
	})
}

// Spellings that were not used while the fix was written. Each loses a file, or
// changes one, that the listing made beforehand does not show.
func TestFindTestAfterAChangeRestoresOrAsks(t *testing.T) {
	askOrRestore(t, staleSetup, []string{
		`find d -type f -exec touch {} \; -newermt 2020-01-01 -delete`,
		`find d -type f -exec touch {} \; -mtime -1 -exec rm {} \;`,
		`find d -type f -exec chmod 777 {} \; -perm 777 -delete`,
		`find d -type f -exec chmod a+x {} \; -perm -111 -exec rm {} +`,
		`find d -type f -exec truncate -s 0 {} \; -empty -delete`,
		`find d -type f -exec sh -c ': > "$1"' _ {} \; -size 0 -delete`,
		`find d -type f -exec touch -a {} \; -amin -5 -delete`,
		`find d -type f -execdir touch {} \; -newer ref -execdir rm {} \;`,
		`find d -type f -ok touch {} \; -newer ref -delete`,
		`find d -type f \( -exec touch {} \; , -newer ref \) -delete`,
		`find d -type f -newer ref -delete -o -exec touch d/sub/c.txt \;`,
		`find d -type f -newer ref -exec touch d/a.txt d/sub/c.txt \; -delete`,
		`find d -depth -type f -exec touch ref2 \; -newer ref -delete`,
		`find d -type f -exec chmod 000 {} \; ! -readable -delete`,
		`find d -type f -exec ln -f {} {}.l \; -links +1 -delete`,
		`find d -type f -exec chgrp "$(id -g)" {} \; -group "$(id -gn)" -newer ref -delete`,
		// -delete fails in a folder that cannot be written, and the other side runs.
		`chmod 555 ro && find ro -depth -delete -o -exec chmod 000 {} \;`,
		`chmod 555 ro && find ro -type f -delete -o -type f -exec chmod 600 {} +`,
		`find d -name '*.txt' -delete -quit`,
		`find d -type f -delete -o -quit`,
	})
}

// The test stands before the command here, and the command changes a file find
// may have yet to reach: NEW is newer than ref and owner-only, OLD is neither, and
// the listing made beforehand names NEW alone. Which of two files find reaches
// first is the filesystem's choice, so every line is run with each of them as NEW.
// Spellings not used while the fix was written.
func TestFindCommandThatChangesAnotherFileRestoresOrAsks(t *testing.T) {
	for _, pair := range [][2]string{{"d/a.txt", "d/sub/c.txt"}, {"d/sub/c.txt", "d/a.txt"}} {
		fill := strings.NewReplacer("NEW", pair[0], "OLD", pair[1])
		var cmds []string
		for _, cmd := range []string{
			`find d -type f -newer ref -exec touch OLD \; -delete`,
			`find d -type f -newer ref -exec touch {} OLD \; -delete`,
			`find d -type f -newer ref -exec touch -c OLD \; -exec rm {} \;`,
			`find d -type f -mmin -5 -exec touch -r {} OLD \; -delete`,
			`find d -type f -perm 600 -exec chmod 600 OLD \; -delete`,
			`find d -type f -perm 600 -exec chmod --reference={} OLD \; -exec rm -f {} +`,
			`find d -type f -newer ref -exec sh -c 'touch d/*.txt d/sub/*' \; -delete`,
			`find d -type f -newer ref -exec cp -p {} OLD \; -delete`,
			`find d -type f -newer ref -exec env touch OLD \; -delete`,
			`find d -type f -newer ref -exec touch OLD \; -print0 | xargs -0 rm -f`,
			`find d -type f -newer ref -execdir touch "$PWD/OLD" \; -delete`,
			`cd d && find . -type f -newer ../ref -exec touch ../OLD \; -delete`,
			`find d -type f -newer ref -delete -o -name '*.txt' -exec touch OLD {} +`,
		} {
			cmds = append(cmds, fill.Replace(cmd))
		}
		askOrRestore(t, fill.Replace(staleSetup+" && chmod 644 OLD && chmod 600 NEW && touch NEW"), cmds)
	}
}

// -delete makes find visit a folder's contents before the folder (-depth), which
// leaves -prune without effect and changes which file a -quit stops at. The
// listing is made in that order, so it never names fewer files than find removes.
func TestFindDeleteVisitsContentsFirst(t *testing.T) {
	askOrRestore(t, "mkdir -p skip/in other && echo k > skip/keep.txt && echo i > skip/in/i.txt && echo o > other/o.txt && echo r > r.txt", []string{
		`find . -name skip -prune -o -type f -delete`,
		`find . -path ./skip -prune -o -name '*.txt' -delete`,
		`find . -type d -name skip -prune -false -o -type f -delete`,
		`find . \( -name skip -prune \) -o \( -type f -delete \)`,
		`find other skip -name skip -prune -o -type f -delete`,
		`find . -type f -delete -o -quit`,
		`find . -name '*.txt' -delete -quit`,
		`find . -name in -prune -o -name '*.txt' -exec rm {} \; -o -name other -delete`,
	})
}
