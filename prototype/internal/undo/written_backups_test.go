package undo

import (
	"os"
	"path/filepath"
	"testing"
)

// #509: KeepObserved keeps a content backup only for a file the command changed.
func TestKeepObservedDropsABackupOfAFileLeftAsItWas(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	write := func(name, body string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	backup := func(p string) ContentBackup {
		t.Helper()
		got, errs := BackupContent([]string{p})
		if len(errs) != 0 || len(got) != 1 {
			t.Fatalf("backup of %s: %v %v", p, got, errs)
		}
		return got[0]
	}

	untouched := write("untouched", "keep me\n", 0o644)
	rewritten := write("rewritten", "keep me\n", 0o644)
	emptied := write("emptied", "keep me\n", 0o644)
	chmodded := write("chmodded", "keep me\n", 0o644)
	removed := write("removed", "keep me\n", 0o644)
	write("target", "keep me\n", 0o644)
	link := filepath.Join(dir, "link")
	if err := os.Symlink("target", link); err != nil {
		t.Fatal(err)
	}
	relinked := filepath.Join(dir, "relinked")
	if err := os.Symlink("target", relinked); err != nil {
		t.Fatal(err)
	}
	write("other", "other\n", 0o644)

	e := Entry{Dir: dir}
	for _, p := range []string{untouched, rewritten, emptied, chmodded, removed, link, relinked} {
		e.ContentBackups = append(e.ContentBackups, backup(p))
	}

	// The command wrote some of them and left the others alone.
	if err := os.WriteFile(rewritten, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(emptied, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(chmodded, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(removed); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(relinked); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", relinked); err != nil {
		t.Fatal(err)
	}

	got := map[string]bool{}
	for _, cb := range e.KeepObserved().ContentBackups {
		got[filepath.Base(cb.Path)] = true
	}
	for name, want := range map[string]bool{
		"untouched": false, // never written: a later edit must survive undo
		"link":      false, // a link left as it was, to a file left as it was
		"rewritten": true,
		"emptied":   true,
		"chmodded":  true,
		"removed":   true,
		"relinked":  true,
	} {
		if got[name] != want {
			t.Errorf("backup of %s kept = %v, want %v", name, got[name], want)
		}
	}
}

// A file written through a link keeps its backup although the link is as it was.
func TestKeepObservedKeepsABackupOfALinkWrittenThrough(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("keep me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink("target", link); err != nil {
		t.Fatal(err)
	}
	got, errs := BackupContent([]string{link})
	if len(errs) != 0 || len(got) != 1 {
		t.Fatalf("backup: %v %v", got, errs)
	}
	if err := os.WriteFile(link, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if kept := (Entry{Dir: dir, ContentBackups: got}).KeepObserved().ContentBackups; len(kept) != 1 {
		t.Errorf("kept %d backups, want 1", len(kept))
	}
}

// A file a move overwrote keeps its backup even when the file now there has the
// backup's bytes: it is the moved file, not the original (#509 review).
func TestKeepObservedKeepsABackupOfAFileAMoveOverwrote(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	dst := filepath.Join(dir, "dst")
	if err := os.WriteFile(dst, []byte("same\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, errs := BackupContent([]string{dst})
	if len(errs) != 0 || len(got) != 1 {
		t.Fatalf("backup: %v %v", got, errs)
	}
	// The line moved a file with the same bytes onto dst.
	if err := os.WriteFile(dst, []byte("same\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, e := range map[string]Entry{
		"relative destination": {Dir: dir, ContentBackups: got, Moves: []Move{{OldPath: "src", NewPath: "dst"}}},
		"absolute destination": {Dir: dir, ContentBackups: got, Moves: []Move{{OldPath: filepath.Join(dir, "src"), NewPath: dst}}},
		"a move on again":      {Dir: dir, ContentBackups: got, Moves: []Move{{OldPath: "src", NewPath: "dst"}, {OldPath: "dst", NewPath: "elsewhere"}}},
	} {
		if kept := e.KeepObserved().ContentBackups; len(kept) != 1 {
			t.Errorf("%s: kept %d backups, want 1", name, len(kept))
		}
	}
	// Without a move the same file is left as it was and its backup is dropped.
	if kept := (Entry{Dir: dir, ContentBackups: got}).KeepObserved().ContentBackups; len(kept) != 0 {
		t.Errorf("no move: kept %d backups, want 0", len(kept))
	}
}
