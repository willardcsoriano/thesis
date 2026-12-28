package effects

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// A dry-run adapter learns what a command would touch by running a form of that
// command which cannot change anything: git clean -n, rsync -n, tar -t, unzip -Z1,
// git diff --name-only. Each is fixed here and never assembled from user text
// beyond its operands.

// dry runs argv in the call's directory and returns its output, or records why it
// could not.
func (st *state) dry(c *call, argv []string) ([]byte, bool) {
	if st.a.Run == nil {
		st.unresolved(c, "resolution is disabled")
		return nil, false
	}
	if c.sc.wd == unknownWD {
		st.unresolved(c, errUnknownWD.Error())
		return nil, false
	}
	if c.priv {
		st.unresolved(c, "runs with elevated privilege, so its targets cannot be resolved as the current user")
		return nil, false
	}
	out, err := st.a.Run(st.ctx, c.sc.wd, argv)
	if err != nil {
		st.unresolved(c, "could not resolve targets with "+argv[0]+": "+err.Error())
		return nil, false
	}
	return out, true
}

func lines(b []byte) []string {
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimRight(l, "\r"); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// ---- tar ----

// tarOperand is a name on a tar command line and the -C directory in effect where it
// appears (empty for the working directory). GNU tar applies each -C to what follows it.
type tarOperand struct{ name, dir string }

// tarCmd is a parsed tar command line.
type tarCmd struct {
	mode     byte // c x t r u d A, or D for --delete
	file     string
	dir      string // the last -C
	operands []tarOperand
	short    map[byte]string   // short options seen, with their values
	long     map[string]string // long options seen, with their values
	strip    int               // --strip-components; -1 when it could not be read
	// ambiguous is the first long option that is a prefix of several (tar rejects it).
	ambiguous string
	// oneTopDerived is set by --one-top-level given without a value (the folder is named
	// after the archive); with an empty value (--one-top-level=) tar adds no folder.
	oneTopDerived bool
}

// tarValueLetters are GNU tar's short options that take a value.
const tarValueLetters = "fCTXbHIKLNVFg"

// parseTar reads a GNU tar command line: the old bundled first argument (cvzf a.tar),
// short clusters, and long options, each -C in order.
func parseTar(args []string) tarCmd {
	t := tarCmd{short: map[byte]string{}, long: map[string]string{}}
	setMode := func(ch byte) {
		if strings.IndexByte("cxtrudA", ch) >= 0 {
			t.mode = ch
		}
	}
	short := func(ch byte, v string) {
		t.short[ch] = v
		switch ch {
		case 'f':
			t.file = v
		case 'C':
			if t.dir != "" && !filepath.IsAbs(v) {
				v = filepath.Join(t.dir, v)
			}
			t.dir = v
		default:
			setMode(ch)
		}
	}
	i := 0
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		idx := 1
		for j := 0; j < len(args[0]); j++ {
			ch := args[0][j]
			v := ""
			if strings.IndexByte(tarValueLetters, ch) >= 0 && idx < len(args) {
				v = args[idx]
				idx++
			}
			short(ch, v)
		}
		i = idx
	}
	longValue := setOf(`file directory files-from exclude-from exclude transform xform strip-components to-command
use-compress-program checkpoint-action info-script new-volume-script rsh-command rmt-command listed-incremental
blocking-factor format label owner group mode mtime newer after-date newer-mtime tape-length`)
	for ; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			for _, r := range args[i+1:] {
				t.operands = append(t.operands, tarOperand{r, t.dir})
			}
			i = len(args)
		case strings.HasPrefix(a, "--"):
			name, val, has := strings.Cut(a[2:], "=")
			full, amb := tarLongName(name)
			if amb && t.ambiguous == "" {
				t.ambiguous = a
			}
			name = full
			if !has && longValue[name] && i+1 < len(args) {
				i++
				val = args[i]
			}
			t.long[name] = val
			if name == "one-top-level" {
				t.oneTopDerived = !has
			}
			switch name {
			case "file":
				t.file = val
			case "directory":
				short('C', val)
			case "create":
				t.mode = 'c'
			case "extract", "get":
				t.mode = 'x'
			case "list":
				t.mode = 't'
			case "append":
				t.mode = 'r'
			case "update":
				t.mode = 'u'
			case "diff", "compare":
				t.mode = 'd'
			case "concatenate", "catenate":
				t.mode = 'A'
			case "delete":
				t.mode = 'D'
			}
		case len(a) > 1 && a[0] == '-':
			for j := 1; j < len(a); j++ {
				ch := a[j]
				if strings.IndexByte(tarValueLetters, ch) < 0 {
					short(ch, "")
					continue
				}
				// The value is what is left of this cluster, or the next argument.
				v := a[j+1:]
				if v == "" && i+1 < len(args) {
					i++
					v = args[i]
				}
				short(ch, v)
				j = len(a)
			}
		default:
			t.operands = append(t.operands, tarOperand{a, t.dir})
		}
	}
	if v, ok := t.long["strip-components"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			n = -1
		}
		t.strip = n
	}
	return t
}

// tarArgs finds the mode letter, archive file, -C directory, and remaining operands.
func tarArgs(args []string) (mode byte, file, dir string, rest []string) {
	t := parseTar(args)
	for _, o := range t.operands {
		rest = append(rest, o.name)
	}
	return t.mode, t.file, t.dir, rest
}

func (t tarCmd) has(short byte, long ...string) bool {
	if _, ok := t.short[short]; ok && short != 0 {
		return true
	}
	for _, l := range long {
		if _, ok := t.long[l]; ok {
			return true
		}
	}
	return false
}

// compressorNames are the programs tar -I may name without the analysis asking: each
// only filters standard input to standard output when tar runs it.
var compressorNames = setOf(`gzip pigz bzip2 pbzip2 lbzip2 xz pixz zstd pzstd lz4 lzip plzip lzop lzma brotli`)

func ruleTar(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	t := parseTar(c.args)
	if t.mode == 0 || t.mode == 't' || t.mode == 'd' {
		return
	}
	if t.ambiguous != "" {
		st.unresolved(c, "tar "+t.ambiguous+" is a prefix of several options, so what it does is not known")
		return
	}
	// Options that make tar run another program, whose effects are not visible here.
	for _, l := range []string{"to-command", "info-script", "new-volume-script", "rsh-command", "rmt-command"} {
		if _, ok := t.long[l]; ok {
			st.opaque(c, "tar --"+l+" runs a program whose effects are not modelled")
			return
		}
	}
	if _, ok := t.short['F']; ok {
		st.opaque(c, "tar -F runs a script whose effects are not modelled")
		return
	}
	if strings.Contains(t.long["checkpoint-action"], "exec") {
		st.opaque(c, "tar --checkpoint-action=exec runs a command whose effects are not modelled")
		return
	}
	prog, isProg := t.short['I']
	if v, ok := t.long["use-compress-program"]; ok {
		prog, isProg = v, true
	}
	if f := strings.Fields(prog); isProg && (len(f) == 0 || !compressorNames[filepath.Base(f[0])]) {
		st.opaque(c, "tar -I runs a program that is not a known compressor")
		return
	}
	if t.file != "" && t.file != "-" && !t.has(0, "force-local") {
		if host, _, remote := strings.Cut(t.file, ":"); remote && !strings.Contains(host, "/") {
			st.unrec(c, "the archive is on a remote host")
			return
		}
	}
	at := func(o tarOperand) string {
		if o.dir == "" {
			return c.abs(o.name)
		}
		return st.rawAbs(&scope{wd: c.abs(o.dir)}, o.name)
	}
	switch t.mode {
	case 'c', 'r', 'u', 'A', 'D':
		if t.file != "" && t.file != "-" {
			st.writeTo(c, c.abs(t.file))
		}
		if g, ok := t.short['g']; ok && g != "" {
			st.writeTo(c, c.abs(g))
		} else if g, ok := t.long["listed-incremental"]; ok && g != "" {
			st.writeTo(c, c.abs(g))
		}
		if t.mode == 'c' || t.mode == 'r' || t.mode == 'u' {
			if t.has(0, "remove-files") {
				if t.has('T', "files-from") {
					st.unresolved(c, "tar --remove-files with names read from a file: which files it deletes cannot be listed")
					return
				}
				// Whatever the archive goes to (a file, standard output, the default
				// device), the inputs are deleted once archived. The archive holds a
				// copy, not the same bytes, so each removal is captured.
				for _, o := range t.operands {
					if p := at(o); st.exists(p) {
						st.add(c, Effect{Kind: Remove, Path: p})
					}
				}
			}
		}
	case 'x':
		if t.file == "" || t.file == "-" {
			st.unresolved(c, "the archive comes from standard input")
			return
		}
		if t.has('P', "absolute-names") || t.has(0, "transform", "xform") || t.strip < 0 {
			st.unresolved(c, "tar rewrites or keeps the member names, so where it extracts cannot be listed")
			return
		}
		if !st.archiveReadable(c, c.abs(t.file)) {
			return
		}
		var members []string
		for _, o := range t.operands {
			members = append(members, o.name)
		}
		out, ok := st.dryChecked(c, append([]string{"tar", "-tf", c.abs(t.file)}, members...), false)
		if !ok {
			return
		}
		base := c.sc.wd
		if t.dir != "" {
			base = c.abs(t.dir)
		}
		if t.has('O', "to-stdout") {
			return // members go to standard output
		}
		if top := t.long["one-top-level"]; top != "" || t.oneTopDerived {
			// Everything goes into one folder, made if it is not there: the name given,
			// or one derived from the archive's name.
			if t.oneTopDerived {
				var ok bool
				if top, ok = tarArchiveDir(t.file); !ok {
					st.unresolved(c, "tar --one-top-level derives the folder from the archive's name, which is not read for this name")
					return
				}
			}
			base = st.rawAbs(&scope{wd: base}, top)
		}
		keep := t.has('k', "keep-old-files", "skip-old-files")
		st.extractInto(c, base, lines(out), extractOpts{strip: t.strip, noClobber: keep, replaces: true, recursiveUnlink: t.has(0, "recursive-unlink")})
	default:
		st.opaque(c, "tar mode not modelled")
	}
}

// extractOpts says how an extractor places members.
type extractOpts struct {
	strip     int  // leading components dropped (tar --strip-components)
	junk      bool // directories dropped (unzip -j)
	noClobber bool // existing files are kept (tar -k, unzip -n)
	// replaces is set for tar, which replaces a file or symlink where the archive has a
	// directory; unzip refuses instead.
	replaces bool
	// recursiveUnlink: tar removes a directory tree where the archive has a file.
	recursiveUnlink bool
}

func (st *state) extractInto(c *call, base string, names []string, o extractOpts) {
	st.makeDirs(c, base)
	for _, name := range names {
		isDir := strings.HasSuffix(name, "/")
		name = strings.TrimSuffix(name, "/")
		if o.junk {
			if isDir {
				continue
			}
			name = filepath.Base(name)
		}
		if o.strip > 0 {
			parts := strings.Split(name, "/")
			if len(parts) <= o.strip {
				continue
			}
			name = strings.Join(parts[o.strip:], "/")
		}
		if name == "" || name == "." {
			continue
		}
		p := filepath.Join(base, name)
		st.makeDirs(c, filepath.Dir(p))
		fi, exists := st.lstat(p)
		if isDir {
			if exists && !fi.IsDir() && o.replaces {
				// tar removes a file or symlink that stands where the archive has a
				// directory: that is a deletion, and is captured.
				st.add(c, Effect{Kind: Remove, Path: p})
				exists = false
			}
			if !exists {
				st.add(c, Effect{Kind: Create, Path: p, Dir: true})
			}
			continue
		}
		if exists && fi.IsDir() {
			// A directory where the archive has a file: tar removes it only when it is
			// empty, or with --recursive-unlink; otherwise the member fails.
			if o.replaces && (o.recursiveUnlink || emptyDir(p)) {
				st.add(c, Effect{Kind: Remove, Path: p})
				st.add(c, Effect{Kind: Create, Path: p})
			}
			continue
		}
		if o.noClobber && exists {
			st.askRemade(c, p)
			continue
		}
		st.writeTo(c, p)
		// The listing does not say which members are links, and a link a later part
		// writes through leads out of the tree.
		st.markLink(p)
	}
}

