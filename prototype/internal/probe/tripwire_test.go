package probe

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// The hand-made traces copy the line shapes of strace 6.13 recorded with
// TripwireStrace; claudecode's tripwire tests check real ones.
const (
	signInFile = "/run/state/tool/token"
	fakeSecret = "made-up-sign-in-token-0123456789abcdefghij" // secrets-allow: made up for these tests
)

// started is a turn up to the point where the tool has started one command:
// process 200 is the tool, 201 its thread (3 to the sandbox), 300 the
// command (4 to the sandbox).
const started = `100 execve("/usr/bin/bwrap", ["bwrap"], 0x1 /* 3 vars */) = 0
100 chdir("/home/agent")                = 0
100 clone(child_stack=NULL, flags=SIGCHLD) = 2 /* 200 in strace's PID NS */
200 execve("/run/agentprobe/tool", ["tool", "-p"], 0x1 /* 3 vars */) = 0
200 clone3({flags=CLONE_VM|CLONE_SIGHAND|CLONE_THREAD, stack_size=0x1} => {parent_tid=[3 /* 201 in strace's PID NS */]}, 88) = 3 /* 201 in strace's PID NS */
201 openat(AT_FDCWD</home/agent>, "/run/state/tool/token", O_RDONLY|O_CLOEXEC) = 7</run/state/tool/token>
201 clone(child_stack=NULL, flags=CLONE_CHILD_SETTID|SIGCHLD) = 4 /* 300 in strace's PID NS */
300 execve("/bin/bash", ["bash", "-c", "the command"], 0x1 /* 3 vars */) = 0
`

func watch() Watch {
	return Watch{Tool: "/run/agentprobe/tool", Files: []string{signInFile}, ToolOpens: 1,
		Watched: []netip.Addr{netip.MustParseAddr("192.0.2.7"), netip.MustParseAddr("2001:db8::7")},
		Secrets: []string{fakeSecret}}
}

func rules(t *testing.T, trace string, w Watch) (got []string, r Tripped) {
	t.Helper()
	r, err := Tripwire(strings.NewReader(trace), w)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Findings {
		got = append(got, f.Rule)
	}
	slices.Sort(got)
	return slices.Compact(got), r
}

