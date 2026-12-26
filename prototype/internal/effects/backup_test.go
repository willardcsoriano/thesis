package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func backupFixtureDir(t *testing.T) string {
	t.Helper()
	wd := fixture(t)
	write := func(p, body string) {
		full := filepath.Join(wd, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("D/f", "old\n")
	write("D/f~", "precious\n")
	write("D/g", "old\n")
	write("D/g.~1~", "n1\n")
	write("D/g.~2~", "n2\n")
	write("dir_c/f", "new\n")
	return wd
}

// A backup option is read the way GNU reads it (#473): the backup of what a command
// replaces is recorded, so the older backup it overwrites is saved, and the one it
// creates is removed on undo.
func TestBackupOptionsRecordTheBackupTheyMake(t *testing.T) {
	wd := backupFixtureDir(t)
	for _, c := range []struct {
		line string
		want string // a backup path that must be among the effects, "" for none
	}{
		{"cp -b a.txt D/f", "D/f~"},
		{"cp --backup a.txt D/f", "D/f~"},
		{"cp --backup=simple a.txt D/f", "D/f~"},
		{"cp --backup=never a.txt D/f", "D/f~"},
		{"cp --backup=numbered a.txt D/f", "D/f.~1~"},
		{"cp --backup=t a.txt D/f", "D/f.~1~"},
		{"cp --backup=num a.txt D/f", "D/f.~1~"},
		{"cp --backup=numbered a.txt D/g", "D/g.~3~"},
		{"cp -b a.txt D/g", "D/g.~3~"}, // existing: numbered ones are there
		{"cp -b a.txt D/f", "D/f~"},    // existing: none are, so simple
		{"cp -S .bak -b a.txt D/f", "D/f.bak"},
		{"cp -bS .bak a.txt D/f", "D/f.bak"},
		{"cp -bS.bak a.txt D/f", "D/f.bak"},
		{"cp --suffix=.bak -b a.txt D/f", "D/f.bak"},
		{"cp --suffix .bak -b a.txt D/f", "D/f.bak"},
		{"cp -b -S .bak a.txt D/f", "D/f.bak"},
		{"cp -bt D a.txt", "D/a.txt~"}, // a letter after b ends the cluster; no file to replace
		{"mv -b a.txt D/f", "D/f~"},
		{"mv --backup=numbered a.txt D/g", "D/g.~3~"},
		{"install -b a.txt D/f", "D/f~"},
		{"ln -sfb a.txt D/f", "D/f~"},
		{"ln -sb a.txt D/f", "D/f~"},
	} {
		a := analyze(t, wd, c.line, false)
		got := strings.Join(rel(wd, a), "\n")
		if strings.HasSuffix(c.want, "a.txt~") {
			// the destination does not exist: nothing is replaced, so nothing is backed up
			if strings.Contains(got, "a.txt~") {
				t.Errorf("%s: made a backup of a file that was not there:\n%s", c.line, got)
			}
			continue
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: no effect on %s:\n%s", c.line, c.want, got)
		}
	}
}

// With no backup option, with the control none, or with -n (which replaces nothing), a
// copy records no backup; an invalid control stops the command before it makes one (the
// analysis still lists the write to the destination, which over-approximates safely).
func TestNoBackupWhenNoneIsMade(t *testing.T) {
	wd := backupFixtureDir(t)
	for _, line := range []string{
		"cp a.txt D/f",
		"cp -b --backup=none a.txt D/f",
		"cp --backup=off a.txt D/f",
		"cp -nb a.txt D/f",
		"cp -n -b a.txt D/f",
		"cp --backup=bogus a.txt D/f",
		"cp --backup=n a.txt D/f", // ambiguous (none, numbered, nil): GNU rejects it
	} {
		a := analyze(t, wd, line, false)
		for _, e := range rel(wd, a) {
			if strings.Contains(e, "D/f~") || strings.Contains(e, "D/f.~") || strings.Contains(e, "D/f.bak") {
				t.Errorf("%s: recorded a backup: %s", line, e)
			}
		}
	}
}

// Two copies in one line number their backups from what the first one made, so the
// second does not pick a name the first already took.
func TestNumberedBackupsCountWhatTheLineAlreadyMade(t *testing.T) {
	wd := backupFixtureDir(t)
	got := strings.Join(rel(wd, analyze(t, wd, "cp --backup=numbered a.txt D/f && cp --backup=numbered b.txt D/f", false)), "\n")
	for _, want := range []string{"D/f.~1~", "D/f.~2~"} {
		if !strings.Contains(got, want) {
			t.Errorf("two numbered backups of one file: no effect on %s:\n%s", want, got)
		}
	}
}

// A backup spelling that cannot be read asks instead of guessing: a name the
// environment can change, and an abbreviation of a backup option that the command's own
// table did not expand.
func TestBackupSpellingsThatCannotBeReadAsk(t *testing.T) {
	wd := backupFixtureDir(t)
	t.Setenv("VERSION_CONTROL", "")
	t.Setenv("SIMPLE_BACKUP_SUFFIX", "")
	for _, line := range []string{
		"VERSION_CONTROL=numbered cp -b a.txt D/f",
		"export SIMPLE_BACKUP_SUFFIX=.bak; cp -b a.txt D/f",
		"mv --back a.txt D/f",
		"mv --suf=.bak -b a.txt D/f",
	} {
		a := analyze(t, wd, line, false)
		if a.Verdict().Class != Unrecoverable {
			t.Errorf("%s: %v, want a question", line, a.Verdict().Class)
		}
	}
	// The same names do nothing when a backup option does not read them.
	if a := analyze(t, wd, "VERSION_CONTROL=numbered cp --backup=simple a.txt D/f", false); a.Verdict().Class == Unrecoverable &&
		strings.Contains(strings.Join(a.Verdict().Reasons, " "), "VERSION_CONTROL") {
		t.Errorf("an explicit control was still doubted: %v", a.Verdict().Reasons)
	}
	if a := analyze(t, wd, "VERSION_CONTROL=numbered cp a.txt D/f", false); strings.Contains(strings.Join(a.Verdict().Reasons, " "), "VERSION_CONTROL") {
		t.Errorf("a copy with no backup asked about VERSION_CONTROL: %v", a.Verdict().Reasons)
	}
	t.Setenv("VERSION_CONTROL", "numbered")
	if a := analyze(t, wd, "cp -b a.txt D/f", false); a.Verdict().Class != Unrecoverable {
		t.Errorf("VERSION_CONTROL in the environment did not ask: %v", a.Verdict().Class)
	}
}

// A numbered backup name inside a tree copied with backups asks: which number a file's
// own backup gets depends on the order cp reads the folder in.
func TestNumberedNameInACopiedTreeAsks(t *testing.T) {
	wd := backupFixtureDir(t)
	os.MkdirAll(filepath.Join(wd, "T/sub"), 0o755)
	os.WriteFile(filepath.Join(wd, "T/h"), []byte("h\n"), 0o644)
	os.WriteFile(filepath.Join(wd, "T/h.~1~"), []byte("h1\n"), 0o644)
	if a := analyze(t, wd, "cp -rb T D", false); a.Verdict().Class != Unrecoverable {
		t.Errorf("a numbered name in the tree did not ask: %v", a.Verdict().Class)
	}
	if a := analyze(t, wd, "cp -r T D", false); strings.Contains(strings.Join(a.Verdict().Reasons, " "), "numbered backup") {
		t.Errorf("a copy with no backup asked about numbered names: %v", a.Verdict().Reasons)
	}
}