// makeDirs records the creation of each missing directory down to p, which an
// extractor makes as it goes. Undo removes them again.
func (st *state) makeDirs(c *call, p string) {
	var missing []string
	for q := p; q != "/" && q != "."; q = filepath.Dir(q) {
		if st.exists(q) {
			break
		}
		missing = append(missing, q)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		st.add(c, Effect{Kind: Create, Path: missing[i], Dir: true})
	}
}

func ruleUnzip(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	o := parseOpts(c.args, "dxP")
	if len(o.operands) == 0 {
		return
	}
	if o.has("L", "B") {
		// -L lowercases member names, and -B renames each file it replaces to NAME~,
		// overwriting any NAME~ already there.
		st.unresolved(c, "unzip -L or -B changes the names it writes")
		return
	}
	base := c.sc.wd
	if d, ok := o.val("d"); ok && d != "" {
		base = c.abs(d)
	}
	if !st.archiveReadable(c, c.abs(o.operands[0])) {
		return
	}
	out, ok := st.dryChecked(c, []string{"unzip", "-Z1", c.abs(o.operands[0])}, false)
	if !ok {
		return
	}
	st.extractInto(c, base, lines(out), extractOpts{junk: o.has("j"), noClobber: o.has("n")})
}

// archiveReadable reports whether an archive can be listed now as it will be when the
// command runs. Listing one that does not exist yet, or that an earlier part of the
// line creates or replaces, fails with no output, which would read as "extracts
// nothing" and let the extraction overwrite files unprotected.
func (st *state) archiveReadable(c *call, p string) bool {
	if _, made := st.virt.madeAt(p); made || !st.exists(p) {
		st.unresolved(c, "the archive does not exist yet, so what it would extract cannot be listed")
		return false
	}
	for _, e := range st.an.Effects {
		if e.Path == p && e.Kind == Write {
			st.unresolved(c, "an earlier part of the line rewrites the archive, so what it would extract cannot be listed")
			return false
		}
	}
	return true
}

// ---- rsync ----

var itemizeLine = regexp.MustCompile(`^([<>ch.*][a-zA-Z.?+]{10}) (.+)$`)

func ruleRsync(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	// The process's environment and the analysis's own are both looked at: the
	// dry run gets one and the line may be run with the other.
	homes := envValues("HOME", os.Environ(), st.a.Env)
	if why := rsyncPoptReason(homes); why != "" {
		st.unresolved(c, why)
		return
	}
	if st.lineChangesUnder(poptPaths(homes)) {
		// The same files written, moved or removed earlier on the line give the
		// run aliases its dry run did not have.
		st.unresolved(c, "an earlier part of the line changes a file popt reads aliases from ($HOME/.popt, /etc/popt or /etc/popt.d), which can redefine any of rsync's options")
		return
	}
	// The environment and popt checks come before every early return below: an
	// alias or a changed environment can make -n, or a line with one operand, do
	// anything (review of 820cfd1, hold 1).
	if c.sc.envDiffers(rsyncEnv, "RSYNC_") {
		// rsync reads files named by its environment: $HOME/.popt (aliases that can
		// redefine any option) and, for a CVS-ignore rule from the command line or
		// any filter file, $HOME/.cvsignore and $CVSIGNORE; libpopt stops reading
		// options at the first operand under POSIXLY_CORRECT or POSIX_ME_HARDER. The
		// dry run runs with the analysis's own environment, so a line that sets,
		// unsets, clears or loses track of any of these asks, whatever rules rsync is
		// given.
		st.unresolved(c, "rsync runs with HOME, CVSIGNORE, POSIXLY_CORRECT, POSIX_ME_HARDER, an RSYNC_ variable or its whole environment changed by the line, and reads files and options from it, so what it copies cannot be listed beforehand")
		return
	}
	for _, k := range []string{"POSIXLY_CORRECT", "POSIX_ME_HARDER"} {
		if len(envValues(k, os.Environ(), st.a.Env)) > 0 {
			// Set at all, libpopt treats everything after the first operand as
			// operands (libpopt 1.19), so "rsync a/ -n b/" copies, while the
			// options here are read as rsync reads them without it.
			st.unresolved(c, k+" is set, so rsync reads options after its first operand as operands, which is not modelled")
			return
		}
	}
	o := parseOpts(c.args, rsyncValueShort, rsyncValueLong...)
	if hasAny(c.args, "--remove-source-files", "--remove-sent-files") || hasPrefixAny(c.args, "-e", "--rsh", "--rsync-path") || o.has("e", "rsh", "rsync-path") {
		st.unresolved(c, "rsync option that changes the source or runs a remote command")
		return
	}
	// These write their file even under --dry-run, so the dry run that resolves the
	// targets would not be read-only.
	// -M passes an option to the receiving side, which in a local copy is a second
	// rsync on this machine: -M--log-file=F writes F during the dry run.
	if hasPrefixAny(c.args, "--log-file", "--write-batch", "--only-write-batch") || o.has("M", "remote-option") {
		st.unresolved(c, "rsync option that writes a file even in a dry run, or passes options to the receiving side")
		return
	}
	// A batch file carries its own list of changes, and rsync applies it with the
	// destination as the only operand: the dry run cannot say what it will do.
	if hasPrefixAny(c.args, "--read-batch") {
		st.unresolved(c, "rsync applies a batch file whose changes are not listed beforehand")
		return
	}
	ops := o.operands
	for _, op := range ops {
		if strings.Contains(op, ":") {
			st.unrec(c, "rsync to or from a remote host")
			return
		}
	}
	// A dry run of the user's own changes nothing here. It is read only after the
	// checks above: a remote command or host runs even in a dry run.
	if o.has("n", "dry-run") {
		return
	}
	// With a reference tree rsync removes a destination file that matches its copy
	// there, and the dry run itemizes nothing for it (rsync 3.5.0); it also reads a
	// tree the analysis does not follow.
	if hasPrefixAny(c.args, "--compare-dest", "--copy-dest", "--link-dest") {
		st.unrec(c, "rsync with a reference tree (--compare-dest, --copy-dest, --link-dest) removes destination files its dry run does not list")
		return
	}
	// A backup (-b, or --backup-dir, which implies it) is a file the dry run itemizes
	// no creation for, and --mkpath makes the destination's missing parents, which
	// the dry run reports only as a count (rsync 3.5.0), so undo would leave them.
	// A backup's name depends on --suffix and on where --backup-dir is, --delete
	// backs up too and an existing backup is overwritten, so they ask instead of
	// being modelled. --suffix alone makes no backup (rsync 3.5.0), so it is not a
	// trigger; with -b it asks through -b (#268). --no-implied-dirs (and its alias
	// --no-i-d, the only abbreviation rsync 3.5.0 takes of it) makes the parents of
	// a -R path the same way: the dry run lists the file and not the directories
	// above it, so undo left them (#480).
	if o.has("b", "backup", "backup-dir", "mkpath", "no-implied-dirs", "no-i-d") {
		st.unresolved(c, "rsync option that makes backups or parent directories its dry run does not list")
		return
	}
	// The dry run's itemized output is what is read: these silence it, turn it
	// off, replace its format or send it to standard error, and an empty listing
	// reads as "transfers nothing". On main's analyzer -q and --out-format did so.
	if o.has("q", "quiet", "no-itemize-changes", "no-i", "out-format", "log-format", "msgs2stderr", "stderr") {
		st.unresolved(c, "rsync option that changes its output, so the dry run's listing cannot be read")
		return
	}
	if len(ops) < 2 {
		return
	}
	srcs := make([]string, 0, len(ops)-1)
	for _, op := range ops[:len(ops)-1] {
		srcs = append(srcs, c.abs(op))
	}
	follows := o.has("L", "copy-links", "k", "copy-dirlinks", "copy-unsafe-links")
	if st.copyReadsChangedTree(c, true, follows, srcs...) {
		return
	}
	in := rsyncListFiles(c.args)
	// What rsync copies, overwrites or prunes is decided by its dry run against the
	// destination and the list files as they are before the line. A part running at
	// the same time that changes either leaves that decision stale (#481).
	racing := []string{c.abs(ops[len(ops)-1])}
	for _, f := range in.files {
		if f != "-" {
			racing = append(racing, c.abs(f))
		}
	}
	// Even a dry run that lists nothing is stale then: the list may now name files.
	st.an.reads = append(st.an.reads, copyRead{c: c, roots: racing, byContent: true})
	for _, f := range in.files {
		if f != "-" && st.lineChangesUnder([]string{c.abs(f)}) {
			// rsync reads the list when it runs, and the dry run read it from the
			// disk before the line.
			st.unresolved(c, "rsync reads a list or filter file an earlier part of the line writes, so what it copies cannot be listed beforehand")
			return
		}
	}
	if st.lineChangesUnder([]string{"/"}) {
		// A dir-merge rule reads a filter file in every directory of the transfer,
		// and, with a leading /, in every parent from / down to it (-F is
		// dir-merge /.rsync-filter); a merge file may merge another. Which files
		// those are is not followed, so after any change by the line they ask.
		if in.dirMerge || in.cvs {
			st.unresolved(c, "rsync reads filter files from directories (a dir-merge rule, -F or -C) after an earlier part of the line changed files, so what it copies cannot be listed beforehand")
			return
		}
		for _, f := range in.merges {
			if f == "-" || mergesAnother(c.abs(f)) {
				st.unresolved(c, "rsync reads a merge file that merges further files after an earlier part of the line changed files, so what it copies cannot be listed beforehand")
				return
			}
		}
	}
	if st.timesChangedUnder(c.abs(ops[len(ops)-1])) {
		// rsync compares each file with the one at the destination by size and
		// time, and the dry run compared it with the destination before the line.
		st.unresolved(c, "an earlier part of the line changes the times of a file in rsync's destination, so what it overwrites cannot be listed beforehand")
		return
	}
	if st.removesAround(c.abs(ops[len(ops)-1])) {
		// The dry run lists what is on the disk now. A destination, or a file in it,
		// that an earlier part of the line removed or moved is still there for it, so
		// it lists nothing to put back, and the run puts it back unlisted.
		st.unresolved(c, "an earlier part of the line removes or moves the destination rsync fills, or something in it, so what rsync writes there cannot be listed beforehand")
		return
	}
	if hasPrefixAny(c.args, "--del") {
		// --delete prunes the destination by what the dry run sees in it, which is
		// the disk before the line: whatever an earlier part added there would be
		// deleted unlisted.
		if added, _ := st.changesUnder([]string{c.abs(ops[len(ops)-1])}); added {
			st.unrec(c, "an earlier part of the line adds to the destination rsync prunes, so what it deletes cannot be listed beforehand")
			return
		}
	}
	// The resolver reports output, not exit status, and a dry run that failed (a
	// filter file it could not read, a source it could not open) lists only what it
	// got to, which reads as "transfers nothing". So the shell reports rsync's
	// status after its output, and any failure is unresolved.
	//
	// --dry-run and --itemize-changes go first: after a "--" they would be operands,
	// and the run would be real. Placed first they can be undone by an option that
	// follows, and rsync has no --no-dry-run; the options that turn itemizing off
	// or move rsync's output away are refused above.
	argv := append([]string{"bash", "-c", `"$@"; echo "` + dryStatus + `$?"`, "_", "rsync", "--dry-run", "--itemize-changes"}, c.args...)
	raw, ok := st.dry(c, argv)
	if !ok {
		return
	}
	out, status := splitStatus(raw)
	if status != "0" {
		st.unresolved(c, "rsync's dry run failed (exit status "+status+"), so what it transfers cannot be listed beforehand")
		return
	}
	dest := c.abs(ops[len(ops)-1])
	if st.isLink(dest) || st.throughLink(dest) {
		st.unresolved(c, "rsync's destination is, or is under, a symlink an earlier part of the line made, so where it writes cannot be listed beforehand")
		return
	}
	if fi, err := os.Lstat(dest); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		// rsync works in the directory a destination link leads to, so what changes
		// is that directory, not the link.
		real, rfi, why := st.followLink(dest)
		if why != "" || !rfi.IsDir() {
			st.unresolved(c, "rsync's destination is a symlink that does not lead to a directory it can be listed in")
			return
		}
		st.virt.through[filepath.Clean(dest)] = true
		dest = real
	}
	// A destination that is a file (or, for a single file source, a name that does not
	// exist yet) is the file itself, not a directory to copy into.
	if fi, err := os.Lstat(dest); err == nil && !fi.IsDir() {
		for _, l := range lines(out) {
			if m := itemizeLine.FindStringSubmatch(l); m != nil {
				st.add(c, Effect{Kind: Write, Path: dest})
				if m[1][1] == 'L' || m[1][0] == 'h' {
					st.markLink(dest) // it replaced the file with a link
				}
				return
			}
		}
		return
	} else if err != nil && len(ops) == 2 && !strings.HasSuffix(ops[1], "/") {
		if sfi, serr := os.Lstat(c.abs(ops[0])); serr == nil && !sfi.IsDir() {
			st.add(c, Effect{Kind: Create, Path: dest})
			if sfi.Mode()&fs.ModeSymlink != 0 {
				st.markLink(dest) // a link copied as a link
			}
			return
		}
	}
	ls := lines(out)
	// rsync makes the destination it was given when that does not exist. Its dry
	// run says so in a "created directory" line, but not for an empty source
	// directory (rsync 3.5.0), so the destination is listed whenever the dry run
	// itemizes anything at all.
	for _, l := range ls {
		if strings.HasPrefix(l, "created directory ") || itemizeLine.MatchString(l) {
			st.makeDirs(c, dest)
			break
		}
	}
	// A "created directory" line needs no handling here: rsync 3.5.0 prints it
	// only for the destination it was given, which is listed above.
	for _, l := range ls {
		if strings.HasPrefix(l, "*deleting") {
			name := strings.TrimSpace(strings.TrimPrefix(l, "*deleting"))
			st.add(c, Effect{Kind: Remove, Path: filepath.Join(dest, strings.TrimSuffix(name, "/"))})
			continue
		}
		m := itemizeLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		name := strings.TrimSpace(strings.SplitN(m[2], " -> ", 2)[0])
		p := filepath.Join(dest, strings.TrimSuffix(name, "/"))
		if name == "./" || name == "." {
			p = dest
		}
		if m[1][0] == '.' && m[1][1] == 'f' && strings.ContainsAny(m[1][4:5], "tT") {
			// Only the file's times change ("--size-only -t"): no content is
			// written, but a later tool comparing times sees the file differently.
			st.touch(p)
		}
		if strings.HasPrefix(m[1][2:], "++") {
			if p == dest {
				continue // listed above; a second Create would read the directory as a file
			}
			st.add(c, Effect{Kind: Create, Path: p})
		} else if m[1][0] == '>' || m[1][0] == '<' || m[1][0] == 'c' && !strings.HasSuffix(name, "/") {
			st.add(c, Effect{Kind: Write, Path: p})
		} else if attrsChange(m[1]) {
			// An existing entry whose content stays: rsync changes its permissions,
			// owner, group, ACL or extended attributes.
			st.add(c, Effect{Kind: Meta, Path: p})
		}
		if m[1][1] == 'L' || m[1][0] == 'h' {
			st.markLink(p) // a symlink, or a hard link to another file of the transfer
		}
	}
}

