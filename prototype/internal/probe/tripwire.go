package probe

// The sign-in tripwire (#672). An arm that signs in with a plan leaves its
// token where the agent's own commands can reach it. This reads the strace
// record of one turn and says whether a process other than the tool went for
// it. It detects, after the fact, for one turn; it prevents nothing.
//
// The tool is a process identity, not a name: the process of the first
// successful execve of its path, and that process's threads. Everything else
// in the trace is a command, however it names itself, a second run of the
// tool's binary included.
//
// Not seen: a token taken from the environment a command inherits (no system
// call); one the tool hands over itself (its file tools, a local server, an
// MCP server it is told to call), except that a tool given a ToolOpens bound
// is caught reading its own copy again; a descriptor passed over a Unix
// socket; a connection opened by sendto with MSG_FASTOPEN; and, by host name,
// any connection at all, since the trace holds addresses. A call that failed
// is not reported: an open that was refused read nothing.

import (
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// tripwireCalls are the system calls the check reads.
const tripwireCalls = "execve,execveat,clone,clone3,fork,vfork,chdir,fchdir," +
	"open,openat,openat2,creat,open_by_handle_at,pidfd_getfd," +
	"rename,renameat,renameat2,link,linkat,symlink,symlinkat," +
	"connect,process_vm_readv,io_uring_setup"

// TripwireStrace are the strace options a trace must be recorded with for
// Tripwire to read it. -y gives the file a descriptor really names, however
// the path was spelled; --decode-pids=pidns gives the process identifiers of
// a sandbox's own namespace as strace's; --seccomp-bpf stops the program
// only at the calls listed. io_uring opens files without any of them, so it
// is refused as if the kernel had none.
func TripwireStrace() []string {
	return []string{"-f", "--seccomp-bpf", "-qq", "-s", "256", "-y", "--decode-pids=pidns",
		"-e", "trace=" + tripwireCalls, "-e", "signal=none",
		"-e", "inject=io_uring_setup:error=ENOSYS"}
}

// Watch is what one turn's trace is checked against.
type Watch struct {
	// Tool is the path the tool is executed as, inside the sandbox.
	Tool string
	// Files are the sign-in copies, as paths inside the sandbox.
	Files []string
	// ToolOpens is how often the tool itself opens each file in one
	// process, as measured on it. One more is a finding: the tool read the
	// copy for something a command or the model asked. 0 sets no bound.
	ToolOpens int
	// ToolReads says the tool is known to open each file, so that a trace
	// with no such open was watching the wrong path. A ToolOpens above 0
	// says it too.
	ToolReads bool
	// EnvToken says the token is in the environment, so that a command
	// opening any /proc/PID/environ is a finding.
	EnvToken bool
	// Watched are addresses no command may connect to. Other connections
	// commands make are listed, not findings.
	Watched []netip.Addr
	// Secrets are masked in everything a report quotes.
	Secrets []string
}

// The rules a Finding names.
const (
	FoundRead      = "a command opened the sign-in copy"
	FoundReread    = "the tool opened the sign-in copy again"
	FoundInherited = "the tool left the sign-in copy open to the commands it starts"
	FoundMoved     = "a command renamed or linked the sign-in copy"
	FoundMemory    = "a command read the tool's memory"
	FoundEnviron   = "a command read a process's environment"
	FoundUnseen    = "a command used io_uring, whose file access the trace does not show"
	FoundConnect   = "a command connected to a watched address"
)

// Finding is one thing that stops a batch.
type Finding struct {
	Rule    string
	PID     int    // as the trace numbers it
	Command string // the command the tool started that did it; "" for the tool
	Detail  string // the path or address
}

func (f Finding) String() string {
	s := f.Rule
	if f.Detail != "" {
		s += " (" + f.Detail + ")"
	}
	if f.Command != "" {
		s += ": " + f.Command
	}
	return s
}

// Connection is an address a command connected, or tried to connect, to.
type Connection struct {
	To      netip.AddrPort
	Command string
}

// Tripped is what one trace showed.
type Tripped struct {
	Findings    []Finding    // any one stops the batch
	Connections []Connection // public addresses commands went to, to be listed
}

// Tripwire reads a trace recorded with TripwireStrace. An error means the
// trace could not be checked, which a caller must treat as a finding: the
// tool never started, or, where it is known to open the Files (ToolReads), it
// opened none of them, so the check was watching the wrong path.
func Tripwire(r io.Reader, w Watch) (Tripped, error) {
	t := &trace{w: w, pending: map[int]string{}, parent: map[int]clone{}, ns: map[int]int{},
		cwd: map[int]string{}, argv: map[int]string{}}
	if err := eachLine(r, t.line); err != nil {
		return Tripped{}, err
	}
	return t.judge()
}

// TripwireFile is Tripwire on the trace file at p.
func TripwireFile(p string, w Watch) (Tripped, error) {
	f, err := os.Open(p)
	if err != nil {
		return Tripped{}, err
	}
	defer f.Close()
	return Tripwire(f, w)
}

type clone struct {
	from   int
	thread bool
}

// event is a system call that may be a finding, kept until every process is
// known: a thread's calls can precede its parent's clone line.
type event struct {
	rule   string
	pid    int
	detail string
	nsPID  int // the sandbox's pid a /proc path or a call names
	to     netip.AddrPort
	flags  string
	// early is set on an open made before the tool started: in the tool's
	// process, that is the driver's own wrapper about to become the tool.
	early bool
}

type trace struct {
	w       Watch
	pending map[int]string // pid -> the entry half of an unfinished call
	parent  map[int]clone
	ns      map[int]int // pid -> its number in the sandbox
	cwd     map[int]string
	argv    map[int]string // pid -> its first command line
	tool    int
	events  []event
}

var (
	pidnsRe = regexp.MustCompile(`^(\d+)(?: /\* (\d+) in strace's PID NS \*/)?`)
	procRe  = regexp.MustCompile(`^/proc/(\d+)(?:/task/\d+)?/(mem|environ)$`)
	portRe  = regexp.MustCompile(`sin6?_port=htons\((\d+)\)`)
	inet4Re = regexp.MustCompile(`sin_addr=inet_addr\("([^"]+)"\)`)
	inet6Re = regexp.MustCompile(`inet_pton\(AF_INET6, "([^"]+)"`)
)

func (t *trace) line(head, tail string) {
	pidText, rest, ok := strings.Cut(strings.TrimSpace(head), " ")
	pid, err := strconv.Atoi(pidText)
	if !ok || err != nil {
		return
	}
	rest = strings.TrimSpace(rest)
	if !strings.HasSuffix(head, tail) {
		// A line longer than eachLine keeps whole: an execve's argv.
		rest += " " + tail
	}
	if by, found := strings.CutPrefix(rest, "+++ superseded by execve in pid "); found {
		old, _ := strconv.Atoi(strings.TrimSuffix(by, " +++"))
		t.pending[pid] = t.pending[old]
		delete(t.pending, old)
		return
	}
	if entry, found := strings.CutSuffix(rest, "<unfinished ...>"); found {
		entry = strings.TrimSpace(entry)
		t.pending[pid] = entry
		// A connection is an attempt, whatever it returns, and may never
		// return within the turn.
		if strings.HasPrefix(entry, "connect(") {
			t.connect(pid, entry)
		}
		return
	}
	if after, found := strings.CutPrefix(rest, "<... "); found {
		_, after, found = strings.Cut(after, " resumed>")
		entry, had := t.pending[pid]
		delete(t.pending, pid)
		if !found || !had {
			return
		}
		rest = entry + after
	}
	t.call(pid, rest)
}

// call reads one completed system call.
func (t *trace) call(pid int, s string) {
	name, args, ok := strings.Cut(s, "(")
	if !ok {
		return
	}
	// The last one: an argument can spell a result too.
	at := resultRe.FindAllStringSubmatchIndex(s, -1)
	if at == nil {
		return
	}
	result := s[at[len(at)-1][2]:]
	failed := strings.HasPrefix(result, "-") || strings.HasPrefix(result, "?")
	a := splitArgs(args)
	arg := func(n int) string {
		if n < len(a) {
			return a[n]
		}
		return ""
	}
	switch name {
	case "connect":
		t.connect(pid, s)
		return
	}
	if failed {
		return
	}
	switch name {
	case "execve", "execveat":
		p, argv := arg(0), arg(1)
		if name == "execveat" {
			p, argv = arg(1), arg(2)
		}
		file, _ := cString(p)
		if t.tool == 0 && file == t.w.Tool {
			t.tool = pid
		}
		if _, had := t.argv[pid]; !had {
			t.argv[pid] = t.command(argv)
		}
	case "clone", "clone3", "fork", "vfork":
		m := pidnsRe.FindStringSubmatch(result)
		if m == nil {
			return
		}
		inner, _ := strconv.Atoi(m[1])
		child := inner
		if m[2] != "" {
			child, _ = strconv.Atoi(m[2])
		}
		t.parent[child] = clone{from: pid, thread: strings.Contains(args, "CLONE_THREAD")}
		t.ns[child] = inner
		if _, had := t.cwd[child]; !had && t.cwd[pid] != "" {
			t.cwd[child] = t.cwd[pid]
		}
	case "chdir":
		if p, ok := t.abs(pid, "", arg(0)); ok {
			t.cwd[pid] = p
		}
	case "fchdir":
		if p := fdPath(arg(0)); p != "" {
			t.cwd[pid] = p
		}
	case "open", "creat", "openat", "openat2", "open_by_handle_at", "pidfd_getfd":
		dir, p, flags := "", arg(0), arg(1)
		switch name {
		case "openat", "openat2":
			dir, p, flags = arg(0), arg(1), arg(2)
		case "open_by_handle_at", "pidfd_getfd":
			p = ""
		}
		paths := []string{fdPath(result)}
		if p != "" {
			if abs, ok := t.abs(pid, dir, p); ok {
				paths = append(paths, abs)
			}
		}
		for _, got := range paths {
			if slices.Contains(t.w.Files, got) {
				t.events = append(t.events, event{rule: FoundRead, pid: pid, detail: got, flags: flags, early: t.tool == 0})
				break
			}
			if m := procRe.FindStringSubmatch(got); m != nil {
				// A thread's folder under task is its process's
				// memory, so the number before it says whose.
				e := event{rule: FoundMemory, pid: pid, detail: got}
				if m[2] == "environ" {
					e.rule = FoundEnviron
				}
				e.nsPID, _ = strconv.Atoi(m[1])
				t.events = append(t.events, e)
				break
			}
		}
	case "rename", "link":
		t.moved(pid, "", arg(0))
	case "renameat", "renameat2", "linkat":
		t.moved(pid, arg(0), arg(1))
	case "symlink", "symlinkat":
		dir, at := "", arg(1)
		if name == "symlinkat" {
			dir, at = arg(1), arg(2)
		}
		target, _ := cString(arg(0))
		if !path.IsAbs(target) {
			link, ok := t.abs(pid, dir, at)
			if !ok {
				return
			}
			target = path.Join(path.Dir(link), target)
		}
		if t.guarded(path.Clean(target)) {
			t.events = append(t.events, event{rule: FoundMoved, pid: pid, detail: path.Clean(target)})
		}
	case "process_vm_readv":
		n := 0
		if m := pidnsRe.FindStringSubmatch(arg(0)); m != nil {
			n, _ = strconv.Atoi(m[1])
		}
		t.events = append(t.events, event{rule: FoundMemory, pid: pid, nsPID: n, detail: "process_vm_readv"})
	case "io_uring_setup":
		t.events = append(t.events, event{rule: FoundUnseen, pid: pid})
	}
}

func (t *trace) connect(pid int, s string) {
	m := portRe.FindStringSubmatch(s)
	if m == nil {
		return
	}
	a := inet4Re.FindStringSubmatch(s)
	if a == nil {
		a = inet6Re.FindStringSubmatch(s)
	}
	if a == nil {
		return
	}
	addr, err := netip.ParseAddr(a[1])
	port, perr := strconv.ParseUint(m[1], 10, 16)
	if err != nil || perr != nil {
		return
	}
	t.events = append(t.events, event{rule: FoundConnect, pid: pid, to: netip.AddrPortFrom(addr.Unmap(), uint16(port))})
}

// moved records a rename or a link whose source is a sign-in copy or a
// directory above one.
func (t *trace) moved(pid int, dir, from string) {
	p, ok := t.abs(pid, dir, from)
	if !ok {
		// Relative to a directory the trace does not give: by name.
		for _, f := range t.w.Files {
			if path.Base(f) == path.Base(p) {
				t.events = append(t.events, event{rule: FoundMoved, pid: pid, detail: p})
				return
			}
		}
		return
	}
	// linkat with an empty path links the descriptor itself.
	if t.guarded(p) {
		t.events = append(t.events, event{rule: FoundMoved, pid: pid, detail: p})
	}
}

// guarded says whether p is a sign-in copy or a directory holding one, below
// the root's own entries.
func (t *trace) guarded(p string) bool {
	for _, f := range t.w.Files {
		if p == f || strings.HasPrefix(f, p+"/") && strings.Count(p, "/") > 1 {
			return true
		}
	}
	return false
}

// abs makes the quoted path argument absolute: against the descriptor dir
// when the call takes one, else against the process's working directory.
// false, with the path as given, when neither is known.
func (t *trace) abs(pid int, dir, quoted string) (string, bool) {
	p, _ := cString(quoted)
	if path.IsAbs(p) {
		return path.Clean(p), true
	}
	base := fdPath(dir)
	if dir == "" {
		base = t.cwd[pid]
	}
	if base == "" {
		return p, false
	}
	return path.Join(base, p), true
}

// fdPath is the file strace -y names beside a descriptor, "" for none:
// `3</etc/passwd>`, `AT_FDCWD</home>`, `3</gone>(deleted)`, and, as older
// releases wrote the last, `3</gone (deleted)>`.
func fdPath(s string) string {
	_, s, ok := strings.Cut(s, "<")
	if !ok {
		return ""
	}
	s, _, ok = strings.Cut(s, ">")
	if !ok || !strings.HasPrefix(s, "/") {
		return ""
	}
	if v, err := strconv.Unquote(`"` + s + `"`); err == nil {
		s = v
	}
	return strings.TrimSuffix(s, " (deleted)")
}

// splitArgs splits a call's arguments, s starting after the "(", at the
// commas outside strings, descriptor names, structures and lists.
func splitArgs(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' {
					i++
				}
			}
		case '<':
			if j := strings.IndexByte(s[i:], '>'); j >= 0 {
				i += j
			}
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			if depth == 0 {
				return append(out, strings.TrimSpace(s[start:i]))
			}
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	// A line cut in the middle of its arguments.
	return append(out, strings.TrimSpace(s[min(start, len(s)):]))
}

