package undo

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func put(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func body(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "<gone>"
	}
	return string(b)
}

func moveOf(t *testing.T, dir, from, to string) Move {
	t.Helper()
	m := Move{OldPath: from, NewPath: to}
	if id, ok := IDOf(filepath.Join(dir, from)); ok {
		m.ID = &id
	}
	_, err := os.Lstat(filepath.Join(dir, to))
	m.NewExisted = err == nil
	return m
}

// A pending entry lists what a command was expected to do; undo must act only
// on what it did before it was cut off (#312).
func TestSettledPendingEntry(t *testing.T) {
	t.Run("a move that never ran leaves both files", func(t *testing.T) {
		dir := t.TempDir()
		put(t, dir, "a", "A")
		put(t, dir, "b", "B")
		e := Entry{Dir: dir, Pending: true, Moves: []Move{moveOf(t, dir, "a", "b")}}
		got := e.Settled()
		if got.Restorable() {
			t.Fatalf("settled = %+v, want nothing to undo", got)
		}
	})
	t.Run("a move that ran goes back", func(t *testing.T) {
		dir := t.TempDir()
		put(t, dir, "a", "A")
		e := Entry{Dir: dir, Pending: true, Moves: []Move{moveOf(t, dir, "a", "b")}}
		if err := os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "b")); err != nil {
			t.Fatal(err)
		}
		if errs := Apply(e.Settled()); len(errs) > 0 {
			t.Fatal(errs)
		}
		if body(dir, "a") != "A" || body(dir, "b") != "<gone>" {
			t.Fatalf("a=%s b=%s", body(dir, "a"), body(dir, "b"))
		}
	})
	t.Run("a move of a file the line had yet to make is not replayed", func(t *testing.T) {
		dir := t.TempDir()
		put(t, dir, "y", "mine")
		// sleep 30; touch x; mv x y, cut off during the sleep.
		e := Entry{Dir: dir, Pending: true, Moves: []Move{moveOf(t, dir, "x", "y")}, Created: []string{"x"}}
		if got := e.Settled(); got.Restorable() {
			t.Fatalf("settled = %+v, want nothing to undo", got)
		}
	})
	t.Run("a chain cut off after its first move", func(t *testing.T) {
		dir := t.TempDir()
		put(t, dir, "a", "A")
		first := moveOf(t, dir, "a", "b")
		second := Move{OldPath: "b", NewPath: "c", ID: first.ID}
		if err := os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "b")); err != nil {
			t.Fatal(err)
		}
		e := Entry{Dir: dir, Pending: true, Moves: []Move{first, second}}
		if errs := Apply(e.Settled()); len(errs) > 0 {
			t.Fatal(errs)
		}
		if body(dir, "a") != "A" {
			t.Fatalf("a=%s b=%s", body(dir, "a"), body(dir, "b"))
		}
	})
	t.Run("a finished entry is not judged again", func(t *testing.T) {
		e := Entry{Dir: t.TempDir(), Created: []string{"nowhere"}}
		if got := e.Settled(); len(got.Created) != 1 {
			t.Fatalf("settled = %+v", got)
		}
	})
}

func TestReplaceJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "undo.log")
	at := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	mine := Entry{Timestamp: at, Command: "mine", Pending: true}
	other := Entry{Timestamp: at, Command: "other session"}
	for _, e := range []Entry{mine, other} {
		if err := AppendJournal(path, e); err != nil {
			t.Fatal(err)
		}
	}
	commands := func() string {
		lines, err := readJournal(path)
		if err != nil {
			t.Fatal(err)
		}
		var s string
		for _, l := range lines {
			if l.entry == nil {
				s += "[unreadable]"
				continue
			}
			s += "[" + l.entry.Command + "]"
		}
		return s
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("{cut off\n")
	f.Close()

	done := mine
	done.Command, done.Pending = "mine, done", false
	if err := ReplaceJournal(path, mine, &done); err != nil {
		t.Fatal(err)
	}
	if got := commands(); got != "[mine, done][other session][unreadable]" {
		t.Fatalf("after replace: %s", got)
	}
	if err := ReplaceJournal(path, done, nil); err != nil {
		t.Fatal(err)
	}
	if got := commands(); got != "[other session][unreadable]" {
		t.Fatalf("after remove: %s", got)
	}
	// Undone while the command still ran: nothing is removed or put back.
	if err := ReplaceJournal(path, mine, nil); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceJournal(path, mine, &done); !errors.Is(err, ErrJournalChanged) {
		t.Fatalf("err = %v, want ErrJournalChanged", err)
	}
	if got := commands(); got != "[other session][unreadable]" {
		t.Fatalf("after the gone entry: %s", got)
	}
}

// A git reset that may not have run is not applied: it would drop later commits.
func TestSettledPendingEntryResetsNoGitHistory(t *testing.T) {
	e := Entry{Dir: t.TempDir(), Pending: true, GitReset: "0123abc"}
	if got := e.Settled(); got.GitReset != "" || got.Restorable() {
		t.Fatalf("settled = %+v, want nothing to undo", got)
	}
}

// A name that is not UTF-8 still matches its own entry.
func TestReplaceJournalMatchesANameThatIsNotUTF8(t *testing.T) {
	journal := filepath.Join(t.TempDir(), "undo.log")
	old := Entry{Command: "rm \xff", Dir: "/d", Pending: true}
	if err := AppendJournal(journal, old); err != nil {
		t.Fatal(err)
	}
	done := Entry{Command: "rm x", Dir: "/d"}
	if err := ReplaceJournal(journal, old, &done); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := PeekLastJournal(journal); got.Pending || got.Command != "rm x" {
		t.Fatalf("journal holds %+v", got)
	}
}