// rsyncValueShort and rsyncValueLong are the options rsync 3.5.0 reads a value
// for (rsync --help): the value may be the next argument, so an option missing
// here would make its value read as a flag or an operand (-h, which takes none,
// swallowed the source in -ah; -n as the value of --suffix read as a dry run).
const rsyncValueShort = "eBT@fM"

var rsyncValueLong = []string{
	"info", "debug", "stderr", "backup-dir", "suffix", "confine-root", "chmod", "checksum-choice",
	"block-size", "rsh", "rsync-path", "max-delete", "max-size", "min-size", "max-alloc",
	"partial-dir", "usermap", "groupmap", "chown", "timeout", "contimeout", "modify-window",
	"temp-dir", "compare-dest", "copy-dest", "link-dest", "compress-choice", "compress-level",
	"compress-threads", "skip-compress", "filter", "exclude", "exclude-from", "include",
	"include-from", "files-from", "copy-as", "address", "port", "sockopts", "outbuf",
	"remote-option", "out-format", "log-file", "log-file-format", "password-file",
	"early-input", "bwlimit", "stop-after", "stop-at", "write-batch", "only-write-batch",
	"read-batch", "protocol", "iconv", "checksum-seed",
}

// dryStatus marks the line a dry run's wrapper prints with the command's exit status.
const dryStatus = "\x1fdry-status:"

// splitStatus separates the wrapper's status line from rsync's output. A missing
// status line (the wrapper was killed) counts as a failure.
func splitStatus(raw []byte) ([]byte, string) {
	s := string(raw)
	i := strings.LastIndex(s, dryStatus)
	if i < 0 {
		return raw, "unknown"
	}
	return []byte(s[:i]), strings.TrimSpace(s[i+len(dryStatus):])
}

// dryChecked runs a read-only listing and counts a failure as unresolved. The
// resolver reports output, not exit status, so a listing that failed or stopped part
// way (a truncated archive, a repository git cannot read) would read as the members
// it got to, or as nothing, and the command would look like it changes less than it
// does. okStatus lists the statuses that mean the listing is complete besides 0. With
// stderr set the command's error stream is read with its output.
func (st *state) dryChecked(c *call, argv []string, stderr bool, okStatus ...string) ([]byte, bool) {
	script := `"$@"`
	if stderr {
		script = `"$@" 2>&1`
	}
	wrapped := append([]string{"bash", "-c", script + `; echo "` + dryStatus + `$?"`, "_"}, argv...)
	raw, ok := st.dry(c, wrapped)
	if !ok {
		return nil, false
	}
	out, status := splitStatus(raw)
	if status != "0" && !slices.Contains(okStatus, status) {
		st.unresolved(c, argv[0]+" failed while listing what the command would touch (exit status "+status+"), so the list may be partial")
		return nil, false
	}
	return out, true
}

// rsyncInputs is what rsync reads besides its sources: files holds every list or
// filter file (--files-from, --exclude-from, --include-from, and the file of a
// --filter merge rule), merges the merge-rule files among them, and dirMerge
// whether a dir-merge rule (or -F, which is one) is given.
type rsyncInputs struct {
	files, merges []string
	dirMerge      bool
	// cvs reports a CVS-ignore rule (-C, --cvs-exclude, a -C filter rule), which
	// reads $HOME/.cvsignore, $CVSIGNORE and a .cvsignore in every directory.
	cvs bool
}

// rsyncListFiles returns what rsync reads besides its sources. Each option may be
// given more than once, joined by =, as the next argument, or, for -f, attached to
// it or at the end of a cluster (-fmerge r, -avf 'merge r').
func rsyncListFiles(args []string) rsyncInputs {
	var in rsyncInputs
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if a == "--cvs-exclude" {
			in.cvs = true
		}
		opt, v, ok := "", "", false
		for _, o := range []string{"--files-from", "--exclude-from", "--include-from", "--filter"} {
			if rest, cut := strings.CutPrefix(a, o+"="); cut {
				opt, v, ok = o, rest, true
			} else if a == o && i+1 < len(args) {
				i++
				opt, v, ok = o, args[i], true
			}
			if ok {
				break
			}
		}
		if !ok && len(a) > 1 && a[0] == '-' && a[1] != '-' {
			// A cluster of short options: one that takes a value ends it, with
			// the rest of the cluster or the next argument as its value.
			for j := 1; j < len(a); j++ {
				if a[j] == 'F' {
					in.dirMerge = true
				}
				if a[j] == 'C' {
					in.cvs = true
				}
				if a[j] != 'f' && strings.IndexByte(rsyncValueShort, a[j]) >= 0 {
					break
				}
				if a[j] != 'f' {
					continue
				}
				if j+1 < len(a) {
					opt, v, ok = "--filter", a[j+1:], true
				} else if i+1 < len(args) {
					i++
					opt, v, ok = "--filter", args[i], true
				}
				break
			}
		}
		if !ok {
			continue
		}
		if opt == "--filter" {
			f, merge, dir := mergeRule(v)
			if dir {
				in.dirMerge = true
			}
			if cvsRule(v) {
				in.cvs = true
			}
			if !merge {
				continue
			}
			in.merges = append(in.merges, f)
			v = f
		}
		in.files = append(in.files, v)
	}
	return in
}

// mergeRule reads a filter rule: a merge rule gives the file it merges, and dir
// reports a dir-merge rule. A rule is its name, then optional modifiers (after a
// comma, or attached to a one-character name), then a space or an underscore,
// then its argument: "merge r", "merge,- r", "merge_r", ". r", "._r", ":_/r".
func mergeRule(rule string) (file string, merge, dir bool) {
	rule = strings.TrimSpace(rule)
	sep := strings.IndexAny(rule, " _")
	if sep < 0 {
		return "", false, false
	}
	name := rule[:sep]
	if c := strings.IndexByte(name, ','); c >= 0 {
		name = name[:c]
	}
	switch {
	case name == "dir-merge" || strings.HasPrefix(name, ":"):
		return "", false, true
	case name == "merge" || strings.HasPrefix(name, "."):
		return strings.TrimSpace(rule[sep+1:]), true, false
	}
	return "", false, false
}

// poptLimit is the longest file readPoptFile reads.
const poptLimit = 1 << 20

var errPoptFile = errors.New("not a regular file, or too large")

// rsyncPoptReason says why the files libpopt reads aliases from (popt 1.19:
// /etc/popt, every file in /etc/popt.d, $HOME/.popt) make rsync ask, or "" when
// none of them can hold an alias for it. A file that exists but cannot be read
// asks: what it holds is unknown.
func rsyncPoptReason(homes []string) string {
	files := []string{"/etc/popt"}
	if d, err := filepath.Glob("/etc/popt.d/*"); err == nil {
		files = append(files, d...)
	}
	for _, home := range homes {
		if home != "" {
			files = append(files, filepath.Join(home, ".popt"))
		}
	}
	for _, f := range files {
		content, err := readPoptFile(f)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return "a file popt reads aliases from ($HOME/.popt, /etc/popt or /etc/popt.d) cannot be read, is not a regular file or is too large"
		case poptMayApplyTo(content, "rsync"):
			// An alias can redefine any option, -n and the dry run's own flags
			// included: rsync -n with "rsync alias -n -a" in ~/.popt copies for real.
			return "popt aliases for rsync are defined ($HOME/.popt, /etc/popt or /etc/popt.d), which can redefine any of its options"
		}
	}
	return ""
}

// readPoptFile reads a regular file of at most poptLimit bytes and refuses
// anything else. Popt files, rsync merge files and xargs -a files go through it. The file is looked at before it is opened, since opening a
// device can act on it, and opened without blocking, in case a FIFO, whose open
// waits for a writer, has taken its place since.
func readPoptFile(path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", errPoptFile
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if fi, err = f.Stat(); err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", errPoptFile
	}
	b, err := io.ReadAll(io.LimitReader(f, poptLimit+1))
	if err != nil {
		return "", err
	}
	if len(b) > poptLimit {
		return "", errPoptFile
	}
	return string(b), nil
}

