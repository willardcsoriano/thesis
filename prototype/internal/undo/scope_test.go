package undo

import (
	"os"
	"path/filepath"
	"testing"
)

// fakeProc builds a process table with this process in session sid, whose
// leader started at start, and points procRoot at it.
func fakeProc(t *testing.T, sid, start, boot string) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, data string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A command name with spaces and a ")" of its own, as a process may have.
	write("self/stat", "4242 (syn apse) x) S 1 4242 "+sid+" 34816 0 0 0 0 0 0 0 0 0 0 20 0 1 0 999 0 0\n")
	if start != "" {
		write(sid+"/stat", sid+" (bash) S 1 "+sid+" "+sid+" 34816 0 0 0 0 0 0 0 0 0 0 20 0 1 0 "+start+" 0 0\n")
	}
	if boot != "" {
		write("sys/kernel/random/boot_id", boot+"\n")
	}
	old := procRoot
	procRoot = root
	t.Cleanup(func() { procRoot = old })
	return root
}

func TestCurrentSessionNamesTheBootTheSessionAndItsLeader(t *testing.T) {
	fakeProc(t, "777", "123456", "b00t")
	if got := CurrentSession(); got != "b00t:777:123456" {
		t.Fatalf("CurrentSession() = %q", got)
	}
}

func TestAReusedSessionNumberIsAnotherSession(t *testing.T) {
	fakeProc(t, "777", "123456", "b00t")
	first := CurrentSession()
	fakeProc(t, "777", "654321", "b00t") // the number came round again
	if second := CurrentSession(); second == first {
		t.Fatalf("a new leader with the same number is the same session: %q", second)
	}
	fakeProc(t, "777", "123456", "other-boot") // and after a reboot
	if third := CurrentSession(); third == first {
		t.Fatalf("a session from another boot is the same session: %q", third)
	}
}

func TestAnUnreadableSessionIsUnknown(t *testing.T) {
	for name, set := range map[string]func(){
		"leader gone":  func() { fakeProc(t, "777", "", "b00t") },
		"no boot id":   func() { fakeProc(t, "777", "1", "") },
		"no session":   func() { fakeProc(t, "0", "1", "b00t") },
		"no proc":      func() { procRoot = filepath.Join(t.TempDir(), "missing") },
		"not a number": func() { fakeProc(t, "x", "1", "b00t") },
	} {
		old := procRoot
		set()
		if got := CurrentSession(); got != "" {
			t.Errorf("%s: CurrentSession() = %q, want unknown", name, got)
		}
		procRoot = old
	}
}

func TestTheRealSessionIsReadable(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("no /proc on this system")
	}
	if CurrentSession() == "" {
		t.Fatal("the session of this process could not be read")
	}
	if CurrentSession() != CurrentSession() {
		t.Fatal("the session changed between two reads")
	}
}

func TestElsewhereFailsClosed(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name                 string
		entryDir, entrySess  string
		cwd, session         string
		wantFolder, wantSess bool
	}{
		{"same", dir, "s", dir, "s", false, false},
		{"through a symlink", dir, "s", link, "s", false, false},
		{"other folder", dir, "s", t.TempDir(), "s", true, false},
		{"other session", dir, "s", dir, "t", false, true},
		{"entry has no folder", "", "s", dir, "s", true, false},
		{"both folders unknown", "", "s", "", "s", true, false},
		{"cwd unknown", dir, "s", "", "s", true, false},
		{"folder gone", filepath.Join(dir, "gone"), "s", filepath.Join(dir, "gone"), "s", true, false},
		{"entry has no session", dir, "", dir, "s", false, true},
		{"session unknown now", dir, "s", dir, "", false, true},
		{"both unknown", dir, "", dir, "", false, true},
	}
	for _, c := range cases {
		f, s := Entry{Dir: c.entryDir, Session: c.entrySess}.Elsewhere(c.cwd, c.session)
		if f != c.wantFolder || s != c.wantSess {
			t.Errorf("%s: Elsewhere = folder %v, session %v; want %v, %v", c.name, f, s, c.wantFolder, c.wantSess)
		}
	}
}
