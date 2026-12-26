package effects

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// backupMode is what a mv, cp, ln or install line says about backups: whether it makes
// one of each destination it replaces, how the copy is named, and with which suffix.
// GNU semantics (coreutils 9.7): -b and --backup[=CONTROL] turn backups on and the last
// CONTROL given wins; -S and --suffix set the simple suffix (~ by default); the control
// is none, numbered, existing (the default: numbered when numbered backups of the name
// are already there, else simple) or simple.
type backupMode struct {
	on      bool
	control string // none, numbered, existing or simple
	suffix  string
}

// controlNames are the CONTROL words and their synonyms. GNU reads any unambiguous
// prefix of one: --backup=num is numbered, --backup=n is an error.
var controlNames = []struct{ name, control string }{
	{"none", "none"}, {"off", "none"},
	{"numbered", "numbered"}, {"t", "numbered"},
	{"existing", "existing"}, {"nil", "existing"},
	{"simple", "simple"}, {"never", "simple"},
}

// controlOf reads a CONTROL word the way GNU does, and whether it was a valid one. An
// invalid word makes the command fail before it does anything.
func controlOf(w string) (string, bool) {
	found := ""
	for _, n := range controlNames {
		if n.name == w {
			return n.control, true
		}
		if strings.HasPrefix(n.name, w) {
			if found != "" && found != n.control {
				return "", false
			}
			found = n.control
		}
	}
	return found, found != ""
}

// Short options that take a value: the rest of the cluster, or the next word. Only S
// matters here; the others are skipped so that their value is not read as options.
const backupShortValue = "tSmgo"

// backupModeOf reads the backup options of the line. It asks (reports false after
// recording why) when a backup option is spelled in a way it cannot read, or when the
// environment can change what a backup is named: VERSION_CONTROL and
// SIMPLE_BACKUP_SUFFIX set for the line, anywhere in its text or in the process, are
// not modelled.
func (st *state) backupModeOf(c *call) (backupMode, bool) {
	m := backupMode{control: "", suffix: "~"}
	explicitControl, explicitSuffix := false, false
	for i := 0; i < len(c.args); i++ {
		a := c.args[i]
		switch {
		case a == "--":
			i = len(c.args)
		case strings.HasPrefix(a, "--"):
			name, val, has := strings.Cut(a[2:], "=")
			switch {
			case name == "backup":
				m.on = true
				if has && val != "" {
					ctl, ok := controlOf(val)
					if !ok {
						// An invalid control stops the command before it changes anything.
						return backupMode{}, true
					}
					m.control, explicitControl = ctl, true
				}
			case name == "suffix":
				if has {
					m.suffix, explicitSuffix = val, true
				} else if i+1 < len(c.args) {
					i++
					m.suffix, explicitSuffix = c.args[i], true
				}
			case name == "target-directory" || name == "mode" || name == "owner" || name == "group":
				if !has {
					i++
				}
			case name != "" && name != "backup" && name != "suffix" &&
				(strings.HasPrefix("backup", name) || strings.HasPrefix("suffix", name)):
				// An abbreviation the command's own table did not expand (mv, #491).
				st.unresolved(c, c.name+" "+a+" abbreviates a backup option, which is not read here")
				return backupMode{}, false
			}
		case len(a) > 1 && a[0] == '-':
			cl := a[1:]
			for j := 0; j < len(cl); j++ {
				if cl[j] == 'b' {
					m.on = true
				}
				if strings.IndexByte(backupShortValue, cl[j]) >= 0 {
					rest := cl[j+1:]
					switch {
					case cl[j] == 'S' && rest != "":
						m.suffix, explicitSuffix = rest, true
					case cl[j] == 'S' && i+1 < len(c.args):
						i++
						m.suffix, explicitSuffix = c.args[i], true
					case rest == "":
						i++
					}
					break
				}
			}
		}
	}
	if !m.on {
		return m, true
	}
	if m.control == "" {
		m.control = "existing"
	}
	for _, v := range []struct {
		name string
		used bool
	}{{"VERSION_CONTROL", !explicitControl}, {"SIMPLE_BACKUP_SUFFIX", !explicitSuffix}} {
		if v.used && (os.Getenv(v.name) != "" || strings.Contains(st.src, v.name)) {
			st.unresolved(c, v.name+" can change how a backup is named, which is not modelled")
			return backupMode{}, false
		}
	}
	return m, true
}

var numberedBackup = regexp.MustCompile(`\.~[0-9]+~$`)

// namesIn lists the names in a folder as the line has left them so far: those on disk
// that an earlier part did not certainly remove, and those it created.
func (st *state) namesIn(dir string) []string {
	var names []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !st.virt.removedUnder(filepath.Join(dir, e.Name())) {
			names = append(names, e.Name())
		}
	}
	for p := range st.virt.created {
		if filepath.Dir(p) == dir {
			names = append(names, filepath.Base(p))
		}
	}
	return names
}

// backupPathOf is where the copy of dest goes when a command replaces it, and whether
// it makes one. Numbered names count the backups an earlier part of the line made.
func (st *state) backupPathOf(m backupMode, dest string) (string, bool) {
	if !m.on {
		return "", false
	}
	names := st.namesIn(filepath.Dir(dest))
	numbered := func() string {
		max := 0
		for _, n := range names {
			var k int
			if _, err := fmt.Sscanf(n, filepath.Base(dest)+".~%d~", &k); err == nil && k > max {
				max = k
			}
		}
		return fmt.Sprintf("%s.~%d~", dest, max+1)
	}
	switch m.control {
	case "none":
		return "", false
	case "numbered":
		return numbered(), true
	case "simple":
		return dest + m.suffix, true
	}
	// "existing": numbered if numbered backups are already there.
	for _, n := range names {
		if strings.HasPrefix(n, filepath.Base(dest)+".~") {
			return numbered(), true
		}
	}
	return dest + m.suffix, true
}

// backUp records the backup a command makes of dest, which it is about to replace: the
// older copy at that name, if there is one, is overwritten, and the new one is created.
func (st *state) backUp(c *call, m backupMode, dest string) {
	if bp, ok := st.backupPathOf(m, dest); ok {
		st.createOrOverwrite(c, bp)
	}
}