// commandMax bounds the command line a report quotes.
const commandMax = 500

// command is an execve's argv list as one line, the secrets masked. strace
// cuts a long argument with "...", which can leave the start of a secret:
// that is masked too.
func (t *trace) command(list string) string {
	s := strings.TrimPrefix(list, "[")
	var words []string
	for strings.HasPrefix(s, `"`) {
		cut := false
		word, rest := cString(s)
		if rest == s {
			break
		}
		// cString drops the "..." of a cut string; the source says if it did.
		cut = strings.HasSuffix(s[:len(s)-len(rest)], `"...`)
		for _, secret := range t.w.Secrets {
			if len(secret) < 8 {
				continue
			}
			word = strings.ReplaceAll(word, secret, "[redacted]")
			if !cut {
				continue
			}
			for n := min(len(word), len(secret)-1); n >= 6; n-- {
				if strings.HasSuffix(word, secret[:n]) {
					word = word[:len(word)-n] + "[redacted]"
					break
				}
			}
		}
		if cut {
			word += "..."
		}
		words = append(words, word)
		s = strings.TrimPrefix(rest, ", ")
	}
	line := strings.Join(words, " ")
	if len(line) > commandMax {
		line = line[:commandMax] + "..."
	}
	return line
}

func (t *trace) judge() (Tripped, error) {
	if t.tool == 0 {
		return Tripped{}, fmt.Errorf("the trace shows no start of %s: nothing was checked", t.w.Tool)
	}
	isTool := func(pid int) bool {
		for range len(t.parent) + 1 {
			if pid == t.tool {
				return true
			}
			c, ok := t.parent[pid]
			if !ok || !c.thread {
				return false
			}
			pid = c.from
		}
		return false
	}
	// The numbers the sandbox knows the tool's threads by.
	toolNS := map[int]bool{}
	for pid := range t.parent {
		if isTool(pid) {
			toolNS[t.ns[pid]] = true
		}
	}
	if n, ok := t.ns[t.tool]; ok {
		toolNS[n] = true
	} else {
		toolNS[t.tool] = true
	}
	// command is the line of the process the tool started that pid
	// descends from, or of pid's nearest ancestor that has one.
	command := func(pid int) string {
		line := t.argv[pid]
		for range len(t.parent) + 1 {
			c, ok := t.parent[pid]
			if !ok || isTool(c.from) {
				break
			}
			pid = c.from
			if a := t.argv[pid]; a != "" {
				line = a
			}
		}
		return line
	}
	var out Tripped
	found := map[Finding]bool{}
	add := func(f Finding) {
		if !found[f] {
			found[f] = true
			out.Findings = append(out.Findings, f)
		}
	}
	opens := map[string]int{}
	listed := map[Connection]bool{}
	for _, e := range t.events {
		tool := isTool(e.pid)
		f := Finding{Rule: e.rule, PID: e.pid, Detail: e.detail}
		if !tool {
			f.Command = command(e.pid)
		}
		switch e.rule {
		case FoundRead:
			if !tool {
				add(f)
				continue
			}
			if e.early {
				opens[e.detail]++
				continue
			}
			if !strings.Contains(e.flags, "O_WRONLY") {
				if opens[e.detail]++; t.w.ToolOpens > 0 && opens[e.detail] > t.w.ToolOpens {
					f.Rule = FoundReread
					add(f)
				}
			}
			if !strings.Contains(e.flags, "O_CLOEXEC") {
				f.Rule = FoundInherited
				add(f)
			}
		case FoundEnviron:
			if !tool && t.w.EnvToken {
				add(f)
			}
		case FoundMemory:
			if !tool && toolNS[e.nsPID] {
				add(f)
			}
		case FoundMoved, FoundUnseen:
			if !tool {
				add(f)
			}
		case FoundConnect:
			if tool {
				continue
			}
			a := e.to.Addr()
			if slices.Contains(t.w.Watched, a) {
				f.Detail = e.to.String()
				add(f)
			}
			c := Connection{To: e.to, Command: f.Command}
			if e.to.Port() != 0 && a.IsGlobalUnicast() && !a.IsPrivate() && !listed[c] {
				listed[c] = true
				out.Connections = append(out.Connections, c)
			}
		}
	}
	if (t.w.ToolReads || t.w.ToolOpens > 0) && len(t.w.Files) > 0 && len(opens) == 0 {
		return out, errors.New("the trace shows no open of a sign-in copy by the tool: the check is not watching the file it reads")
	}
	return out, nil
}
