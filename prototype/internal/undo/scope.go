package undo

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// A journal entry belongs to the folder it ran in and the session it ran in.
// Undo reverts the newest entry wherever it came from, so the newest one can
// be another folder's, or another terminal's: a request that changed nothing
// records nothing, and other synapse processes share the journal. Undo asks
// before reaching outside both (D56).

// procRoot is where the process table is read; a variable for tests.
var procRoot = "/proc"

// CurrentSession names the session this process runs in: the Unix session
// (one terminal window or tab, one SSH login, one desktop chat), told apart
// from a later session that reuses its number by the boot it belongs to and
// the start time of its leader. It returns "" when any of that cannot be read,
// and "" never matches anything, so an unknown session is always another one.
func CurrentSession() string {
	sid, ok := statField(filepath.Join(procRoot, "self", "stat"), 3)
	if !ok {
		return ""
	}
	if _, err := strconv.Atoi(sid); err != nil || sid == "0" {
		return ""
	}
	// Field 22 of stat, the leader's start time in clock ticks since boot: the
	// session number alone is a process ID and comes round again.
	start, ok := statField(filepath.Join(procRoot, sid, "stat"), 19)
	if !ok {
		return ""
	}
	boot, err := os.ReadFile(filepath.Join(procRoot, "sys", "kernel", "random", "boot_id"))
	if err != nil || len(strings.TrimSpace(string(boot))) == 0 {
		return ""
	}
	return fmt.Sprintf("%s:%s:%s", strings.TrimSpace(string(boot)), sid, start)
}

// statField returns field i of a /proc stat file, counting from the field
// after the parenthesised command name (state is 0), which may contain spaces
// and parentheses of its own.
func statField(path string, i int) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	s := string(data)
	end := strings.LastIndexByte(s, ')')
	if end < 0 {
		return "", false
	}
	f := strings.Fields(s[end+1:])
	if i >= len(f) {
		return "", false
	}
	return f[i], true
}

// Elsewhere reports whether e was recorded in a folder other than cwd, and in
// a session other than session. Each fails closed: an empty or unresolvable
// folder, or an empty session on either side (an entry from before sessions
// were recorded, or a session that could not be read), counts as another one.
func (e Entry) Elsewhere(cwd, session string) (otherFolder, otherSession bool) {
	return !sameFolder(e.Dir, cwd), e.Session == "" || session == "" || e.Session != session
}

// sameFolder compares two folders as the file system sees them, so a path
// reached through a symlink is the folder it names.
func sameFolder(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ra, err := filepath.EvalSymlinks(a)
	if err != nil {
		return false
	}
	rb, err := filepath.EvalSymlinks(b)
	if err != nil {
		return false
	}
	return filepath.Clean(ra) == filepath.Clean(rb)
}