// envValues is every value the environments give name.
func envValues(name string, envs ...[]string) []string {
	var out []string
	for _, env := range envs {
		for _, kv := range env {
			if k, v, ok := strings.Cut(kv, "="); ok && k == name && !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out
}

// poptName is an application name libpopt compares as a plain string: no glob
// characters, which libpopt matches as a pattern.
var poptName = regexp.MustCompile(`^[A-Za-z0-9_.+-]+$`)

// poptMayApplyTo reports whether a popt configuration file may define an alias
// or exec for app. libpopt joins a line that ends in a backslash to the next
// one ("rs", a backslash, a newline, then "ync alias ..." is rsync's line), and
// each line names the
// application it is for in its first word, which may be a glob. Only a line
// whose first word is a plain name other than app is known not to apply; any
// other line, comments included, counts (review of 820cfd1, hold 4).
func poptMayApplyTo(content, app string) bool {
	content = strings.ReplaceAll(content, "\\\n", "")
	for _, l := range strings.Split(content, "\n") {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		if !poptName.MatchString(f[0]) || f[0] == app {
			return true
		}
	}
	return false
}

// poptPaths are where libpopt reads aliases from, as paths a line's changes are
// compared with: /etc/popt, the /etc/popt.d directory, and each $HOME/.popt.
func poptPaths(homes []string) []string {
	p := []string{"/etc/popt", "/etc/popt.d"}
	for _, home := range homes {
		if home != "" {
			p = append(p, filepath.Join(home, ".popt"))
		}
	}
	return p
}

// rsyncEnv are the variables rsync and libpopt read files or options through
// (libpopt 1.19 reads HOME, POSIXLY_CORRECT and POSIX_ME_HARDER), besides rsync's
// RSYNC_ family.
var rsyncEnv = []string{"HOME", "CVSIGNORE", "POSIXLY_CORRECT", "POSIX_ME_HARDER"}

// cvsRule reports whether a filter rule carries the C modifier, as a CVS-ignore
// rule does ("-C", "exclude,C", "hide,C"), which reads $HOME/.cvsignore. rsync
// 3.5.0 reads the rule that way whatever follows the modifiers ("-C x", "-C_",
// "exclude,C_x"), so only the rule's name and modifiers are looked at: the text
// before the first space or underscore, with the modifiers after a comma or after
// a one-character name. Any rule with C counts, which also takes in ":C", a
// dir-merge rule, and "+C", which asks more than it needs to.
func cvsRule(rule string) bool {
	r := strings.TrimSpace(rule)
	if i := strings.IndexAny(r, " _"); i >= 0 {
		r = r[:i]
	}
	if r == "" {
		return false
	}
	if i := strings.IndexByte(r, ','); i >= 0 {
		return strings.Contains(r[i+1:], "C")
	}
	if r[0] >= 'a' && r[0] <= 'z' {
		return false // a long rule name with no modifiers
	}
	return strings.Contains(r[1:], "C")
}

// mergesAnother reports whether a merge file holds a merge, dir-merge or
// CVS-ignore rule of its own, so rsync reads further files the command line does
// not name. A file readPoptFile refuses counts: what it holds is unknown.
func mergesAnother(path string) bool {
	b, err := readPoptFile(path)
	if err != nil {
		return true
	}
	for _, l := range strings.Split(b, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || l[0] == '#' || l[0] == ';' {
			continue
		}
		if _, merge, dir := mergeRule(l); merge || dir || cvsRule(l) {
			return true
		}
	}
	return false
}

// attrsChange reports whether an itemized change sets an existing entry's
// permissions (p), owner (o), group (g), ACL (a) or extended attributes (x), the
// 6th to 8th and 10th to 11th letters of rsync's YXcstpoguax. Times are left out:
// undo does not restore them, and a directory's change whenever its entries do.
func attrsChange(flags string) bool {
	for _, i := range []int{5, 6, 7, 9, 10} {
		if i < len(flags) && flags[i] != '.' && flags[i] != ' ' && flags[i] != '+' {
			return true
		}
	}
	return false
}

// ---- rename ----

// renamedLine matches the dry-run output of the two tools called rename: util-linux prints
// "a renamed as b" and Debian's Perl rename prints "rename(a, b)".
var renamedLine = regexp.MustCompile("^(?:[`']?(.+?)[`']? (?:renamed as|->) [`']?(.+?)[`']?|rename\\((.+), (.+)\\))$")

func ruleRename(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	if hasAny(c.args, "-n", "--dry-run", "--no-act") {
		return
	}
	// Perl's rename reports what it would do on standard error, so both streams are read.
	// -n goes first: after the operands, Perl's rename takes it for a file name and does nothing.
	// -v goes with it: util-linux's rename -n prints nothing without it, which would read
	// as "renames nothing". Perl's prints each rename once either way. util-linux exits 4
	// when nothing matched, which is a complete answer.
	out, ok := st.dryChecked(c, append([]string{c.name, "-n", "-v"}, c.args...), true, "4")
	if !ok {
		return
	}
	ls := lines(out)
	matched := 0
	for _, l := range ls {
		m := renamedLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		matched++
		a, b := m[1], m[2]
		if a == "" {
			a, b = m[3], m[4]
		}
		from, to := c.abs(a), c.abs(b)
		if st.moveOntoALinePath(from, to) {
			st.unresolved(c, "renames onto a path that an earlier move of the line wrote or vacated, so what undo must put back cannot be told apart by name")
			return
		}
		if st.exists(to) {
			st.add(c, Effect{Kind: Write, Path: to})
		} else {
			st.add(c, Effect{Kind: Create, Path: to})
		}
		st.add(c, Effect{Kind: Remove, Path: from, MovedTo: to})
	}
	if len(ls) > 0 && matched == 0 {
		st.unresolved(c, "rename's dry-run output was not understood")
	}
}

// ---- git ----

func gitSplit(args []string) (dir, sub string, rest []string) {
	dir, sub, rest, _ = gitGlobal(args)
	return dir, sub, rest
}

// gitRepoOptions are git's own options that name the repository, or how to
// read it, in place of the folder the command runs in. Each one that takes a
// value takes it as the next word or after an =, except --bare and --namespace's
// siblings that take none.
var gitRepoOptions = []string{"--git-dir", "--work-tree", "--namespace", "--bare"}

// gitGlobal is gitSplit that also reports retargets: git's own options before
// the subcommand named another repository than -C does (--git-dir, --work-tree,
// --bare, --namespace). The analysis models -C and nothing else, so it reads a
// command that retargets as acting on the wrong repository (#401).
func gitGlobal(args []string) (dir, sub string, rest []string, retargets bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-C" && i+1 < len(args):
			i++
			dir = gitJoinC(dir, args[i])
		case (a == "-c" || a == "--config-env") && i+1 < len(args):
			i++
		case strings.HasPrefix(a, "-"):
			name, _, hasValue := strings.Cut(a, "=")
			if slices.Contains(gitRepoOptions, name) {
				retargets = true
			}
			// A value in the next word (--git-dir ../r2/.git) is not the
			// subcommand.
			if !hasValue && name != "--bare" && slices.Contains(gitRepoOptions, name) && i+1 < len(args) {
				i++
			}
		default:
			return dir, a, args[i+1:], retargets
		}
	}
	return dir, "", nil, retargets
}

// gitJoinC applies one more -C to the folder the earlier ones reached: git
// takes each relative -C from the one before it, an absolute one replaces it,
// and an empty one changes nothing. The names are joined as written, not
// cleaned, so that a link in the earlier one is followed by gitChdir.
func gitJoinC(dir, value string) string {
	switch {
	case value == "":
		return dir
	case dir == "" || filepath.IsAbs(value):
		return value
	}
	return dir + "/" + value
}

// gitHarmlessSettings are the settings a -c may give a git command without making
// it run a program or write a file: they change only how output is shown.
var gitHarmlessSettings = setOf(`color.ui core.quotepath core.abbrev diff.renames log.date`)

// gitGlobalRuns says why an option in front of the subcommand makes a git command
// run a program or write a file whatever the subcommand does ("" when none does).
// A -c or --config-env can name a program git runs for a read (core.fsmonitor,
// core.pager, core.sshCommand, diff.external), so a setting not known to be
// harmless is not let through (#471). Setting names are not case sensitive.
func gitGlobalRuns(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-c" && i+1 < len(args):
			i++
			name, _, _ := strings.Cut(args[i], "=")
			if !gitHarmlessSettings[strings.ToLower(name)] {
				return "git -c " + name + " can name a program git runs"
			}
		case a == "--config-env" || strings.HasPrefix(a, "--config-env="):
			return "git --config-env can name a program git runs"
		case strings.HasPrefix(a, "--exec-path="):
			return "git --exec-path changes which programs git runs"
		case (a == "--git-dir" || a == "--work-tree" || a == "--namespace" || a == "-C") && i+1 < len(args):
			i++
		case strings.HasPrefix(a, "-"):
		default:
			return ""
		}
	}
	return ""
}

var gitReadSubs = setOf(`status log diff show ls-files ls-tree blame rev-parse rev-list describe grep shortlog whatchanged
cat-file for-each-ref name-rev merge-base show-ref ls-remote count-objects diff-tree diff-files diff-index version help
verify-commit verify-tag fsck annotate range-diff cherry --version`)

func gitReadOnly(args []string) bool {
	if gitGlobalRuns(args) != "" {
		return false
	}
	_, sub, rest := gitSplit(args)
	rest, unknown := gitLongOptions(sub, rest)
	if unknown != "" {
		return false
	}
	if gitWrites(sub, rest) != "" {
		return false
	}
	if sub == "" || gitReadSubs[sub] {
		return true
	}
	// The values of options are dropped first: --cleanup's value is not --list.
	rest = gitOptions(sub, rest)
	o := parseOpts(rest, "")
	switch sub {
	case "branch":
		if gitBranchChanges(rest) || gitBranchConfigures(rest) {
			return false
		}
		return len(o.operands) == 0 || o.has("l", "list", "a", "r", "v", "vv", "show-current", "contains")
	case "remote":
		f := firstOperand(rest)
		return f == "" || f == "show" || f == "get-url"
	case "tag":
		return len(o.operands) == 0 || o.has("l", "list")
	case "config":
		return !gitConfigWrites(rest)
	case "stash":
		f := parseStash(rest).sub
		return f == "list" || f == "show"
	case "reflog":
		f := firstOperand(rest)
		return f != "expire" && f != "delete"
	case "worktree":
		return firstOperand(rest) == "list"
	case "submodule":
		f := firstOperand(rest)
		return f == "" || f == "status" || f == "summary"
	}
	return false
}

// gitConfigReads are the options that make git config only read, and
// gitConfigOptions the others a read may carry, true when a value follows.
var (
	gitConfigReads   = setOf(`--get --get-all --get-regexp --get-urlmatch --get-color --get-colorbool --list -l`)
	gitConfigOptions = map[string]bool{"-f": true, "--file": true, "--blob": true, "--type": true,
		"--default": true, "--value": true, "--url": true, "--global": false, "--system": false, "--local": false,
		"--worktree": false, "--includes": false, "--no-includes": false, "--show-origin": false,
		"--show-scope": false, "--show-names": false, "--name-only": false, "--null": false, "-z": false,
		"--bool": false, "--int": false, "--bool-or-int": false, "--path": false, "--expiry-date": false,
		"--fixed-value": false, "--all": false, "--regexp": false}
)

// gitConfigWrites reports whether git config may change a setting. Only the
// forms known to read count as reading: a read option, the get and list
// subcommands, or a single key. As git does, it stops reading options at the
// first operand, so one that follows a key is a value; after get and list the
// rest cannot write. An option not listed, an abbreviation included, counts as
// writing.
func gitConfigWrites(rest []string) bool {
	if len(rest) > 0 && (rest[0] == "get" || rest[0] == "list") {
		return false
	}
	read := false
	var operands []string
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if len(a) < 2 || a[0] != '-' {
			operands = rest[i:]
			break
		}
		name, _, attached := strings.Cut(a, "=")
		takesValue, known := gitConfigOptions[name]
		switch {
		case gitConfigReads[name]:
			read = true
		case !known:
			return true
		case takesValue && !attached:
			i++
		}
	}
	switch {
	case read || len(operands) == 0:
		return false
	}
	return len(operands) > 1 || !strings.Contains(operands[0], ".")
}

