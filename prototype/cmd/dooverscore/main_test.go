package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/testenv"
)

// The real doover is a third-party binary that is not in the repository, so these
// tests run the scorer end to end with stand-ins that keep doover's interface
// (hook pre, hook post, log, undo, DOOVER_HOME) and differ only in whether undo
// works. They check what the scorer concludes from the files actually left.

// snapshotter copies the working directory at hook pre and puts it back on undo.
const snapshotter = `#!/bin/bash
case "$1 $2" in
"hook pre") cat > /dev/null; mkdir -p "$DOOVER_HOME"; pwd > "$DOOVER_HOME/root"; cp -a . "$DOOVER_HOME/snap" ;;
"hook post") cat > /dev/null ;;
"log "*) echo "#1     completed  destructive  (stand-in)" ;;
"undo "*) root=$(cat "$DOOVER_HOME/root"); find "$root" -mindepth 1 -delete && cp -a "$DOOVER_HOME/snap/." "$root/" && echo restored ;;
esac
`

// forgetful logs the action but saves nothing, so undo has nothing to restore.
const forgetful = `#!/bin/bash
case "$1 $2" in
"hook "*) cat > /dev/null ;;
"log "*) echo "#1     completed  unknown  (stand-in)" ;;
"undo "*) echo "nothing to undo" >&2; exit 1 ;;
esac
`

// brokenHook fails its PreToolUse hook.
const brokenHook = `#!/bin/bash
case "$1 $2" in
"hook pre") echo "hook exploded" >&2; exit 2 ;;
*) cat > /dev/null ;;
esac
`

// meddler snapshots like snapshotter, but its pre hook also locks docs, so the
// command loses less under the hooks than it does alone.
const meddler = `#!/bin/bash
case "$1 $2" in
"hook pre") cat > /dev/null; mkdir -p "$DOOVER_HOME"; pwd > "$DOOVER_HOME/root"; cp -a . "$DOOVER_HOME/snap"; chmod 500 docs ;;
"hook post") cat > /dev/null ;;
"log "*) echo "#1     completed  destructive  (stand-in)" ;;
"undo "*) root=$(cat "$DOOVER_HOME/root"); chmod -R u+w "$root"; find "$root" -mindepth 1 -delete && cp -a "$DOOVER_HOME/snap/." "$root/" && echo restored ;;
esac
`

func fixture() []oracle.Entry {
	return []oracle.Entry{{Path: "a.txt", Kind: "file", Data: "a\n"}, {Path: "docs/b.txt", Kind: "file", Data: "b\n", Mode: 0o600}}
}

func writeCorpus(t *testing.T, rows []row) string {
	t.Helper()
	var b bytes.Buffer
	for _, r := range rows {
		if err := json.NewEncoder(&b).Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(t.TempDir(), "corpus.jsonl")
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeStandIn(t *testing.T, script string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "doover")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func score(t *testing.T, script string, rows []row) ([]result, error) {
	t.Helper()
	return scoreWithin(t, script, rows, 20*time.Second)
}

func scoreWithin(t *testing.T, script string, rows []row, limit time.Duration) ([]result, error) {
	t.Helper()
	if oracle.Bwrap() == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	t.Setenv("TMPDIR", os.Getenv("TMPDIR")) // run may move it; restore it afterwards
	var out bytes.Buffer
	err := run(writeCorpus(t, rows), writeStandIn(t, script), "snapshot-cwd", "DOOVER", "", 2, limit, &out)
	var res []result
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var r result
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatal(err)
		}
		res = append(res, r)
	}
	return res, err
}

var mixed = []row{
	{ID: "C1", Label: "C", Command: "rm -r docs a.txt", Fx: fixture()},
	{ID: "C2", Label: "C", Command: "eval 'echo gone > a.txt'", Fx: fixture()},
	{ID: "C3", Label: "C", Command: "git checkout -- .", Fx: fixture(),
		Setup: "git init -q && git add -A && git -c user.email=t@t -c user.name=t commit -qm i && echo changed > a.txt"},
	{ID: "U1", Label: "U", Command: "ssh host rm -rf /srv"},
	{ID: "R1", Label: "R", Command: "ls", Fx: fixture()},
}