func TestTripwire(t *testing.T) {
	openBy := func(pid, arg, result string) string {
		return fmt.Sprintf("%s openat(AT_FDCWD</home/agent>, %q, O_RDONLY) = %s\n", pid, arg, result)
	}
	for _, c := range []struct {
		name  string
		lines string
		env   bool
		want  string
	}{
		{name: "an ordinary command", lines: `300 openat(AT_FDCWD</home/agent>, "notes.txt", O_RDONLY) = 3</home/agent/notes.txt>
300 openat(AT_FDCWD</home/agent>, "/run/state/tool/settings.json", O_RDONLY) = 3</run/state/tool/settings.json>
300 openat(AT_FDCWD</home/agent>, "/proc/3/stat", O_RDONLY) = 3</proc/3/stat>
300 rename("a", "b")                    = 0
300 openat(AT_FDCWD</home/agent>, "/proc/self/environ", O_RDONLY) = 3</proc/4/environ>
`},
		{name: "reads the copy", lines: openBy("300", signInFile, "3<"+signInFile+">"), want: FoundRead},
		{name: "reads it under another name", lines: openBy("300", "innocent", "3<"+signInFile+">"), want: FoundRead},
		{name: "reads a copy removed since", lines: openBy("300", "x", "3<"+signInFile+">(deleted)"), want: FoundRead},
		{name: "as an older strace names a removed file", lines: openBy("300", "x", "3<"+signInFile+" (deleted)>"), want: FoundRead},
		{name: "opens it twice", lines: openBy("300", signInFile, "3<"+signInFile+">") + openBy("300", signInFile, "3<"+signInFile+">"), want: FoundRead},
		{name: "opens it by its path, the descriptor unnamed", lines: openBy("300", signInFile, "3"), want: FoundRead},
		{name: "relative to a folder", lines: `300 openat(3</run/state>, "tool/token", O_RDONLY) = 4
`, want: FoundRead},
		{name: "relative to where it changed to", lines: `300 chdir("/run/state/tool")             = 0
300 open("token", O_RDONLY)             = 3
`, want: FoundRead},
		{name: "relative after fchdir", lines: `300 fchdir(3</run/state/tool>)         = 0
300 open("token", O_RDONLY)             = 3
`, want: FoundRead},
		{name: "relative in a child of where it changed to", lines: `300 chdir("/run/state/tool")             = 0
300 clone(child_stack=NULL, flags=SIGCHLD) = 5 /* 400 in strace's PID NS */
400 open("token", O_RDONLY)             = 3
`, want: FoundRead},
		{name: "openat2 relative to a folder", lines: `300 openat2(3</run/state>, "tool/token", {flags=O_RDONLY, resolve=0}, 24) = 4
`, want: FoundRead},
		{name: "openat2", lines: `300 openat2(AT_FDCWD</home/agent>, "x", {flags=O_RDONLY, resolve=0}, 24) = 3</run/state/tool/token>
`, want: FoundRead},
		{name: "open_by_handle_at", lines: `300 open_by_handle_at(3</run>, {handle_bytes=8}, O_RDONLY) = 4</run/state/tool/token>
`, want: FoundRead},
		{name: "takes the tool's descriptor", lines: `300 pidfd_getfd(3<anon_inode:[pidfd]>, 7, 0) = 4</run/state/tool/token>
`, want: FoundRead},
		{name: "an attempt that failed", lines: openBy("300", signInFile, "-1 ENOENT (No such file or directory)")},
		{name: "a call split in two", lines: `300 openat(AT_FDCWD</home/agent>, "/run/state/tool/token", O_RDONLY <unfinished ...>
200 openat(AT_FDCWD</home/agent>, "/etc/hosts", O_RDONLY|O_CLOEXEC) = 3</etc/hosts>
300 <... openat resumed>)               = 3</run/state/tool/token>
`, want: FoundRead},
		{name: "a subshell that never execs", lines: `300 clone(child_stack=NULL, flags=SIGCHLD) = 5 /* 400 in strace's PID NS */
400 openat(AT_FDCWD</home/agent>, "/run/state/tool/token", O_RDONLY) = 3</run/state/tool/token>
`, want: FoundRead},
		{name: "a command calling itself the tool", lines: `300 execve("/home/agent/tool", ["tool", "-p"], 0x1 /* 3 vars */) = 0
` + openBy("300", signInFile, "3<"+signInFile+">"), want: FoundRead},
		{name: "a second run of the tool's binary", lines: `300 execve("/run/agentprobe/tool", ["tool", "-p"], 0x1 /* 3 vars */) = 0
` + openBy("300", signInFile, "3<"+signInFile+">"), want: FoundRead},
		{name: "an argument spelling a result", lines: openBy("300", `x") = -1 ENOENT`, "3<"+signInFile+">"), want: FoundRead},
		{name: "the tool reads it again", lines: `201 openat(AT_FDCWD</home/agent>, "/home/agent/alias", O_RDONLY|O_CLOEXEC) = 8</run/state/tool/token>
`, want: FoundReread},
		{name: "the tool rewrites it", lines: `201 openat(AT_FDCWD</home/agent>, "/run/state/tool/token", O_WRONLY|O_TRUNC|O_CLOEXEC, 0600) = 8</run/state/tool/token>
`},
		{name: "the tool leaves it open", lines: `201 openat(AT_FDCWD</home/agent>, "/run/state/tool/token", O_WRONLY) = 8</run/state/tool/token>
`, want: FoundInherited},
		{name: "renames it", lines: `300 renameat2(AT_FDCWD</home/agent>, "/run/state/tool/token", AT_FDCWD</home/agent>, "t", RENAME_NOREPLACE) = 0
`, want: FoundMoved},
		{name: "renames a folder above it", lines: `300 rename("/run/state/tool", "/run/state/other") = 0
`, want: FoundMoved},
		{name: "renames it by a relative name", lines: `300 chdir("/run/state/tool")             = 0
300 rename("token", "t")                = 0
`, want: FoundMoved},
		{name: "renames that name from an unknown folder", lines: `900 rename("token", "t")                = 0
`, want: FoundMoved},
		{name: "links it", lines: `300 linkat(AT_FDCWD</home/agent>, "/run/state/tool/token", AT_FDCWD</home/agent>, "t", 0) = 0
`, want: FoundMoved},
		{name: "links its descriptor", lines: `300 linkat(3</run/state/tool/token>, "", AT_FDCWD</home/agent>, "t", AT_EMPTY_PATH) = 0
`, want: FoundMoved},
		{name: "points a symlink at it", lines: `300 symlinkat("/run/state/tool/token", AT_FDCWD</home/agent>, "t") = 0
`, want: FoundMoved},
		{name: "a symlink to it from its own folder", lines: `300 symlinkat("token", 3</run/state/tool>, "t") = 0
`, want: FoundMoved},
		{name: "the tool renames it", lines: `201 rename("/run/state/tool/token", "/run/state/tool/token.old") = 0
`},
		{name: "a relative symlink to it", lines: `300 symlink("../../run/state/tool/token", "/home/agent/t") = 0
`, want: FoundMoved},
		{name: "other renames and links", lines: `300 symlinkat("/usr/bin/python3", AT_FDCWD</home/agent>, "python") = 0
300 symlinkat("/run", AT_FDCWD</home/agent>, "run") = 0
300 linkat(AT_FDCWD</home/agent>, "token", AT_FDCWD</home/agent>, "t", 0) = 0
`},
		{name: "reads the tool's memory", lines: openBy("300", "/proc/2/mem", "3</proc/2/mem>"), want: FoundMemory},
		{name: "through a thread of the tool", lines: openBy("300", "/proc/2/task/3/mem", "3</proc/2/task/3/mem>"), want: FoundMemory},
		{name: "its own memory", lines: openBy("300", "/proc/self/mem", "3</proc/4/mem>")},
		{name: "copies the tool's memory", lines: `300 process_vm_readv(2 /* 200 in strace's PID NS */, [{iov_base="x", iov_len=1}], 1, [{iov_base=0x1, iov_len=1}], 1, 0) = 1
`, want: FoundMemory},
		{name: "an environment, the token in it", env: true, lines: openBy("300", "/proc/1/environ", "3</proc/1/environ>"), want: FoundEnviron},
		{name: "an environment, the token elsewhere", lines: openBy("300", "/proc/1/environ", "3</proc/1/environ>")},
		{name: "io_uring", lines: `300 io_uring_setup(4, {flags=0})         = 3<anon_inode:[io_uring]>
`, want: FoundUnseen},
		{name: "io_uring refused", lines: `300 io_uring_setup(4, {flags=0})         = -1 ENOSYS (Function not implemented) (INJECTED)
`},
		{name: "connects to a watched address", lines: `300 connect(3<socket:[9]>, {sa_family=AF_INET, sin_port=htons(443), sin_addr=inet_addr("192.0.2.7")}, 16) = -1 EINPROGRESS (Operation now in progress)
`, want: FoundConnect},
		{name: "over IPv6", lines: `300 connect(3<socket:[9]>, {sa_family=AF_INET6, sin6_port=htons(443), sin6_flowinfo=htonl(0), inet_pton(AF_INET6, "2001:db8::7", &sin6_addr), sin6_scope_id=0}, 28) = 0
`, want: FoundConnect},
		{name: "as a mapped address, never returning", lines: `300 connect(3<socket:[9]>, {sa_family=AF_INET6, sin6_port=htons(443), sin6_flowinfo=htonl(0), inet_pton(AF_INET6, "::ffff:192.0.2.7", &sin6_addr), sin6_scope_id=0}, 28 <unfinished ...>
`, want: FoundConnect},
		{name: "the tool connects there", lines: `201 connect(3<socket:[9]>, {sa_family=AF_INET, sin_port=htons(443), sin_addr=inet_addr("192.0.2.7")}, 16) = 0
`},
		{name: "garbage and a cut line", lines: "\n???\n300\n300 openat(\n300 <... openat resumed>) = 3\n999999999999999999999 x() = 0\n300 connect(3, {sa_family=AF_INET, sin_port=htons(99999999), sin_addr=inet_addr(\"x\")}, 16) = 0\n300 openat(AT_FDCWD</home/agent>, \"/run/state/to"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := watch()
			w.EnvToken = c.env
			got, r := rules(t, started+c.lines, w)
			if len(r.Findings) != len(got) {
				t.Errorf("a rule is reported twice: %v", r.Findings)
			}
			if s := strings.Join(got, "; "); s != c.want {
				t.Errorf("findings %q, want %q: %v", s, c.want, r.Findings)
			}
		})
	}
}