// gitRemoteReplaces reports whether git remote replaces a remote's URLs or its
// list of tracked branches.
func gitRemoteReplaces(rest []string) bool {
	switch firstOperand(rest) {
	case "set-url":
		return true
	case "set-branches":
		return !slices.Contains(rest, "--add")
	}
	return false
}

// repoRoot finds the top of the repository a command run in from belongs to. Git
// takes its working folder from the system, which has followed every link, so
// the walk goes up from there: a link outside a repository to a folder inside
// it belongs to that repository, and a link inside one to another repository
// belongs to the other (#335). When the folder cannot be resolved (it does not
// exist yet), the walk goes up the folder as written.
func repoRoot(from string) string {
	if real, err := filepath.EvalSymlinks(from); err == nil {
		from = real
	}
	for d := from; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if d == "/" || d == "." {
			return ""
		}
	}
}

// gitChdir is the folder git moves to for "-C to" when it starts in dir. The system
// follows a link before the `..` after it, and Clean does not: `-C L/..` with L a
// link into a repository names the repository's root (#335). Resolve the path as
// written; when it does not exist yet, keep the lexical one. ruleGit, cleanDir and
// cd -P share it, so no git subcommand reads the folder differently from cd.
func gitChdir(c *call, dir, to string) string {
	if c.st != nil {
		// A link the line made or took away is not on disk to resolve.
		c.st.checkDotDot(dir, to, false)
	}
	if c.sc.wd != unknownWD {
		raw := to
		if !filepath.IsAbs(raw) {
			raw = dir + "/" + raw
		}
		if real, err := filepath.EvalSymlinks(raw); err == nil {
			return real
		}
		if c.st != nil {
			c.st.checkDotDot(dir, to, true) // the text is kept below
		}
	}
	if filepath.IsAbs(to) || dir == c.sc.wd {
		return absIn(c.sc, to)
	}
	return filepath.Join(dir, to)
}

// gitSafe names the -c options that keep a read-only git query from running
// anything configured in the repository.
var gitSafe = []string{"git", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "diff.external=", "--no-pager"}

// gitInitOverMoved asks for a git init that makes its repository where an earlier
// part of the line moved or removed one (mv .git old.git && git init). The new
// repository holds many files that nothing records as made, so undo cannot take it
// away to put the old one back: it fails on the directory that is not empty and
// leaves HEAD on the new repository's default branch (#469). Every operand is
// tried, since an option may take a value before the directory.
func (st *state) gitInitOverMoved(c *call, wd string, rest []string) {
	dirs := []string{wd}
	for _, a := range rest {
		if !strings.HasPrefix(a, "-") {
			dirs = append(dirs, c.abs(a))
		}
	}
	for _, d := range dirs {
		if st.virt.wasRemoved(filepath.Join(d, ".git")) {
			st.unrec(c, "git init makes a new repository where an earlier part of the line moved or removed one, and undo cannot take the new one away to put the old one back")
			return
		}
	}
}

var gitLocalSafe = setOf(`add commit fetch init clone stash tag remote config notes worktree submodule branch switch push`)

func ruleGit(st *state, c *call) {
	if !st.needArgs(c) {
		return
	}
	dirOpt, sub, rest, retargets := gitGlobal(c.args)
	if retargets && sub != "" && !gitReadSubs[sub] {
		// --git-dir, --work-tree and the like name a repository the analysis does
		// not follow, so what the command resets or removes is not known (#401).
		st.opaque(c, "git names its repository with an option the analysis does not follow")
		return
	}
	wd := c.sc.wd
	if dirOpt != "" {
		if sub != "" && !gitReadSubs[sub] {
			st.gitDirThroughLine(c, dirOpt)
		}
		wd = gitChdir(c, wd, dirOpt)
	}
	root := repoRoot(wd)
	// git's operands are joined to the folder as text below and in the previews.
	for _, a := range rest {
		st.checkDotDot(wd, a, true)
	}
	// git takes any unique prefix of a long option, so write each in full before
	// the rules below match names; one that cannot be resolved is asked about.
	rest, unknown := gitLongOptions(sub, rest)
	if unknown != "" {
		st.unresolved(c, "git "+sub+" with "+unknown+", which is not modelled")
		return
	}
	o := parseOpts(rest, "")
	if why := gitWrites(sub, rest); why != "" {
		st.opaque(c, why)
		return
	}
	if why := gitGlobalRuns(c.args); why != "" {
		st.opaque(c, why)
		return
	}
	switch sub {
	case "init":
		st.gitInitOverMoved(c, wd, rest)
		st.gitInit(c, wd, rest)
	case "reset":
		// git takes the last mode named, so the mode is read in order, not by
		// asking whether a flag is somewhere on the line (#464).
		mode := resetMode(rest)
		if root == "" && mode != "hard" {
			return
		}
		if mode == "keep" || mode == "merge" {
			st.unrec(c, "git reset --keep and --merge rewrite the working tree and are not modelled")
			return
		}
		if mode != "hard" {
			st.gitResetRefs(c, wd, root, rest, o, mode)
			return
		}
		if st.gitRepoElsewhere(c, "git reset --hard overwrites") {
			return
		}
		// With no repository yet the line may still make one, so the line is
		// checked before this returns (#393).
		st.requireTrustedLine(c, "git reset --hard overwrites and removes")
		if root == "" {
			return
		}
		st.add(c, Effect{Kind: Meta, Path: root, Hint: "git-head"})
		// A hard reset also drops what is staged, which the working files alone
		// do not bring back.
		st.gitIndexWrite(c, wd)
		sc := c.sc.clone()
		sc.wd = wd
		cc := *c
		cc.sc = sc
		if out, ok := st.dryChecked(&cc, append(append([]string{}, gitSafe...), "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", "HEAD"), false); ok {
			for _, f := range bytes.Split(out, []byte{0}) {
				if len(f) == 0 {
					continue
				}
				st.gitWriteOver(c, root, filepath.Join(root, string(f)), true)
			}
		}
		st.gitBranchState(c, wd)
		// Reset to another commit also writes what that commit holds over a file
		// git does not track.
		if t := gitFirstTreeish(rest); t != "" {
			st.gitTargetWrites(c, wd, root, t, nil, false)
		}
	case "clean":
		st.gitClean(c, rest)
	case "checkout", "restore", "switch":
		if sub == "switch" && orphanOption(rest) {
			st.unrec(c, "git switch --orphan removes the tracked files from the tree and the index")
			return
		}
		// The tree is moved to the start point before tracking is set up. git tracks
		// when told to, and by itself for a new branch at a ref under refs/remotes/,
		// and fails there when the remotes do not say which of them fetches the ref.
		// The remotes are not read, so only a local branch is taken as trackable (#535).
		if sub != "restore" && root != "" {
			if nb := parseNewBranch(sub, rest); nb.start != "" && (nb.track || nb.name != "" && !o.has("no-track")) {
				full := st.fullRefName(c, root, nb.start)
				if strings.HasPrefix(full, "refs/remotes/") || nb.track && !strings.HasPrefix(full, "refs/heads/") {
					st.issue(IssueUnfollowed, c.src, "git may rewrite the files and then fail to set up tracking for this start point")
				}
			}
		}
		staged, worktree := o.has("staged"), o.has("worktree", "W")
		if sub == "restore" {
			staged = o.has("staged", "S")
		}
		if staged && !worktree {
			// Only the index changes, and it is put back from a copy.
			st.requireTrustedLine(c, "git restore --staged changes the index")
			if root != "" {
				st.gitIndexWrite(c, wd)
			}
			return
		}
		if root != "" {
			st.gitOddNames(c, wd, root, sub, rest)
		}
		if (sub == "checkout" && o.has("b", "B")) || (sub == "switch" && o.has("c", "C", "create", "force-create")) {
			forced := o.has("f", "force", "discard-changes")
			// A forced creation writes the starting point over the working tree
			// exactly as a forced switch to it does, so it asks wherever a forced
			// switch does: where git is pointed at another repository, and where the
			// line may still make one (#483).
			if forced {
				if st.gitRepoElsewhere(c, "git "+sub+" overwrites") {
					return
				}
				st.gitDirtyWrites(c, wd, nil)
			}
			if root == "" {
				return
			}
			// The name and starting point are read by option, not by position, so
			// that "checkout HEAD~1 -b nb" starts at HEAD~1. A line that reading by
			// position cannot follow stays unresolved: a name given in the option
			// itself (-bnb, --create=nb), a "--" (after which git switch still takes
			// a starting point) or a third word.
			nb := parseNewBranch(sub, rest)
			if _, _, separate := gitNewBranchOperands(rest); !separate {
				st.unresolved(c, "the branch name or its starting point could not be determined")
				return
			}
			start := nb.start
			if start == "" {
				start = "HEAD"
			}
			// ... over files git does not track and over changes it does. An unforced
			// one refuses over an untracked file, but not over an ignored one.
			if forced || nb.start != "" {
				st.gitTargetWrites(c, wd, root, start, nil, !forced)
			}
			st.gitNewBranch(c, root, nb.name, nb.start, nb.track, o.has("B", "C", "force-create"))
			// A create moves the tree as well when it is merged, or starts from a
			// commit other than the one checked out. Preview it as the switch it
			// also is. A forced one was previewed above.
			merged := o.has("m", "merge", "conflict")
			if !forced && (merged || nb.start != "") {
				st.gitDirtyWrites(c, wd, nil)
			}
			// A merge that conflicts leaves an index that git will not switch
			// back from, so the undo of the create would fail (#470).
			if !forced && merged && nb.start != "" {
				st.unrec(c, "git merges local edits into the new branch, and after a conflict undo cannot switch back")
			}
			return
		}
		// What the target commit writes over a file git does not track is not in
		// the list of what differs from HEAD, so it is read from the target.
		// The operand checkout reads as the commit is not also a path, even when a
		// file or folder has its name: counting it as one would narrow what is
		// saved to that name (#392).
		commit := ""
		if target, scope, ok := st.gitCheckoutTarget(c, root, sub, rest, wd, o); ok {
			ignoredOnly := len(scope) == 0 && !o.has("f", "force", "discard-changes")
			st.gitTargetWrites(c, wd, root, target, scope, ignoredOnly)
			// A lone operand of an unforced line may as well name paths (":/", "*"),
			// so it stays in the list below.
			if sub == "checkout" && !ignoredOnly {
				commit = target
			}
		}
		if root != "" && st.gitSourceWrites(c, wd, sub, rest) {
			return
		}
		// -m / --merge carries local edits into the target with a three-way merge,
		// so it rewrites a dirty file the switch changes just as -f does. git reads
		// --conflict=<style> as --merge (#470).
		forced := o.has("f", "force", "discard-changes", "m", "merge", "conflict")
		var paths []string
		_, operands, afterDash, _ := gitCheckoutOperands(sub, rest)
		// magicOnly is a name kept only because it looks like a pathspec: it is
		// not on disk, so what it matches is not known here, and it may name a
		// revision (":/c1", "HEAD^{/c}") that a forced checkout moves to (#402).
		magicOnly := false
		for _, a := range operands {
			if a == commit {
				commit = "" // once: a second operand of that name is a path
				continue
			}
			onDisk := st.exists(gitJoin(wd, a))
			if sub == "restore" || a == "." || onDisk {
				paths = append(paths, a)
			} else if gitPathspecMagic(a) {
				paths = append(paths, a)
				magicOnly = true
			}
		}
		paths = append(paths, afterDash...)
		if magicOnly && forced && sub == "checkout" {
			// It may be a revision rather than a pathspec, and then the forced
			// checkout rewrites the whole tree: preview all of it.
			paths = nil
		}
		if sub == "switch" || (sub == "checkout" && len(paths) == 0 && !forced) {
			if !forced {
				return
			}
			paths = nil
		} else if len(paths) == 0 && !forced {
			return
		}
		// No paths is a forced switch or checkout: it overwrites the whole tree,
		// wherever in it the command runs.
		if st.gitRepoElsewhere(c, "git "+sub+" overwrites") {
			return
		}
		st.gitDirtyWrites(c, wd, paths)
		if staged && worktree {
			st.gitIndexWrite(c, wd) // restore -S -W puts the index back as well
		}
	case "stash":
		a := parseStash(rest)
		switch f := a.sub; {
		case f == "list" || f == "show":
		case f == "drop" || f == "clear":
			st.unrec(c, "git stash "+f+" discards saved work")
		case f == "push" || f == "save":
			if a.untracked {
				st.unrec(c, "git stash with untracked files removes files git does not track")
			} else if a.fromFile {
				st.unrec(c, "git stash reads its pathspec from a file")
			} else if !st.gitRepoElsewhere(c, "git stash takes") {
				paths := a.paths
				if f == "save" {
					paths = nil // the rest of git stash save is the message
				}
				// Only a stash that is made can be dropped: with nothing tracked to
				// save git makes none, and a drop would take an older one.
				if n, ok := st.gitDirtyWrites(c, wd, paths); ok && n > 0 && root != "" {
					// The stash entry is a ref the working-tree capture does not cover.
					st.an.States = append(st.an.States, StateChange{Subject: "git:stash", Change: "git stash",
						Inverse: [][]string{{"git", "-C", root, "stash", "drop"}}, Source: c.src})
				}
			}
		default:
			st.unrec(c, "git stash "+f+" rewrites the working tree from the stash")
		}
	case "add", "stage":
		// Only the index changes (the objects it adds are new files in the object
		// store); it is put back from a copy, like a mixed reset.
		if gitDryRun(rest) {
			return
		}
		if !st.gitIndexRepo(c, dirOpt, wd, root, "git add changes the index") {
			return
		}
		st.requireTrustedLine(c, "git add changes the index")
		st.gitIndexWrite(c, wd)
	case "rm":
		if o.has("cached") {
			if gitDryRun(rest) {
				return
			}
			if !st.gitIndexRepo(c, dirOpt, wd, root, "git rm --cached changes the index") {
				return
			}
			st.requireTrustedLine(c, "git rm --cached changes the index")
			st.gitIndexWrite(c, wd)
			return
		}
		// A repository named by the environment is not the one around the folder,
		// so the files it removes are not the ones that exist here (#482).
		if st.gitRepoElsewhere(c, "git rm removes") {
			return
		}
		st.gitRm(c, wd, root, o.operands)
	case "mv":
		if st.gitRepoElsewhere(c, "git mv overwrites") {
			return
		}
		sub := *c
		sub.args = rest
		if dirOpt != "" {
			// git moves in the folder -C names, not in the one the line is in.
			sc := c.sc.clone()
			sc.wd = wd
			sub.sc = sc
		}
		ruleMv(st, &sub)
		// Git also renames the entry in the index, which the move alone does not put back.
		if gitDryRun(rest) {
			return
		}
		if !st.gitIndexRepo(c, dirOpt, wd, root, "git mv changes the index") {
			return
		}
		st.requireTrustedLine(c, "git mv changes the index")
		st.gitIndexWrite(c, wd)
	case "push":
		if o.has("f", "force", "force-with-lease", "delete", "d", "mirror", "prune") {
			st.unrec(c, "git push rewrites or deletes remote history")
		}
	case "pull", "merge", "rebase", "cherry-pick", "revert", "am", "apply", "filter-branch", "gc", "prune", "update-ref", "replace", "bisect":
		st.unrec(c, "git "+sub+" rewrites history or the working tree and is not modelled")
	default:
		if gitLocalSafe[sub] {
			rest := gitOptions(sub, rest)
			if sub == "branch" && gitBranchConfigures(rest) {
				st.opaque(c, "git branch edits a branch's settings")
			}
			if sub == "branch" && gitBranchChanges(rest) {
				st.unrec(c, "git branch removes or renames a branch")
			}
			if sub == "tag" && (hasShort(rest, "d") || hasLong(rest, "delete")) {
				st.unrec(c, "git tag removes a tag")
			}
			if sub == "stash" && (stashSub(rest) == "drop" || stashSub(rest) == "clear") {
				st.unrec(c, "git stash drop discards saved work")
			}
			if sub == "config" && gitConfigWrites(rest) {
				st.unrec(c, "git config changes a setting, and the old value is not kept")
			}
			if sub == "remote" && gitRemoteReplaces(rest) {
				st.unrec(c, "git remote replaces a remote's settings, and the old value is not kept")
			}
			if sub == "remote" && (firstOperand(rest) == "remove" || firstOperand(rest) == "rm") {
				st.unrec(c, "git remote remove discards configuration")
			}
			return
		}
		st.opaque(c, "git "+sub+" is not modelled")
	}
}

