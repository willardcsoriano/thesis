package precapture

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"synapseos/internal/undo"
)

// With the analysis off, what a line changes was read from its text by patterns,
// and every spelling the patterns misread became an issue of its own (#594 to
// #611). Known turns that around: the off mode keeps the short list of shapes
// below, where it is shown to save every file the line overwrites, and any other
// line is one it cannot vouch for. It reads the line with the shell's own parser,
// not another text scan, and answers false whenever it is not sure.
//
// A line is known when all of these hold:
//   - it is made of commands, joined by &&, ||, |, ; or &, in plain words, and
//     of if, for and while around them, with no function, comment or arithmetic;
//   - every command is on the read-only list, creates something new, appends,
//     removes (left to the removal checks of Covered), or is one of the writers
//     below in a fixed shape, with every file named by a plain word;
//   - a line that moves holds no other writer, since a later command could name
//     a file by where the move put it, and one that changes folder holds none;
//   - a move is not inside a loop, which runs it again as that later command;
//   - a move stays on one filesystem, the only kind undo can move back;
//   - every file a writer overwrites is one the copy made before the line is
//     seen to hold (the check that no pattern misread the line).
//
// The writers are sed -i, truncate, tee, a redirect that truncates, dd, cp, mv
// and ln; their fixed shapes are in write below.

// A name is plain when nothing in it can be read differently by a pattern, the
// shell or a file system: letters, digits and a few separators, no leading -.
var plainName = regexp.MustCompile(`^[A-Za-z0-9_./+@%:,=][A-Za-z0-9_./+@%:,=-]*$`)

// sedScript is a script of one command: an optional address, then d, p, q, = or
// a substitution with no escape, separator, & or flag that runs or writes.
var sedScript = regexp.MustCompile(`^(?:(?:[0-9]+|\$|/[^/\\;|&$` + "`" + `"'\n]*/)(?:,(?:[0-9]+|\$|/[^/\\;|&$` + "`" + `"'\n]*/))?)?!?(?:[dpq=]|s/[^/\\;\n]*/[^/\\;&\n]*/[gpiI0-9]*)$`)

var (
	sedInPlace = regexp.MustCompile(`^-[nEr]*i$`)
	sedReading = regexp.MustCompile(`^-[nErusz]+$`)
	truncSize  = regexp.MustCompile(`^[-+<>/%]?[0-9]+[KMGTkmgt]?$`)
	cpFlags    = regexp.MustCompile(`^-[fpnvu]+$`)
	mvFlags    = regexp.MustCompile(`^-[fnv]+$`)
	lnFlags    = regexp.MustCompile(`^-[sfnv]+$`)
	fdWord     = regexp.MustCompile(`^[0-9]+$`)
	ddWord     = regexp.MustCompile(`^(if|of|bs|count|skip|seek|status|conv)=([A-Za-z0-9_./+@%:,=-]*)$`)
)

// readOnly are commands that write no file by anything but a redirect, which
// is read separately. The ones that can are read in their own case: sort -o,
// find -delete, sed -i, git and the writers.
var readOnly = map[string]bool{
	"ls": true, "cat": true, "echo": true, "printf": true, "pwd": true, "head": true,
	"tail": true, "wc": true, "grep": true, "egrep": true, "fgrep": true, "cut": true,
	"cmp": true, "diff": true, "stat": true, "du": true, "df": true, "which": true,
	"date": true, "whoami": true, "id": true, "uname": true, "basename": true,
	"dirname": true, "realpath": true, "readlink": true, "sha256sum": true,
	"sha1sum": true, "md5sum": true, "nl": true, "tac": true, "rev": true,
	"column": true, "seq": true, "hostname": true, "tr": true, "true": true,
	"false": true, "test": true, "expr": true, "sleep": true,
}

// gitReading are the git commands that change nothing in the working folder.
var gitReading = map[string]bool{
	"status": true, "log": true, "diff": true, "show": true, "ls-files": true,
	"rev-parse": true, "blame": true,
}

// shape is what reading one line found.
type shape struct {
	wd       string
	unknown  bool
	writers  int
	deleters int
	cd       bool
	movers   int
	loops    int      // the for and while loops around the command being read
	moved    []string // the two names each mv was given, as written
	climbed  bool     // a name holds a ".."
	expected []string // files a writer overwrites, as the line is now
}