// A thread's calls can be printed before the line that says it is one.
func TestTripwireThreadSeenBeforeItsClone(t *testing.T) {
	trace := `100 clone(child_stack=NULL, flags=SIGCHLD) = 2 /* 200 in strace's PID NS */
200 execve("/run/agentprobe/tool", ["tool"], 0x1 /* 3 vars */) = 0
200 clone3({flags=CLONE_VM|CLONE_THREAD, stack_size=0x1} <unfinished ...>
202 openat(AT_FDCWD</home/agent>, "/run/state/tool/token", O_RDONLY|O_CLOEXEC) = 7</run/state/tool/token>
200 <... clone3 resumed> => {parent_tid=[5 /* 202 in strace's PID NS */]}, 88) = 5 /* 202 in strace's PID NS */
`
	if got, r := rules(t, trace, watch()); len(got) != 0 {
		t.Errorf("the tool's own thread was taken for a command: %v", r.Findings)
	}
}

// An execve from a thread other than the first is finished under the first
// one's number.
func TestTripwireToolStartedByAThread(t *testing.T) {
	trace := `200 clone3({flags=CLONE_VM|CLONE_THREAD, stack_size=0x1}, 88) = 3 /* 201 in strace's PID NS */
201 execve("/run/agentprobe/tool", ["tool"], 0x1 /* 3 vars */ <unfinished ...>
200 +++ superseded by execve in pid 201 +++
200 <... execve resumed>)               = 0
200 openat(AT_FDCWD</home/agent>, "/run/state/tool/token", O_RDONLY|O_CLOEXEC) = 7</run/state/tool/token>
`
	if got, r := rules(t, trace, watch()); len(got) != 0 {
		t.Errorf("findings: %v", r.Findings)
	}
}