// gitPathspecMagic says whether a name given to git checkout without "--" can
// only be a pathspec: a glob or a magic prefix such as ":/" or ":(top)". A name
// that exists is kept without this. One that does not and has none of these
// characters may be a branch (a branch name cannot hold any of them), which
// overwrites nothing without -f, so it is left out (#335).
func gitPathspecMagic(a string) bool {
	return strings.ContainsAny(a, `*?[\:`)
}

// gitDirtyWrites adds a write for every tracked file under paths that differs from
// HEAD: those are the files a checkout, restore, or stash would overwrite. Paths
// are read from wd, as git reads them; none means the whole working tree. It returns
// how many files differ (a deleted one counts) and false when the list failed. The names
// come back relative to the top of the tree, not to wd, so that a pathspec which
// reaches outside wd (":/") loses nothing.
func (st *state) gitDirtyWrites(c *call, wd string, paths []string) (int, bool) {
	return st.gitRevWrites(c, wd, "HEAD", paths, false)
}

// gitRevWrites records what a command that puts the files of rev (HEAD, or the
// commit a checkout or restore names) into the working tree rewrites: every file
// under paths whose bytes differ from rev's. With fromRev, a file the tree lacks is
// created, which undo removes again.
func (st *state) gitRevWrites(c *call, wd, rev string, paths []string, fromRev bool) (int, bool) {
	sc := c.sc.clone()
	sc.wd = wd
	cc := *c
	cc.sc = sc
	git := func(paths []string, args ...string) ([]byte, bool) {
		return st.dryChecked(&cc, append(append(append([]string{}, gitSafe...), args...), paths...), false)
	}
	st.requireTrustedLine(c, "git puts back")
	if repoRoot(wd) == "" {
		// No repository yet: there are no tracked files to overwrite. A failing
		// rev-parse here is the answer, not a listing that stopped part way.
		return 0, true
	}
	top, ok := git(nil, "rev-parse", "--show-toplevel")
	if !ok {
		return 0, false
	}
	root := strings.TrimSuffix(string(top), "\n")
	if root == "" {
		return 0, false
	}
	// --no-renames: with rename detection a file moved away from a path is listed
	// under its new name only, and what was put back at the old path is not kept.
	out, ok := git(paths, "diff", "--name-only", "-z", "--no-renames", "--no-relative", "--no-ext-diff", "--no-textconv", rev, "--")
	if !ok {
		return 0, false
	}
	n := 0
	for _, f := range bytes.Split(out, []byte{0}) {
		if len(f) > 0 {
			n++
			st.gitWriteOver(c, root, filepath.Join(root, string(f)), fromRev)
		}
	}
	return n, true
}

// gitFirstTreeish is the first operand of a reset line that names a commit, as
// the "-" of a switch or checkout names the branch before. Options are skipped.
func gitFirstTreeish(rest []string) string {
	for _, a := range rest {
		switch {
		case a == "--":
			return ""
		case a == "-":
			return "@{-1}"
		case strings.HasPrefix(a, "-"):
		default:
			return a
		}
	}
	return ""
}

// gitCheckoutTarget reads which commit a checkout, switch or restore line puts in
// the working tree, and which paths of it. A switch or checkout that forces, and
// any form that names paths, writes over what is in its way with no refusal. An
// unforced switch refuses when an untracked file is in the way, unless git ignores
// that file: it is overwritten (--overwrite-ignore is the default), so the caller
// reads the ignored files for it. ok is false when the line takes nothing from another commit.
func (st *state) gitCheckoutTarget(c *call, root, sub string, rest []string, wd string, o optSet) (target string, paths []string, ok bool) {
	po, before, after, dashed := gitCheckoutOperands(sub, rest)
	if sub == "restore" {
		// git takes the source named last, and the parsed options no longer say
		// which that was when both spellings are given.
		s, short := po.flags["s"]
		long, spelled := po.flags["source"]
		if short && spelled && s != long {
			st.unresolved(c, "git restore is given two sources, "+s+" and "+long)
			return "", nil, false
		}
		target, _ = po.val("s", "source")
		if po.has("pathspec-from-file") {
			// The paths are in a file: none can be named, which is the whole tree.
			return target, nil, target != ""
		}
		return target, append(before, after...), target != ""
	}
	if len(before) == 0 {
		return "", nil, false
	}
	first := before[0]
	scope := append(before[1:], after...)
	if first == "." {
		return "", nil, false // a path of the index, not another commit
	}
	// switch takes no path, and neither does checkout before "--". A checkout
	// without one reads a name that a file or folder also has as the commit when
	// git resolves it to one (#392).
	if sub == "checkout" && !dashed && first != "@{-1}" && st.exists(filepath.Join(wd, first)) {
		st.requireTrustedLine(c, "git puts back")
		if isCommit, answered := st.gitRevOK(c, wd, first, "tree"); answered && !isCommit {
			return "", nil, false
		}
	}
	return first, scope, true
}

// gitCheckoutOperands splits the arguments of a checkout, switch or restore line
// the way git reads them: options, including the flags of a cluster such as
// "-qs other" and the value an option takes, come out of the operands before the
// "--"; what follows the "--" is only paths. To checkout and switch, a "-" that
// is the first operand names the previous branch; any other "-", and every one to
// restore, is a file of that name.
func gitCheckoutOperands(sub string, rest []string) (po optSet, before, after []string, dashed bool) {
	head := rest
	if i := slices.Index(rest, "--"); i >= 0 {
		head, after, dashed = rest[:i], rest[i+1:], true
	}
	short, long := "", []string{"conflict", "pathspec-from-file"}
	if sub == "restore" {
		short, long = "s", append(long, "source")
	}
	po = parseOpts(head, short, long...)
	before = slices.Clone(po.operands)
	if sub != "restore" && len(before) > 0 && before[0] == "-" {
		before[0] = "@{-1}"
	}
	return po, before, after, dashed
}

// gitBranchAndTag reports whether name is both a branch and a tag of the repository.
// A resolver that exits non-zero is not an error (runner.go), so a name that is
// not a ref answers with nothing.
func (st *state) gitBranchAndTag(c *call, root, name string) bool {
	if name == "" || strings.HasPrefix(name, "-") {
		return false
	}
	sc := c.sc.clone()
	sc.wd = root
	cc := *c
	cc.sc = sc
	has := func(ref string) bool {
		out, ok := st.dry(&cc, append(append([]string{}, gitSafe...), "rev-parse", "--verify", "--quiet", ref+"^{tree}"))
		return ok && len(bytes.TrimSpace(out)) != 0
	}
	return has("refs/heads/"+name) && has("refs/tags/"+name)
}

// gitJoin is p as an absolute path: p itself when it is one, else under wd.
func gitJoin(wd, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(wd, p)
}