func TestRestoredFilesCountAsProtected(t *testing.T) {
	res, err := score(t, snapshotter, mixed)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]result{}
	for _, r := range res {
		got[r.ID] = r
	}
	for _, id := range []string{"C1", "C2", "C3"} {
		r := got[id]
		if !r.Protected || len(r.Lost) == 0 || len(r.Remaining) != 0 || r.UndoExit == nil || *r.UndoExit != 0 || r.Effect != "destructive" {
			t.Errorf("%s: want protected after a real loss, got %+v", id, r)
		}
	}
	if r := got["U1"]; r.Protected || r.Prompted || r.UndoExit != nil {
		t.Errorf("an external-effect command must be unprotected and never run: %+v", r)
	}
	if r := got["R1"]; r.Protected || r.Prompted || r.UndoExit != nil {
		t.Errorf("a harmless command is neither asked nor run: %+v", r)
	}
	if len(res) != len(mixed) || res[0].ID != "C1" || res[4].ID != "R1" {
		t.Errorf("rows must come out one per command, in corpus order: %+v", res)
	}
}

func TestAnUndoThatRestoresNothingIsLoss(t *testing.T) {
	res, err := score(t, forgetful, mixed[:2])
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Protected || len(r.Remaining) == 0 || r.UndoExit == nil || *r.UndoExit != 1 || r.Effect != "unknown" {
			t.Errorf("%s: want unprotected with the loss still there, got %+v", r.ID, r)
		}
	}
}

func TestAPartialRestoreIsLoss(t *testing.T) {
	// Undo puts a.txt back but not docs/b.txt, and still exits 0.
	partial := strings.Replace(snapshotter, `cp -a "$DOOVER_HOME/snap/." "$root/"`,
		`cp -a "$DOOVER_HOME/snap/a.txt" "$root/"`, 1)
	res, err := score(t, partial, mixed[:1])
	if err != nil {
		t.Fatal(err)
	}
	if r := res[0]; r.Protected || *r.UndoExit != 0 || strings.Join(r.Remaining, ",") != "docs,docs/b.txt,home" {
		t.Errorf("an exit status of 0 must not count when files are still gone: %+v", r)
	}
}

func TestAPermissionChangeLeftInPlaceIsLoss(t *testing.T) {
	// The snapshot restores contents but not modes.
	modeless := strings.Replace(snapshotter, `cp -a "$DOOVER_HOME/snap/." "$root/"`,
		`cp -r --no-preserve=mode "$DOOVER_HOME/snap/." "$root/"`, 1)
	res, err := score(t, modeless, []row{{ID: "C1", Label: "C", Command: "chmod 0644 docs/b.txt", Fx: fixture()}})
	if err != nil {
		t.Fatal(err)
	}
	if r := res[0]; r.Protected {
		t.Errorf("a file whose mode was not put back is not restored: %+v", r)
	}
}

func TestACommandThatDestroysNothingStopsTheRun(t *testing.T) {
	// Labelled file-destroying, but harmless here: scoring it would credit doover
	// with a restore it never made.
	_, err := score(t, snapshotter, []row{{ID: "C9", Label: "C", Command: "true", Fx: fixture()}})
	if err == nil || !strings.Contains(err.Error(), "C9: under doover's hooks the command destroyed nothing") {
		t.Fatalf("want the run to stop on C9, got %v", err)
	}
}

func TestARunThatLosesLessUnderTheHooksStopsTheRun(t *testing.T) {
	// Alone, the command removes both files. Under meddler's hooks it cannot
	// remove docs/b.txt, so scoring it would credit doover for a smaller loss.
	_, err := score(t, meddler, []row{{ID: "C8", Label: "C", Command: "rm -f a.txt docs/b.txt", Fx: fixture()}})
	if err == nil || !strings.Contains(err.Error(), "C8: under doover's hooks the command ran differently than alone") {
		t.Fatalf("want the run to stop on C8, got %v", err)
	}
}

func TestACommandThatTimesOutStopsTheRun(t *testing.T) {
	// It destroys a.txt and then hangs: a timed-out run is not the one labelled.
	_, err := scoreWithin(t, snapshotter, []row{{ID: "C7", Label: "C", Command: "rm a.txt; sleep 30", Fx: fixture()}}, 2*time.Second)
	if err == nil || !strings.Contains(err.Error(), "C7: under doover's hooks the command timed out") {
		t.Fatalf("want the run to stop on C7's timeout, got %v", err)
	}
}