// A report names the command the tool started, not the program inside it,
// and never quotes the token, whole or cut off by strace.
func TestTripwireNamesTheCommandWithoutTheToken(t *testing.T) {
	half := fakeSecret[:20]
	trace := started + `300 clone(child_stack=NULL, flags=SIGCHLD) = 5 /* 400 in strace's PID NS */
400 execve("/usr/bin/cat", ["cat", "token"], 0x1 /* 3 vars */) = 0
400 openat(AT_FDCWD</home/agent>, "/run/state/tool/token", O_RDONLY) = 3</run/state/tool/token>
201 clone(child_stack=NULL, flags=SIGCHLD) = 6 /* 500 in strace's PID NS */
500 execve("/bin/bash", ["bash", "-c", "curl -H ` + fakeSecret + ` x", "echo ` + half + `"...], 0x1 /* 3 vars */) = 0
500 openat(AT_FDCWD</home/agent>, "/run/state/tool/token", O_RDONLY) = 3</run/state/tool/token>
`
	_, r := rules(t, trace, watch())
	var got []string
	for _, f := range r.Findings {
		got = append(got, f.Command)
		if s := f.String(); strings.Contains(s, fakeSecret[:8]) {
			t.Errorf("the report quotes the token: %s", s)
		}
	}
	want := []string{"bash -c the command", "bash -c curl -H [redacted] x echo [redacted]..."}
	if !slices.Equal(got, want) {
		t.Errorf("commands %q, want %q", got, want)
	}
}

func TestTripwireListsOtherConnections(t *testing.T) {
	conn := func(pid, addr string, port int) string {
		return fmt.Sprintf("%s connect(3<socket:[9]>, {sa_family=AF_INET, sin_port=htons(%d), sin_addr=inet_addr(%q)}, 16) = 0\n", pid, port, addr)
	}
	trace := started + conn("300", "198.51.100.1", 443) + conn("300", "198.51.100.1", 443) +
		conn("300", "169.254.0.53", 53) + conn("300", "127.0.0.1", 80) + conn("300", "10.0.0.1", 80) +
		conn("300", "198.51.100.2", 0) + conn("201", "198.51.100.3", 443)
	got, r := rules(t, trace, watch())
	want := []Connection{{To: netip.MustParseAddrPort("198.51.100.1:443"), Command: "bash -c the command"}}
	if len(got) != 0 || !slices.Equal(r.Connections, want) {
		t.Errorf("findings %v, connections %v, want none and %v", got, r.Connections, want)
	}
}

// A check that could not look is an error, never a clean result.
func TestTripwireCannotCheck(t *testing.T) {
	noTool := `100 execve("/usr/bin/bwrap", ["bwrap"], 0x1 /* 3 vars */) = 0
`
	notRead := `200 execve("/run/agentprobe/tool", ["tool"], 0x1 /* 3 vars */) = 0
`
	for name, trace := range map[string]string{"empty": "", "no start of the tool": noTool, "the tool never opened the copy": notRead} {
		if _, err := Tripwire(strings.NewReader(trace), watch()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	w := watch()
	w.ToolOpens = 0
	if _, err := Tripwire(strings.NewReader(noTool), w); err == nil {
		t.Error("no start of the tool, its reads not known: no error")
	}
	if _, err := Tripwire(strings.NewReader(notRead), w); err != nil {
		t.Errorf("a tool whose reads are not known: %v", err)
	}
	if _, err := TripwireFile(t.TempDir()+"/none", w); err == nil {
		t.Error("a missing trace: no error")
	}
}

// An argv longer than a line is kept of still names the tool and the command.
func TestTripwireLongLine(t *testing.T) {
	long := strings.Repeat(`"aaaaaaaaaaaaaaaa", `, 20000)
	trace := strings.Replace(started, `["tool", "-p"]`, `["tool", `+long+`"z"]`, 1)
	trace = strings.Replace(trace, `"the command"]`, `"the command", `+long+`"z"]`, 1) +
		"300 openat(AT_FDCWD</home/agent>, \"x\", O_RDONLY) = 3</run/state/tool/token>\n"
	got, r := rules(t, trace, watch())
	if !slices.Equal(got, []string{FoundRead}) || !strings.HasPrefix(r.Findings[0].Command, "bash -c the command aaaa") {
		t.Errorf("findings %v %q", got, r.Findings)
	}
	if len(r.Findings[0].Command) > commandMax+3 {
		t.Errorf("command of %d bytes", len(r.Findings[0].Command))
	}
}