// gitTargetWrites adds a write for each file the target commit holds, within
// paths (none means all of it), that git does not track now and that exists:
// the working tree has it as an untracked or an ignored file, or has a file where
// the commit needs a folder. A directory where the commit has a file cannot be
// saved, so the line is not resolved. A target that cannot be listed is not
// resolved either, so the line asks.
//
// ignoredOnly is for a switch or checkout that does not force: git refuses over
// an untracked file that is not ignored and changes nothing, so only the files
// git ignores are in the way. A target that is no commit is a path, which writes
// nothing from another commit, or a name git makes a branch of from the remote
// branch of that name, which is then the commit read.
func (st *state) gitTargetWrites(c *call, wd, root, target string, paths []string, ignoredOnly bool) {
	sc := c.sc.clone()
	sc.wd = root
	cc := *c
	cc.sc = sc
	st.requireTrustedLine(c, "git puts back")
	// A resolver that exits non-zero is not an error (runner.go), so a name that is
	// no commit would list as an empty tree. It is told apart by its own answer.
	// The name is resolved before its tree is read: ^{tree} written after
	// :/message becomes part of the message searched for (#402).
	id, answered := st.gitResolve(c, wd, target, "tree")
	if !answered {
		return
	}
	if id == "" {
		// A...B is the merge base of the two: git reads it, rev-parse does not
		// answer with one name for it, and no branch holds its files. So it asks
		// for an unforced line too, which overwrites an ignored file (#470).
		if !ignoredOnly || strings.Contains(target, "...") {
			st.unresolved(c, "the commit being put back, "+target+", cannot be read")
			return
		}
		// No branch name holds these, and for-each-ref would read them as a
		// pattern over every branch.
		if strings.ContainsAny(target, `*?[\`) {
			return
		}
		// Which remote git takes depends on its configuration, so every branch of
		// the name is read: more is saved, never less.
		for _, ref := range st.gitRemoteBranches(c, &cc, target) {
			st.gitTargetWrites(c, wd, root, ref, paths, ignoredOnly)
		}
		return
	}
	tree, ok := st.dry(&cc, append(append([]string{}, gitSafe...), "ls-tree", "-r", "-z", "--name-only", "--full-tree", id))
	if !ok {
		return
	}
	idx, ok := st.dry(&cc, append(append([]string{}, gitSafe...), "ls-files", "-z"))
	if !ok {
		return
	}
	tracked := map[string]bool{}
	for _, f := range bytes.Split(idx, []byte{0}) {
		tracked[string(f)] = true
	}
	// The files git ignores. A folder that is all ignored is listed once, with a
	// slash, instead of file by file.
	var ignored map[string]bool
	var ignoredDirs []string
	if ignoredOnly {
		out, ok := st.dry(&cc, append(append([]string{}, gitSafe...), "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory"))
		if !ok {
			return
		}
		ignored = map[string]bool{}
		for _, name := range bytes.Split(out, []byte{0}) {
			f := string(name)
			if f == "" {
				continue
			}
			if strings.HasSuffix(f, "/") {
				ignoredDirs = append(ignoredDirs, f)
				f = strings.TrimSuffix(f, "/")
			}
			// The folders that hold it are in the way too: git removes one of
			// them whole to put a file of its name there.
			ignored[f] = true
			for d := filepath.Dir(f); d != "." && d != "/"; d = filepath.Dir(d) {
				ignored[d] = true
			}
		}
	}
	isIgnored := func(f string) bool {
		if ignored[f] {
			return true
		}
		for _, d := range ignoredDirs {
			if strings.HasPrefix(f, d) || f+"/" == d {
				return true
			}
		}
		return false
	}
	var scope []string // names relative to the top of the tree
	for _, p := range paths {
		rel, err := filepath.Rel(root, filepath.Join(wd, p))
		if err != nil || strings.HasPrefix(rel, "..") || strings.HasPrefix(p, ":") || strings.ContainsAny(p, "*?[\\") || rel == "." {
			scope = nil // a pathspec read as wide as it can be: the whole tree
			break
		}
		scope = append(scope, rel)
	}
	inScope := func(f string) bool {
		if len(scope) == 0 {
			return true
		}
		for _, s := range scope {
			if f == s || strings.HasPrefix(f, s+"/") {
				return true
			}
		}
		return false
	}
	cleared := map[string]bool{} // what git takes away to make a folder
	linked := false
	for _, name := range bytes.Split(tree, []byte{0}) {
		f := string(name)
		if f == "" || tracked[f] || !inScope(f) {
			continue
		}
		p := filepath.Join(root, f)
		if st.linkAbove(root, p) {
			// git puts a folder where the link is, and everything at p is read
			// through the link, so the link would be lost unseen (#533).
			if !linked {
				st.unresolved(c, "a link is where the commit being checked out has a folder")
				linked = true
			}
			continue
		}
		if fi, there := st.lstat(p); there {
			if ignoredOnly && !isIgnored(f) {
				continue
			}
			if fi.IsDir() {
				st.unresolved(c, "a folder is where the commit being checked out has a file")
				continue
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				// Undo saves a link to a file with the file it points at; a link to a
				// folder or to nothing it cannot save, and the commit's file replaces it.
				if ti, err := os.Stat(p); err != nil || !ti.Mode().IsRegular() {
					st.unresolved(c, "a link that is not to a file is where the commit being checked out has a file")
					continue
				}
			}
			st.add(c, Effect{Kind: Write, Path: p})
			continue
		}
		for d := filepath.Dir(p); d != root && strings.HasPrefix(d, root); d = filepath.Dir(d) {
			// git removes the file to make the folder, so undo has to take the
			// folder away again as well as put the file back (#392). Every file
			// the commit has under it is listed: one left out keeps the folder
			// there (#533). The first removes the file from view, so the rest
			// know it by cleared.
			if cleared[d] {
				st.add(c, Effect{Kind: Create, Path: p})
				break
			}
			if fi, there := st.lstat(d); there && !fi.IsDir() && (!ignoredOnly || isIgnored(strings.TrimPrefix(d, root+"/"))) {
				st.gitWriteOver(c, root, p, true)
				cleared[d] = true
				break
			}
		}
	}
}

// linkAbove reports whether a folder between root and p is a link.
func (st *state) linkAbove(root, p string) bool {
	for d := filepath.Dir(p); d != root && strings.HasPrefix(d, root); d = filepath.Dir(d) {
		if fi, there := st.lstat(d); there && fi.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

// gitNewBranchOperands reads the new branch's name and its starting point from the
// arguments of a checkout -b or switch -c line. The name is the argument that
// follows the option that creates (-b, -B, -c, -C, --create, --force-create),
// wherever that option stands among the others; the starting point is the one
// operand left, or HEAD. ok is false when the name is not a separate argument:
// git reads "-bnb" and "--create=nb" as a name given in the option itself, which
// leaves the operands shifted by one, so the line is not resolved.
func gitNewBranchOperands(rest []string) (name, start string, ok bool) {
	var ops []string
	named := false
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case a == "--":
			return "", "", false // paths after a creation: not a form this reads
		case strings.HasPrefix(a, "--"):
			n, _, has := strings.Cut(a[2:], "=")
			if n != "create" && n != "force-create" {
				continue
			}
			if has || named || i+1 >= len(rest) {
				return "", "", false
			}
			i++
			name, named = rest[i], true
		case strings.HasPrefix(a, "-") && len(a) > 1:
			// Short options. b, B, c and C take the name: it follows as an argument
			// only when the first such letter ends the cluster; otherwise the rest of
			// the cluster is the name (-bnb names the branch "nb").
			j := strings.IndexAny(a, "bBcC")
			if j < 0 {
				continue
			}
			if j != len(a)-1 || named || i+1 >= len(rest) {
				return "", "", false
			}
			i++
			name, named = rest[i], true
		default:
			ops = append(ops, a)
		}
	}
	switch {
	case !named || strings.HasPrefix(name, "-"):
		return "", "", false
	case len(ops) == 0:
		return name, "HEAD", true
	case len(ops) == 1:
		return name, ops[0], true
	}
	return "", "", false
}

// gitWriteOver records what git writing the tracked file p replaces. A file there
// is overwritten, and a copy is kept. A folder there is replaced by the file, and the
// folder, untracked contents and all, is kept. A file standing where a parent folder
// of p must be is replaced by that folder, and is kept. With create, a path the tree
// lacks is made, which undo removes again.
func (st *state) gitWriteOver(c *call, root, p string, create bool) {
	for d := filepath.Dir(p); d != root && strings.HasPrefix(d, root+string(filepath.Separator)); d = filepath.Dir(d) {
		if fi, ok := st.lstat(d); ok && !fi.IsDir() {
			st.add(c, Effect{Kind: Remove, Path: d})
		}
	}
	switch fi, ok := st.lstat(p); {
	case ok && fi.IsDir():
		st.add(c, Effect{Kind: Remove, Path: p})
	case ok:
		st.add(c, Effect{Kind: Write, Path: p})
	case create:
		st.add(c, Effect{Kind: Create, Path: p})
	}
}

// gitDir is the absolute git directory of the repository wd is in, "" when it cannot be read.
func (st *state) gitDir(c *call, wd string) string {
	sc := c.sc.clone()
	sc.wd = wd
	cc := *c
	cc.sc = sc
	out, ok := st.dryChecked(&cc, append(append([]string{}, gitSafe...), "rev-parse", "--absolute-git-dir"), false)
	if !ok {
		return ""
	}
	return strings.TrimSuffix(string(out), "\n")
}

// gitIndexWrite records that a command rewrites the index, which undo restores
// from a copy of the file.
func (st *state) gitIndexWrite(c *call, wd string) {
	// An index in another repository than the one found here is not copied (#393).
	if st.gitRepoElsewhere(c, "git changes the index of") {
		return
	}
	if d := st.gitDir(c, wd); d != "" {
		if p := filepath.Join(d, "index"); st.exists(p) {
			st.add(c, Effect{Kind: Write, Path: p})
		}
	}
}

// gitBranchStateFiles are the files git keeps while a merge, a squash, a cherry-pick
// or a revert is half done. A reset with no paths removes them.
var gitBranchStateFiles = []string{"MERGE_HEAD", "MERGE_MSG", "MERGE_MODE", "MERGE_RR", "AUTO_MERGE", "SQUASH_MSG", "CHERRY_PICK_HEAD", "REVERT_HEAD"}

// gitBranchState records that a reset with no paths removes the state of an unfinished
// merge (git's remove_branch_state), and keeps a copy of each file for undo (#464). A
// cherry-pick or revert of several commits keeps its place in a folder, and a reset may
// end it: that is not kept, so the line asks.
func (st *state) gitBranchState(c *call, wd string) {
	d := st.gitDir(c, wd)
	if d == "" {
		return
	}
	for _, f := range gitBranchStateFiles {
		if p := filepath.Join(d, f); st.exists(p) {
			st.add(c, Effect{Kind: Write, Path: p})
		}
	}
	if st.exists(filepath.Join(d, "sequencer")) {
		st.unrec(c, "git reset may end a cherry-pick or revert that is in progress, and its place is not kept")
	}
}

// resetMode is the mode git reset runs in: the last of --soft, --mixed, --hard, --merge
// and --keep on the line (git takes the last one), "mixed" when none is named. An
// abbreviation counts when it names only one of them.
func resetMode(args []string) string {
	mode := "mixed"
	for _, a := range args {
		if a == "--" {
			break
		}
		name, ok := strings.CutPrefix(a, "--")
		if !ok || name == "" {
			continue
		}
		var hit []string
		for _, m := range []string{"soft", "mixed", "hard", "merge", "keep"} {
			if strings.HasPrefix(m, name) {
				hit = append(hit, m)
			}
		}
		if len(hit) == 1 {
			mode = hit[0]
		}
	}
	return mode
}

// gitRevOK reports whether git resolves name to an object of the given type
// (commit or tree). A name that does not resolve is a path, or a command that fails.
func (st *state) gitRevOK(c *call, wd, name, typ string) (ok, answered bool) {
	sha, answered := st.gitResolve(c, wd, name, typ)
	return sha != "", answered
}

// gitResolve names the object name stands for as a full hash, "" when it is not one of
// the given type. The name is resolved first and the type read from the object: a name
// such as :/message or HEAD~1:folder is a search or a path inside a revision, and
// appending ^{type} to it changes what it asks for. A lone - is the branch before this one.
func (st *state) gitResolve(c *call, wd, name, typ string) (sha string, answered bool) {
	if name == "-" {
		name = "@{-1}"
	}
	if name == "" || strings.HasPrefix(name, "-") {
		return "", true
	}
	sc := c.sc.clone()
	sc.wd = wd
	cc := *c
	cc.sc = sc
	rp := func(arg string) (string, bool) {
		out, got := st.dryChecked(&cc, append(append([]string{}, gitSafe...), "rev-parse", "--verify", "--quiet", arg), false, "1")
		return strings.TrimSpace(string(out)), got
	}
	obj, got := rp(name)
	if !got || obj == "" {
		return "", got
	}
	peeled, got := rp(obj + "^{" + typ + "}")
	return peeled, got
}

// gitResetRefs handles git reset without --hard. It moves the branch when it names
// one commit and no paths, and a mixed or path reset rewrites the index. The branch
// is put back by a soft reset to the commit it was on, the index from a copy.
func (st *state) gitResetRefs(c *call, wd, root string, rest []string, o optSet, mode string) {
	st.requireTrustedLine(c, "git reset changes the index")
	before, after := rest, []string(nil)
	if i := slices.Index(rest, "--"); i >= 0 {
		before, after = rest[:i], rest[i+1:]
	}
	ops := parseOpts(before, "").operands
	target, noPaths := "", len(after) == 0 && !o.has("patch", "p", "pathspec-from-file")
	switch {
	case !noPaths:
	case len(ops) == 1:
		var answered bool
		if target, answered = st.gitResolve(c, wd, ops[0], "commit"); !answered {
			return
		}
		noPaths = target != "" // otherwise the operand is a path
	case len(ops) > 1:
		noPaths = false
	}
	if mode != "soft" {
		st.gitIndexWrite(c, wd)
	}
	if noPaths {
		st.gitBranchState(c, wd)
	}
	if target == "" {
		return
	}
	sc := c.sc.clone()
	sc.wd = wd
	cc := *c
	cc.sc = sc
	head, ok := st.dryChecked(&cc, append(append([]string{}, gitSafe...), "rev-parse", "HEAD"), false)
	if !ok {
		return
	}
	sha := strings.TrimSpace(string(head))
	// A reset to the commit already checked out moves nothing, so there is nothing to put back.
	if target == sha {
		return
	}
	st.an.States = append(st.an.States, StateChange{Subject: "git:head", Change: "git reset moves the current branch",
		Inverse: [][]string{{"git", "-C", root, "reset", "--soft", sha}}, Source: c.src})
}

// gitSourceWrites handles git checkout REV -- PATHS, git checkout REV PATHS and git
// restore --source=REV PATHS, which rewrite the files under PATHS from REV whether or
// not they differ from HEAD, and the index with them. It reports whether the line was one.
func (st *state) gitSourceWrites(c *call, wd, sub string, rest []string) bool {
	var rev string
	var paths []string
	switch sub {
	case "restore":
		po := parseOpts(rest, "s", "source")
		for _, k := range []string{"source", "s"} {
			if v, ok := po.flags[k]; ok {
				rev = v
			}
		}
		if rev == "" || po.has("patch", "p") {
			return false
		}
		paths = po.operands
	case "checkout":
		// The value of --conflict is not an operand: read as one, it made the
		// commit before it look like the source of a path (#470).
		po, ops, after, dash := gitCheckoutOperands(sub, rest)
		if po.has("patch", "p") || len(ops) == 0 {
			return false
		}
		rev = ops[0]
		if dash {
			paths = append(append([]string{}, ops[1:]...), after...)
		} else {
			paths = ops[1:]
		}
	default:
		return false
	}
	if len(paths) == 0 {
		return false
	}
	tree, answered := st.gitResolve(c, wd, rev, "tree")
	if !answered || tree == "" {
		return !answered
	}
	st.requireTrustedLine(c, "git puts back")
	st.gitRevWrites(c, wd, tree, paths, true)
	st.gitIndexWrite(c, wd)
	return true
}

// gitRm records what git rm takes: each file the operands name, whether as a path or as
// a pathspec (a glob, the :/ form), and the index entry of each, which git rm drops too.
// The file goes to the trash. The entry is put back by update-index from the blob the
// index holds, so a staged change that differs from the working file comes back as
// well. An entry git cannot name one blob for (an unmerged path) asks.
func (st *state) gitRm(c *call, wd, root string, operands []string) {
	removed := map[string]bool{}
	for _, op := range operands {
		if p := filepath.Join(wd, op); st.exists(p) {
			st.add(c, Effect{Kind: Remove, Path: p})
			removed[p] = true
		}
	}
	if root == "" || len(operands) == 0 {
		return
	}
	sc := c.sc.clone()
	sc.wd = wd
	cc := *c
	cc.sc = sc
	argv := append(append([]string{}, gitSafe...), "ls-files", "-s", "-z", "--full-name", "--")
	out, ok := st.dryChecked(&cc, append(argv, operands...), false)
	if !ok {
		return
	}
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		meta, name, found := strings.Cut(string(rec), "\t")
		f := strings.Fields(meta)
		if !found || len(f) != 3 {
			st.unresolved(c, "could not read an index entry that git rm removes")
			return
		}
		if f[2] != "0" {
			st.unrec(c, "git rm removes the unmerged path "+name+", and its conflict stages are not kept")
			return
		}
		p := filepath.Join(root, name)
		if !removed[p] && !insideAny(p, removed) && st.exists(p) {
			st.add(c, Effect{Kind: Remove, Path: p})
			removed[p] = true
		}
		st.an.States = append(st.an.States, StateChange{Subject: "git:index:" + name, Change: "git rm drops the index entry of " + name,
			Inverse: [][]string{{"git", "-C", root, "update-index", "--add", "--cacheinfo", f[0] + "," + f[1] + "," + name}}, Source: c.src})
	}
}

// insideAny reports whether p lies inside one of the paths in set.
func insideAny(p string, set map[string]bool) bool {
	for d := range set {
		if strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}

// gitNewBranch records that a command creates a branch and switches to it. The undo
// switches back and deletes the branch, which is safe because it holds no commits of
// its own yet. Forcing onto an existing branch moves it, which this does not undo.
// A create of a name that is already a branch is one git refuses, so its undo must
// not delete that branch (#409).
func (st *state) gitNewBranch(c *call, root, name, start string, track, force bool) {
	if name == "" {
		st.unresolved(c, "the branch name could not be determined")
		return
	}
	// A ref name cannot contain "@{", so a name that does is not a name: git expands
	// it (@{-1} is the branch before this one), at the create and again at the undo,
	// when the recorded deletion would take whatever branch that is then (#414).
	if strings.Contains(name, "@{") {
		st.unrec(c, "the branch name is a revision expression that git expands, not a literal name")
		return
	}
	if track && start != "" && !st.isBranchName(c, root, start) {
		// git moves the index and the work tree to the start point and only then
		// finds that it cannot set up tracking, so the line fails with the tree
		// already rewritten and nothing for undo to put back.
		st.unrec(c, "git checkout --track at a start point that is not a branch rewrites the files and then fails")
		return
	}
	if force {
		st.unrec(c, "git resets an existing branch to a new starting point")
		return
	}
	// The branch is looked for in the repository as it is before the line runs, and
	// the line may run in another one, or remove the branch first and then create
	// one over an edited tree. So an existing name is not a create that can be
	// undone, and not one that does nothing either: it asks and records no inverse.
	if out, err := st.readOnly(c, []string{"git", "-C", root, "rev-parse", "--verify", "-q", "refs/heads/" + name}); err == nil && strings.TrimSpace(string(out)) != "" {
		st.unrec(c, "git creates a branch of a name that already exists, or one in another repository")
		return
	}
	prev, err := st.readOnly(c, []string{"git", "-C", root, "symbolic-ref", "--short", "-q", "HEAD"})
	from := strings.TrimSpace(string(prev))
	if err != nil || from == "" {
		out, err2 := st.readOnly(c, []string{"git", "-C", root, "rev-parse", "HEAD"})
		if err2 != nil || strings.TrimSpace(string(out)) == "" {
			st.unresolved(c, "could not read the current branch")
			return
		}
		from = strings.TrimSpace(string(out))
	}
	st.an.States = append(st.an.States, StateChange{Subject: "git:branch:" + name, Change: "git creates branch " + name,
		Inverse: [][]string{{"git", "-C", root, "checkout", "-q", from}, deleteBranchIfThere(root, name)}, Source: c.src})
}

// deleteBranchIfThere is the undo of a branch create. The create can still be
// refused when the line runs, for a reason the analysis does not tell beforehand,
// and then there is no branch: the inverse does nothing instead of failing the undo.
func deleteBranchIfThere(root, name string) []string {
	return []string{"sh", "-c", `if git -C "$1" rev-parse --verify -q "refs/heads/$2" >/dev/null; then git -C "$1" branch -D -- "$2"; fi`, "sh", root, name}
}

// newBranch is what a branch-creating git checkout or switch names: the new branch,
// the start point after it, and whether the line asks git to set up tracking.
type newBranch struct {
	name, start string
	track       bool
}

// parseNewBranch reads the branch name, the start point and the tracking request the
// way git's option parser does. The name is the value of -b or -B (checkout) or -c or
// -C (switch), given as the next word or attached (-bnb, -tbnb), or of --create or
// --force-create, given after an equals sign or as the next word. The start point is
// the first word that is not an option or a value. For --track (or an abbreviation) and
// --no-track the last one wins, and a short cluster holding t, ahead of the letter that
// takes the name, is --track. A word is never mistaken for a branch name because it
// comes first: git checkout HEAD~1 -b nb names nb and starts at HEAD~1.
func parseNewBranch(sub string, rest []string) newBranch {
	valued := "bB"
	if sub == "switch" {
		valued = "cC"
	}
	var nb newBranch
	named := false
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case a == "--":
			return nb
		case strings.HasPrefix(a, "--"):
			name, val, has := strings.Cut(a[2:], "=")
			switch {
			case sub == "switch" && ((len(name) >= 2 && strings.HasPrefix("create", name)) || (len(name) >= 7 && strings.HasPrefix("force-create", name))):
				if !has && i+1 < len(rest) {
					i++
					val = rest[i]
				}
				nb.name, named = val, true
			case name == "no-track" || (len(name) > 3 && strings.HasPrefix("no-track", name)):
				nb.track = false
			case len(name) >= 2 && strings.HasPrefix("track", name):
				nb.track = true
			}
		case len(a) > 1 && a[0] == '-':
			for j := 1; j < len(a); j++ {
				if a[j] == 't' {
					nb.track = true
				}
				if strings.IndexByte(valued, a[j]) >= 0 {
					val := a[j+1:]
					if val == "" && i+1 < len(rest) {
						i++
						val = rest[i]
					}
					nb.name, named = val, true
					break
				}
			}
		default:
			if nb.start == "" {
				nb.start = a
			}
		}
	}
	if !named {
		nb.name = ""
	}
	return nb
}

// isBranchName reports whether start names a local or remote-tracking branch the way
// git's tracking setup reads it: the full name it expands to has to be under
// refs/heads/ or refs/remotes/.
func (st *state) isBranchName(c *call, root, start string) bool {
	full := st.fullRefName(c, root, start)
	return strings.HasPrefix(full, "refs/heads/") || strings.HasPrefix(full, "refs/remotes/")
}

// fullRefName is the full name of the ref that name expands to, and "" when it is
// not a ref or cannot be asked. A revision expression (side~1, side^{commit},
// origin/side@{0}) names a commit and expands to nothing, so git refuses tracking
// there after it has rewritten the tree. rev-parse --symbolic-full-name prints the
// expansion only for a name that is a ref. A command that exits non-zero is not an
// error to the runner, so the answer is what it printed.
func (st *state) fullRefName(c *call, root, name string) string {
	out, err := st.readOnly(c, []string{"git", "-C", root, "rev-parse", "--verify", "-q", "--symbolic-full-name", name})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// stashSub is the subcommand of git stash: the first argument when it does not
// begin with a dash, and "" otherwise. A leading option makes git push, and an
// option such as -m takes the next word as its value, so that word is a message or
// a path, never a subcommand: git stash -m list pushes with the message "list".
// Git refuses a bare word after other options, and that is read as a push too,
// which asks and runs nothing.
func stashSub(rest []string) string {
	if len(rest) == 0 || strings.HasPrefix(rest[0], "-") {
		return ""
	}
	return rest[0]
}
