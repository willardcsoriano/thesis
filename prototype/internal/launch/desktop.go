package launch

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Entry is one installed application, read from a desktop entry file
// (freedesktop.org Desktop Entry Specification). Only the keys the lookup uses
// are kept.
type Entry struct {
	// ID is the desktop-file ID: the path under applications/ with "/" turned
	// into "-", without ".desktop".
	ID          string
	Path        string
	Name        string
	GenericName string
	Keywords    []string
	NoDisplay   bool
	Terminal    bool

	// execBin is the basename of the program Exec starts. execPlain is true when
	// Exec is that program and nothing but field codes (%U, %f ...), so running
	// the bare name is the same thing as launching the entry.
	execBin   string
	execPlain bool
}

// maxEntryBytes bounds one desktop file; real ones are a few kilobytes, and
// the directories are not always ours to trust.
const maxEntryBytes = 256 << 10

// maxScanDepth bounds the walk below applications/, which follows symlinks.
const maxScanDepth = 8

// dataDirs returns the XDG data directories in precedence order.
func dataDirs() []string {
	var dirs []string
	home := os.Getenv("XDG_DATA_HOME")
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(h, ".local", "share")
		}
	}
	if home != "" {
		dirs = append(dirs, home)
	}
	sys := os.Getenv("XDG_DATA_DIRS")
	if sys == "" {
		sys = "/usr/local/share:/usr/share"
	}
	for _, d := range strings.Split(sys, ":") {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

// Index reads every usable installed application. An earlier data directory
// wins over a later one for the same ID, even when the earlier entry is
// hidden: Hidden=true is how a user removes a system entry. Entries are
// returned sorted by ID so the answers do not depend on directory order.
func Index() []Entry {
	seen := map[string]bool{}
	var out []Entry
	for _, d := range dataDirs() {
		root := filepath.Join(d, "applications")
		scan(root, "", 0, func(id, path string) {
			if seen[id] {
				return
			}
			seen[id] = true
			if e, ok := readEntry(id, path); ok {
				out = append(out, e)
			}
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// scan visits the .desktop files under dir. prefix is the ID so far.
func scan(dir, prefix string, depth int, visit func(id, path string)) {
	if depth > maxScanDepth {
		return
	}
	names, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, de := range names {
		name := de.Name()
		path := filepath.Join(dir, name)
		fi, err := os.Stat(path) // follows symlinks, as the spec's directories use them
		if err != nil {
			continue
		}
		switch {
		case fi.IsDir():
			scan(path, prefix+name+"-", depth+1, visit)
		case fi.Mode().IsRegular() && strings.HasSuffix(name, ".desktop"):
			id := prefix + strings.TrimSuffix(name, ".desktop")
			// An ID starting with "-" would reach a launcher as an option.
			if strings.HasPrefix(id, "-") {
				continue
			}
			visit(id, path)
		}
	}
}

// readEntry parses one file and reports whether it is a launchable application.
func readEntry(id, path string) (Entry, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Entry{}, false
	}
	defer f.Close()
	data, _ := io.ReadAll(io.LimitReader(f, maxEntryBytes+1))
	if len(data) > maxEntryBytes {
		return Entry{}, false
	}
	kv := desktopGroup(string(data))
	if kv["Type"] != "Application" || kv["Hidden"] == "true" || kv["Name"] == "" {
		return Entry{}, false
	}
	if try := kv["TryExec"]; try != "" && !onPath(try) {
		return Entry{}, false
	}
	e := Entry{
		ID:          id,
		Path:        path,
		Name:        kv["Name"],
		GenericName: kv["GenericName"],
		Keywords:    splitList(kv["Keywords"]),
		NoDisplay:   kv["NoDisplay"] == "true",
		Terminal:    kv["Terminal"] == "true",
	}
	e.execBin, e.execPlain = execProgram(kv["Exec"])
	return e, true
}

func onPath(prog string) bool {
	if strings.Contains(prog, "/") {
		fi, err := os.Stat(prog)
		return err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0
	}
	_, err := exec.LookPath(prog)
	return err == nil
}

// desktopGroup returns the keys of the [Desktop Entry] group, unescaped.
// Localised keys (Name[de]) are skipped: the lookup matches the default name.
func desktopGroup(text string) map[string]string {
	kv := map[string]string{}
	in := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			in = line == "[Desktop Entry]"
			continue
		}
		if !in {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if strings.ContainsAny(k, "[") {
			continue
		}
		if _, dup := kv[k]; !dup {
			kv[k] = strings.TrimSpace(v)
		}
	}
	for k, v := range kv {
		kv[k] = unescape(v, k == "Keywords")
	}
	return kv
}

// unescape applies the spec's value escapes. In a list value, an escaped
// semicolon is kept as "\;" so splitList can tell it from a separator.
func unescape(v string, list bool) string {
	if !strings.Contains(v, `\`) {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] != '\\' || i+1 == len(v) {
			b.WriteByte(v[i])
			continue
		}
		i++
		switch v[i] {
		case 's':
			b.WriteByte(' ')
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '\\':
			b.WriteByte('\\')
		case ';':
			if list {
				b.WriteString(`\;`)
			} else {
				b.WriteByte(';')
			}
		default:
			b.WriteByte('\\')
			b.WriteByte(v[i])
		}
	}
	return b.String()
}

// splitList splits a semicolon-separated list, honouring "\;".
func splitList(v string) []string {
	var out []string
	var cur strings.Builder
	for i := 0; i < len(v); i++ {
		switch {
		case v[i] == '\\' && i+1 < len(v) && v[i+1] == ';':
			cur.WriteByte(';')
			i++
		case v[i] == ';':
			if s := strings.TrimSpace(cur.String()); s != "" {
				out = append(out, s)
			}
			cur.Reset()
		default:
			cur.WriteByte(v[i])
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

// execProgram returns the basename of the program an Exec line starts and
// whether the line is only that program plus field codes.
func execProgram(exec string) (bin string, plain bool) {
	args := splitExec(exec)
	if len(args) == 0 {
		return "", false
	}
	bin = filepath.Base(args[0])
	plain = true
	for _, a := range args[1:] {
		if !isFieldCode(a) {
			plain = false
		}
	}
	return bin, plain
}

func isFieldCode(a string) bool {
	return len(a) == 2 && a[0] == '%' && strings.IndexByte("fFuUdDnNickvm", a[1]) >= 0
}

// splitExec splits an Exec value into arguments the way the spec quotes them:
// whitespace separates, a double-quoted run keeps its spaces, and a backslash
// inside quotes escapes the next character.
func splitExec(s string) []string {
	var args []string
	var cur strings.Builder
	has, quoted := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quoted && c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
		case c == '"':
			quoted = !quoted
			has = true
		case !quoted && (c == ' ' || c == '\t'):
			if has {
				args = append(args, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteByte(c)
			has = true
		}
	}
	if has {
		args = append(args, cur.String())
	}
	return args
}

// IsGUIProgram reports whether word, typed as a command on its own, is the
// program of an installed graphical application: its entry is not a terminal
// program and its Exec is just that program. Run as a step it would not exit,
// so the loop opens it instead.
func IsGUIProgram(word string) bool {
	if word == "" || strings.ContainsAny(word, "/ \t") {
		return false
	}
	for _, e := range Index() {
		if e.execBin == word && e.execPlain && !e.Terminal {
			return true
		}
	}
	return false
}