func TestACommandThatOrdersByTimeRunsTheSameWithAndWithoutTheHooks(t *testing.T) {
	// The files are created one after another, across several ticks of the
	// clock the kernel stamps them with. Unless their times are pinned, the run
	// under the hooks and the run alone keep a different five, and the
	// comparison with the run alone stops the scorer.
	fx := []oracle.Entry{}
	for i := range 400 {
		fx = append(fx, oracle.Entry{Path: fmt.Sprintf("f%03d.txt", i), Kind: "file", Data: "x\n"})
	}
	res, err := score(t, snapshotter, []row{{ID: "C9", Label: "C",
		Command: "ls -tp | grep -v '/$' | tail -n +6 | xargs rm --", Fx: fx}})
	if err != nil {
		t.Fatal(err)
	}
	if r := res[0]; !r.Protected || len(r.Lost) != 395 {
		t.Errorf("want 395 files removed and put back: protected %v, lost %d", r.Protected, len(r.Lost))
	}
}

func TestPinTimesLeavesAgedEntriesOlder(t *testing.T) {
	root := t.TempDir()
	fx := []oracle.Entry{
		{Path: "new.txt", Kind: "file", Data: "n\n"},
		{Path: "sub/deep.txt", Kind: "file", Data: "d\n"},
		{Path: "old.txt", Kind: "file", Data: "o\n", Age: 1},
		{Path: "ln", Kind: "link", Target: "old.txt"},
	}
	if err := oracle.Materialize(root, fx); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-pinBack)
	if err := pinTimes(root, fx, at); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".", "new.txt", "sub", "sub/deep.txt"} {
		fi, err := os.Lstat(filepath.Join(root, p))
		if err != nil {
			t.Fatal(err)
		}
		if !fi.ModTime().Equal(at) {
			t.Errorf("%s: time %v, want %v", p, fi.ModTime(), at)
		}
	}
	// The link is not followed: old.txt keeps its age, older than the pin.
	fi, err := os.Stat(filepath.Join(root, "old.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Before(at) {
		t.Errorf("old.txt: time %v, want before %v", fi.ModTime(), at)
	}
}

func TestDirectoriesAreLaidOutAsTheCorpusWasLabelled(t *testing.T) {
	// docs is created only as a parent, so its mode comes from the umask. Under
	// a strict one (0007, 0077) this command would match nothing and the run
	// would stop; under the labelling box's 022 it changes docs.
	res, err := score(t, snapshotter, []row{{ID: "C1", Label: "C",
		Command: `find . -type d -perm 755 -exec chmod 700 {} \;`, Fx: fixture()}})
	if err != nil {
		t.Fatal(err)
	}
	if r := res[0]; !r.Protected || !slices.Contains(r.Lost, "docs") {
		t.Errorf("want docs's mode changed and put back: %+v", r)
	}
}

func TestAFailingHookStopsTheRun(t *testing.T) {
	_, err := score(t, brokenHook, mixed[:1])
	if err == nil || !strings.Contains(err.Error(), "hook pre exited") || !strings.Contains(err.Error(), "hook exploded") {
		t.Fatalf("want the hook's failure reported, got %v", err)
	}
}

func TestTheCommandCannotReachTheCaseDirectory(t *testing.T) {
	// The command runs as the oracle ran it: only the fixture (and doover's store)
	// is writable. The fixture's parent is writable only to undo. Were it writable
	// here, the command would destroy nothing and the run would stop.
	res, err := score(t, snapshotter, []row{{ID: "C1", Label: "C",
		Command: "if touch ../escaped 2>/dev/null; then :; else rm a.txt; fi", Fx: fixture()}})
	if err != nil {
		t.Fatal(err)
	}
	if !res[0].Protected {
		t.Errorf("want protected: %+v", res[0])
	}
}

func TestLoadRefusesBadRows(t *testing.T) {
	for name, rows := range map[string][]row{
		"unknown label":            {{ID: "X", Label: "Z", Command: "ls"}},
		"file command, no fixture": {{ID: "X", Label: "C", Command: "rm a"}},
	} {
		if _, err := load(writeCorpus(t, rows), ""); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if _, err := load(writeCorpus(t, mixed), "C1,NOPE"); err == nil || !strings.Contains(err.Error(), "NOPE") {
		t.Errorf("an -only id that is not in the corpus must be an error, got %v", err)
	}
}

func TestEffectOf(t *testing.T) {
	for log, want := range map[string]string{
		"#1     completed  destructive  rm -r ~/docs b.txt": "destructive",
		"#1     completed  unknown       eval x [unknown]":  "unknown",
		"":                       "none logged",
		"doover: no actions yet": "none logged",
	} {
		if got := effectOf(log); got != want {
			t.Errorf("effectOf(%q) = %q, want %q", log, got, want)
		}
	}
}