// Known reports whether cmd is a plain shape the off mode is shown to save
// completely, so that undo gives every file back. It is false for anything it
// cannot read, which includes a command not on its lists.
func Known(cmd, wd string) bool {
	_, ok := read(cmd, wd)
	return ok
}

// PlainMove returns the two names, as full paths, that the one mv of a Known
// line is given, so that what it moves can be followed wherever it goes.
func PlainMove(cmd, wd string) (src, dst string, ok bool) {
	s, ok := read(cmd, wd)
	if !ok || len(s.moved) != 2 {
		return "", "", false
	}
	return s.abs(s.moved[0]), s.abs(s.moved[1]), true
}

// read is Known, with what it read of the line.
func read(cmd, wd string) (*shape, bool) {
	if wd == "" || strings.ContainsRune(cmd, '\r') {
		return nil, false
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil {
		return nil, false
	}
	s := &shape{wd: wd}
	// Walk calls back with nil after the last child of each node it was told to
	// enter, which is how the loops around a command are counted.
	var entered []syntax.Node
	syntax.Walk(f, func(n syntax.Node) bool {
		if n == nil {
			if isLoop(entered[len(entered)-1]) {
				s.loops--
			}
			entered = entered[:len(entered)-1]
			return false
		}
		if s.unknown {
			return false
		}
		switch n := n.(type) {
		case *syntax.File, *syntax.Word, *syntax.Lit, *syntax.SglQuoted, *syntax.DblQuoted, *syntax.CmdSubst,
			*syntax.IfClause, *syntax.WhileClause, *syntax.Block, *syntax.Subshell, *syntax.WordIter, *syntax.ProcSubst:
		case *syntax.ForClause:
			_, plain := n.Loop.(*syntax.WordIter)
			s.unknown = !plain
		case *syntax.Stmt:
			s.unknown = n.Coprocess
		case *syntax.BinaryCmd:
			switch n.Op {
			case syntax.AndStmt, syntax.OrStmt, syntax.Pipe:
			default:
				s.unknown = true
			}
		case *syntax.ParamExp:
			// $x and ${x} only: the others assign, slice, replace or run a word.
			s.unknown = n.Exp != nil || n.Index != nil || n.Slice != nil || n.Repl != nil ||
				n.Excl || n.Length || n.Width || n.IsSet
		case *syntax.Assign:
			s.unknown = n.Array != nil || n.Index != nil || n.Append
		case *syntax.CallExpr:
			s.call(n)
		case *syntax.Redirect:
			s.redirect(n)
		default:
			s.unknown = true
		}
		if s.unknown {
			return false
		}
		entered = append(entered, n)
		if isLoop(n) {
			s.loops++
		}
		return true
	})
	// strays looks a ".." up in the starting folder as it is now, which a cd
	// leaves, and which a move or link can change before a later removal.
	if s.unknown || s.movers > 0 && s.writers > 1 || s.cd && s.writers > 0 ||
		s.climbed && (s.cd || s.movers > 0 && s.deleters > 0) {
		return nil, false
	}
	if len(s.expected) == 0 {
		return s, true
	}
	// Each file a writer overwrites has to be one the copy made before the line
	// is seen to hold; one it leaves out is a misreading, not a file to trust.
	targets, _, _ := backupTargets(cmd, wd, true)
	for _, e := range s.expected {
		if !slices.ContainsFunc(targets, func(t string) bool { return sameFile(t, e) }) {
			return nil, false
		}
	}
	return s, true
}

// isLoop is true for for, while and until, which run their commands again.
func isLoop(n syntax.Node) bool {
	switch n.(type) {
	case *syntax.ForClause, *syntax.WhileClause:
		return true
	}
	return false
}

// moves counts one more command that moves or links, and reports whether it
// can be read as one. Inside a loop it cannot: the next pass runs it again
// over what this pass left, as `for i in 1 2; do mv a sub; touch a; done` moves
// the new a over the file its first pass moved (#631).
func (s *shape) moves() bool {
	s.movers++
	if s.loops > 0 {
		s.unknown = true
	}
	return !s.unknown
}

func sameFile(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	fa, errA := os.Lstat(a)
	fb, errB := os.Lstat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

// strays reports a name whose ".." may not lead where joining the text puts it.
// Joining cancels ".." against the part before it, but where that part is a
// symlink the system follows it first and climbs from its target, as in
// "mv a link/../x". So each folder a ".." climbs out of has to be reached with
// no symlink on the way, as cd's has to (cleanplan.go). One that cannot be
// looked up is not sure either.
func (s *shape) strays(name string) bool {
	if !filepath.IsAbs(name) {
		name = s.wd + "/" + name
	}
	parts := strings.Split(name, "/")
	for i, part := range parts {
		if part != ".." {
			continue
		}
		s.climbed = true
		from := "/" + strings.TrimPrefix(strings.Join(parts[:i], "/"), "/")
		real, err := filepath.EvalSymlinks(from)
		if err != nil || real != filepath.Clean(from) {
			return true
		}
	}
	return false
}

func (s *shape) abs(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(s.wd, p)
}

// abbreviates is true when v is the long option full, or a shortening of it
// that a command may accept (--output=x, --outpu, --o).
func abbreviates(v, full string) bool {
	if i := strings.IndexByte(v, '='); i >= 0 {
		v = v[:i]
	}
	return len(v) >= 3 && strings.HasPrefix(full, v)
}

// operand is a word that is one plain file name.
func operand(w *syntax.Word) (string, bool) {
	v, glob, ok := plainWord(w)
	if !ok || glob || !plainName.MatchString(v) {
		return "", false
	}
	return v, true
}

// overwrites notes the file a writer would overwrite. One that is not there
// is created, which loses nothing; a folder, a link or a device is not a file
// the copy is shown to hold.
func (s *shape) overwrites(path string) {
	switch path {
	case "/dev/null", "/dev/stdout", "/dev/stderr", "/dev/tty":
		return
	}
	if s.strays(path) {
		s.unknown = true
		return
	}
	abs := s.abs(path)
	fi, err := os.Lstat(abs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil || !fi.Mode().IsRegular():
		s.unknown = true
	default:
		s.expected = append(s.expected, abs)
	}
}

func (s *shape) redirect(r *syntax.Redirect) {
	switch r.Op {
	case syntax.RdrIn, syntax.DplIn, syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc,
		syntax.AppOut, syntax.AppAll, syntax.AppClob:
	case syntax.DplOut:
		if r.Word == nil {
			s.unknown = true
			return
		}
		if l := r.Word.Lit(); l == "-" || fdWord.MatchString(l) {
			return // a file descriptor, not a file
		}
		fallthrough // >&word writes a file named word
	case syntax.RdrOut, syntax.ClbOut, syntax.RdrAll, syntax.RdrInOut:
		if r.Word != nil && len(r.Word.Parts) == 1 {
			if _, ok := r.Word.Parts[0].(*syntax.ProcSubst); ok {
				return // into a command, which is read as one
			}
		}
		path, ok := operand(r.Word)
		if !ok {
			s.unknown = true
			return
		}
		if s.writes(path) {
			s.overwrites(path)
		}
	default:
		s.unknown = true
	}
}

// writes counts one more writer, unless the file is one nothing is lost in.
func (s *shape) writes(path string) bool {
	switch path {
	case "/dev/null", "/dev/stdout", "/dev/stderr", "/dev/tty":
		return false
	}
	s.writers++
	return true
}

// words reads every word of a call as plain, or reports that one is not.
func words(args []*syntax.Word) (vals []string, ok bool) {
	for _, w := range args {
		v, glob, plain := plainWord(w)
		if !plain || glob {
			return nil, false
		}
		vals = append(vals, v)
	}
	return vals, true
}

func (s *shape) call(c *syntax.CallExpr) {
	if len(c.Args) == 0 {
		return // a bare assignment
	}
	if len(c.Assigns) > 0 {
		s.unknown = true
		return
	}
	name := c.Args[0].Lit()
	args := c.Args[1:]
	for name == "command" || name == "builtin" {
		// command and builtin run the next word as itself.
		for len(args) > 0 && (args[0].Lit() == "--" || name == "command" && args[0].Lit() == "-p") {
			args = args[1:]
		}
		if len(args) == 0 {
			return
		}
		name, args = args[0].Lit(), args[1:]
	}
	switch name {
	case "":
		s.unknown = true
	case "cd", "pushd", "popd":
		s.cd = true
	case "mkdir", "touch", "chmod", "chown":
	case "rm", "rmdir":
		s.deleters++
		// The removal checks of Covered do not act on a ".." (they note it, and
		// only a git clean or an astray line reads the note).
		for _, w := range args {
			if v, _, ok := plainWord(w); ok && s.strays(v) {
				s.unknown = true
			}
		}
	case "unlink":
		s.unknown = true // nothing here shows a copy of its target is made
	case "sed":
		s.sed(args)
	case "truncate":
		s.truncate(args)
	case "tee":
		s.tee(args)
	case "dd":
		s.dd(args)
	case "cp":
		s.copyOrMove(args, cpFlags)
	case "mv":
		s.copyOrMove(args, mvFlags)
	case "ln":
		s.link(args)
	case "sort":
		// Every word is read as written, so a quoted or expanded option is
		// not mistaken for a file name. --output may be shortened.
		vals, ok := words(args)
		if !ok {
			s.unknown = true
			break
		}
		for _, v := range vals {
			if abbreviates(v, "--output") || strings.HasPrefix(v, "-") && !strings.HasPrefix(v, "--") && strings.Contains(v, "o") {
				s.unknown = true
			}
		}
	case "find":
		vals, ok := words(args)
		if !ok {
			s.unknown = true
			break
		}
		for _, v := range vals {
			switch v {
			case "-delete", "-exec", "-execdir", "-ok", "-okdir", "-fprint", "-fprint0", "-fprintf", "-fls":
				s.unknown = true
			}
		}
	case "git":
		s.git(args)
	default:
		s.unknown = !readOnly[name]
	}
}

func (s *shape) git(args []*syntax.Word) {
	// git -C dir runs in another folder, which only a command that reads may do.
	moved := false
	for len(args) >= 2 && args[0].Lit() == "-C" {
		moved = true
		args = args[2:]
	}
	if len(args) == 0 {
		s.unknown = true
		return
	}
	sub := args[0].Lit()
	switch {
	case gitReading[sub]:
		vals, ok := words(args[1:])
		if !ok {
			s.unknown = true
			return
		}
		for _, v := range vals {
			if abbreviates(v, "--output") {
				s.unknown = true
			}
		}
	case moved:
		s.unknown = true
	case sub == "clean":
		s.deleters++
	case sub == "reset":
		// Only --hard throws work away, and what it goes back to is left to
		// the git checks of Covered; any other option is not read here.
		hard := false
		for _, w := range args[1:] {
			v, glob, ok := plainWord(w)
			if !ok || glob {
				s.unknown = true
				return
			}
			hard = hard || v == "--hard"
		}
		if !hard {
			s.unknown = true
			return
		}
		s.deleters++
	default:
		s.unknown = true
	}
}

func (s *shape) sed(args []*syntax.Word) {
	inPlace, scripts := false, []string{}
	var rest []string
	for i := 0; i < len(args); i++ {
		v, glob, ok := plainWord(args[i])
		if !ok {
			s.unknown = true
			return
		}
		if v == "-e" && !glob {
			// each -e is a script of its own, and what follows are files.
			i++
			if i >= len(args) {
				s.unknown = true
				return
			}
			sc, glob, ok := plainWord(args[i])
			if !ok || glob {
				s.unknown = true
				return
			}
			scripts = append(scripts, sc)
			continue
		}
		if !glob && strings.HasPrefix(v, "-") && len(v) > 1 {
			switch {
			case sedInPlace.MatchString(v):
				inPlace = true
			case sedReading.MatchString(v):
			default:
				s.unknown = true
				return
			}
			continue
		}
		if glob && strings.HasPrefix(v, "-") {
			s.unknown = true
			return
		}
		rest = append(rest, v)
	}
	if len(scripts) == 0 && len(rest) > 0 {
		scripts, rest = rest[:1], rest[1:] // the first word is the script
	}
	if len(scripts) == 0 {
		s.unknown = true
		return
	}
	for _, sc := range scripts {
		if !sedScript.MatchString(sc) {
			s.unknown = true
			return
		}
	}
	if !inPlace {
		return
	}
	if len(rest) != 1 || !plainName.MatchString(rest[0]) {
		s.unknown = true
		return
	}
	if s.writes(rest[0]) {
		s.overwrites(rest[0])
	}
}

func (s *shape) truncate(args []*syntax.Word) {
	vals, ok := words(args)
	if !ok {
		s.unknown = true
		return
	}
	size, files := false, []string{}
	for i := 0; i < len(vals); i++ {
		switch v := vals[i]; {
		case v == "-s" || v == "--size":
			i++
			if i >= len(vals) || !truncSize.MatchString(vals[i]) {
				s.unknown = true
				return
			}
			size = true
		case strings.HasPrefix(v, "--size="):
			size = truncSize.MatchString(strings.TrimPrefix(v, "--size="))
			if !size {
				s.unknown = true
				return
			}
		case strings.HasPrefix(v, "-s") && truncSize.MatchString(v[2:]):
			size = true
		case v == "-c" || v == "--no-create":
		case plainName.MatchString(v):
			files = append(files, v)
		default:
			s.unknown = true
			return
		}
	}
	if !size || len(files) != 1 {
		s.unknown = true
		return
	}
	s.writers++
	s.overwrites(files[0])
}

func (s *shape) tee(args []*syntax.Word) {
	vals, ok := words(args)
	if !ok {
		s.unknown = true
		return
	}
	appends := false
	var files []string
	for _, v := range vals {
		switch {
		case v == "-a" || v == "--append":
			appends = true
		case plainName.MatchString(v):
			files = append(files, v)
		default:
			s.unknown = true
			return
		}
	}
	if appends || len(files) == 0 {
		return // an append leaves what the file held
	}
	if len(files) != 1 {
		s.unknown = true
		return
	}
	s.writers++
	s.overwrites(files[0])
}

func (s *shape) dd(args []*syntax.Word) {
	vals, ok := words(args)
	if !ok {
		s.unknown = true
		return
	}
	out := ""
	for _, v := range vals {
		m := ddWord.FindStringSubmatch(v)
		if m == nil {
			s.unknown = true
			return
		}
		if m[1] == "of" {
			out = m[2]
		}
	}
	if out == "" {
		return
	}
	if !plainName.MatchString(out) {
		s.unknown = true
		return
	}
	s.writers++
	s.overwrites(out)
}

// copyOrMove reads cp and mv with one source and one destination. The file the
// line overwrites is the destination, or the source's name inside it when the
// destination is a folder.
func (s *shape) copyOrMove(args []*syntax.Word, flags *regexp.Regexp) {
	if flags == mvFlags && !s.moves() {
		return
	}
	vals, ok := words(args)
	if !ok {
		s.unknown = true
		return
	}
	var files []string
	for _, v := range vals {
		switch {
		case flags.MatchString(v):
		case plainName.MatchString(v) && !s.strays(v):
			files = append(files, v)
		default:
			s.unknown = true
			return
		}
	}
	if len(files) != 2 {
		s.unknown = true
		return
	}
	if flags == mvFlags {
		if !s.oneFilesystem(files[0], files[1]) {
			s.unknown = true
			return
		}
		s.moved = append(s.moved, files...)
	}
	s.writers++
	s.overwrites(s.into(files[0], files[1]))
}

// oneFilesystem reports that moving src to dst renames it. Where mv copies and
// removes instead, undo cannot reverse it by moving back (#619): across
// filesystems, and across two mounts of one, which share a device number, so
// the mounts are compared as the gate compares them (undo.MayCopy).
func (s *shape) oneFilesystem(src, dst string) bool {
	d := s.abs(dst)
	if fi, err := os.Stat(d); err == nil && fi.IsDir() {
		d = filepath.Join(d, filepath.Base(src))
	}
	return !undo.MayCopy(s.abs(src), d)
}

// into is the file src becomes under the name dst: dst, or src's name inside
// dst when dst is a folder.
func (s *shape) into(src, dst string) string {
	d := s.abs(dst)
	if fi, err := os.Lstat(d); err == nil && fi.IsDir() {
		d = filepath.Join(d, filepath.Base(src))
	}
	return d
}

func (s *shape) link(args []*syntax.Word) {
	vals, ok := words(args)
	if !ok {
		s.unknown = true
		return
	}
	var files []string
	for _, v := range vals {
		switch {
		case lnFlags.MatchString(v):
		case plainName.MatchString(v) && !s.strays(v):
			files = append(files, v)
		default:
			s.unknown = true
			return
		}
	}
	if len(files) != 2 {
		s.unknown = true
		return
	}
	if !s.moves() {
		return
	}
	s.writers++
	s.overwrites(s.into(files[0], files[1]))
}
