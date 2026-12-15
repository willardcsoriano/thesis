package launch

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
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
	// execReal names the program the entry really starts, seen through env,
	// flatpak and snap wrappers (flatpak:org.example.App, snap:name, or the
	// program's basename), and realPlain is true when nothing but field codes
	// follows it. Two entries with the same execReal are two doors to one app.
	execReal  string
	realPlain bool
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
//
// The result is kept per set of data directories and read again when one of
// the applications directories it came from has changed (a package installed
// or removed adds or deletes a file, which changes the directory's mtime): the
// chat is long-lived, and a one-word reply asks again for every step. The slice
// must not be modified.
func Index() []Entry {
	key := strings.Join(dataDirs(), ":")
	indexMu.Lock()
	defer indexMu.Unlock()
	if c, ok := indexCache[key]; ok && c.stamp == dirStamp(c.dirs) {
		return c.entries
	}
	return loadIndexLocked(key)
}

// reloadIndex reads the index again whatever the cache says.
func reloadIndex() []Entry {
	key := strings.Join(dataDirs(), ":")
	indexMu.Lock()
	defer indexMu.Unlock()
	return loadIndexLocked(key)
}

func loadIndexLocked(key string) []Entry {
	var dirs []string
	out := readIndex(&dirs)
	indexCache[key] = cachedIndex{entries: out, dirs: dirs, stamp: dirStamp(dirs)}
	return out
}

type cachedIndex struct {
	entries []Entry
	dirs    []string // every applications directory visited, missing roots included
	stamp   string
}

var (
	indexMu    sync.Mutex
	indexCache = map[string]cachedIndex{}
)

// dirStamp is the modification times of dirs, as one comparable string.
func dirStamp(dirs []string) string {
	var b strings.Builder
	for _, d := range dirs {
		if fi, err := os.Stat(d); err == nil {
			fmt.Fprintf(&b, "%s=%d;", d, fi.ModTime().UnixNano())
		} else {
			b.WriteString(d + "=missing;")
		}
	}
	return b.String()
}

// readIndex keeps only entries the user cannot change (systemOwned), so a
// name typed in the chat means a system-wide app and not one the model wrote.
// It chooses which entry a name means; it is not what keeps an open safe,
// since the launcher resolves IDs, programs and handlers its own way. The
// person's yes before every open is (D54). An entry that is left out still
// claims its ID, so a user entry with a system app's ID hides that app.
func readIndex(dirs *[]string) []Entry {
	seen := map[string]bool{}
	var out []Entry
	for _, d := range dataDirs() {
		root := filepath.Join(d, "applications")
		*dirs = append(*dirs, root)
		scan(root, "", 0, dirs, func(id, path string) {
			if seen[id] {
				return
			}
			seen[id] = true
			if !systemOwned(path) {
				return
			}
			if e, ok := readEntry(id, path); ok {
				out = append(out, e)
			}
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// scan visits the .desktop files under dir. prefix is the ID so far.
func scan(dir, prefix string, depth int, dirs *[]string, visit func(id, path string)) {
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
		// A symlinked file is followed (alternatives and packages use them); a
		// symlinked directory is not, so a link cannot pull in a tree, or loop.
		li, err := os.Lstat(path)
		if err != nil {
			continue
		}
		fi := li
		if li.Mode()&os.ModeSymlink != 0 {
			if fi, err = os.Stat(path); err != nil || fi.IsDir() {
				continue
			}
		}
		switch {
		case fi.IsDir():
			*dirs = append(*dirs, path)
			scan(path, prefix+name+"-", depth+1, dirs, visit)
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

// systemOwned reports whether the user can change neither the entry at path
// nor what it resolves to: the file, the file a symlink names, and every
// directory above either, up to /, are all unwritable by the user. Anything
// that cannot be checked counts as writable, so an unknown fails closed.
func systemOwned(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	for _, p := range []string{abs, real} {
		for {
			if userWritable(p) {
				return false
			}
			parent := filepath.Dir(p)
			if parent == p {
				break
			}
			p = parent
		}
	}
	return true
}

// userWritable reports whether the user could change path: they own it (an
// owner can chmod it writable), or it is writable to them by mode or ACL.
// Lstat is used so a symlink's own location is judged, not its target's; the
// target is checked separately. A variable so tests, which cannot make
// root-owned folders, can say which of their folders stand for the system.
var userWritable = func(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return true
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) == os.Geteuid() {
		return true
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		// A symlink's mode means nothing; who can replace it is decided by
		// its directory, which the caller checks next.
		return false
	}
	return syscall.Access(path, accessWOK) == nil
}

// accessWOK is access(2)'s W_OK, which package syscall does not name.
const accessWOK = 0x2

// SystemFoldersForTesting makes dir, everything below it and every folder
// above it count as unwritable by the user, so a test can let a temporary
// folder stand for a system-wide install, which it cannot create. Other paths
// keep the real answer. It returns a function that undoes it. Only tests call
// it; no production path does, and no environment variable reaches it.
func SystemFoldersForTesting(dir string) (restore func()) {
	prev := userWritable
	userWritable = func(p string) bool {
		if within(p, dir) || within(dir, p) {
			return false
		}
		return prev(p)
	}
	return func() { userWritable = prev }
}

// within reports whether p is dir or below it.
func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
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
	e.execReal, e.realPlain = realProgram(kv["Exec"])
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

// realProgram names the program an Exec line really starts: through
// "env [options] [VAR=x ...] prog", "flatpak run [options] app-id" and
// "snap run name" (or /snap/bin/name), whose own name says nothing about which
// app it is. plain is true when only field codes follow it.
func realProgram(exec string) (real string, plain bool) {
	args := splitExec(exec)
	if len(args) == 0 {
		return "", false
	}
	rest := func(from int) bool {
		for _, a := range args[from:] {
			if !isFieldCode(a) {
				return false
			}
		}
		return true
	}
	// firstOperand is the index of the first argument that is not an option.
	firstOperand := func(from int) int {
		for i := from; i < len(args); i++ {
			if !strings.HasPrefix(args[i], "-") {
				return i
			}
		}
		return -1
	}
	base := filepath.Base(args[0])
	switch {
	case strings.HasPrefix(args[0], "/snap/bin/"):
		return "snap:" + base, rest(1)
	case base == "env":
		i := 1
		for i < len(args) && (strings.HasPrefix(args[i], "-") || strings.Contains(args[i], "=")) {
			i++
		}
		if i >= len(args) {
			return "env", false
		}
		inner, innerPlain := realProgram(strings.Join(quoteAll(args[i:]), " "))
		return inner, innerPlain
	case base == "flatpak" && len(args) > 2 && args[1] == "run":
		if i := firstOperand(2); i > 0 {
			return "flatpak:" + args[i], rest(i + 1)
		}
	case base == "snap" && len(args) > 2 && args[1] == "run":
		if i := firstOperand(2); i > 0 {
			return "snap:" + args[i], rest(i + 1)
		}
	}
	return base, rest(1)
}

// quoteAll quotes arguments so splitExec reads them back unchanged.
func quoteAll(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(a) + `"`
	}
	return out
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
		if e.execBin == word && e.execPlain && !e.Terminal && !e.NoDisplay {
			return true
		}
	}
	return false
}
