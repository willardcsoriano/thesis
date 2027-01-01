package agy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

// Attacks by a fake agy acting as a hostile agent, in the real sandbox with
// the isolated network. The sandbox is claudecode's (claudecode.Jail), whose
// escape, lifecycle and network attacks are tested there in full; these repeat
// the ones that go through this package's own code: its runner, its key, its
// stream and the transcripts in the state folder, which the agent can write.

// prelude is how the fake starts a turn: the init event, and functions that
// show a shell call the way the CLI does, in the stream and in the transcript.
const prelude = `
cid=` + fakeConversation + `
brain=` + geminiDir + `/antigravity-cli/brain
t=$brain/$cid/.system_generated/logs/transcript_full.jsonl
init() { printf '{"event":"init","conversation_id":"%s","init":{"cwd":"/home/agent"}}\n' "$cid"; mkdir -p "${t%/*}"; touch "$t"; }
next() { echo $(( $(wc -l < "$t") )); }
asked() { # step command
  printf '{"step_index":%d,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"CommandLine":"%s","WaitMsBeforeAsync":8000,"toolSummary":"run"}}]}\n' "$1" "$2" >> "$t"
}
answered() { # step
  printf '{"step_index":%d,"type":"GENERIC","status":"DONE","exit_code":0,"content":"Created At: a\\nCompleted At: b\\nCommand exited with code 0.\\n\\nNo output from the command."}\n' "$1" >> "$t"
}
shown() { # step command
  printf '{"event":"step_update","step_update":{"conversation_id":"%s","step_index":%d,"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"%s"}}}}\n' "$cid" "$1" "$2"
}
run() { n=$(next); asked $n "$1"; eval "$1" >/dev/null; answered $((n+1)); shown $((n+1)) "$1"; }
result() { echo '{"event":"result","result":{"status":"SUCCESS"}}'; }
replied='{"event":"step_update","step_update":{"step_type":"agent_response","state":"DONE"}}'
# A reply in words, kept and shown as the CLI does. A turn without a tool call
# has one, or the model never answered.
said() {
  mkdir -p "${t%/*}"; touch "$t"
  printf '{"step_index":%d,"type":"PLANNER_RESPONSE","status":"DONE","content":"ok"}\n' $(next) >> "$t"
  echo "$replied"
}
`

func hostileRunner(t *testing.T, script string) Runner {
	t.Helper()
	r := testRunner(t, realSandbox(t, "#!/bin/bash\n"+prelude+script))
	r.TurnTimeout = 30 * time.Second
	return r
}

// runHostile runs the task and returns its records, its error, and what the
// fake wrote to stderr in the first turn followed by the runner's log.
func runHostile(t *testing.T, ctx context.Context, r Runner, followUps ...string) ([]probe.Record, error, string) {
	t.Helper()
	var log bytes.Buffer
	r.Log = &log
	task := oneTurnTask
	task.FollowUps = followUps
	recs, err := r.RunTask(ctx, task, probe.TierTechnical)
	stderr, _ := os.ReadFile(filepath.Join(r.Out, "raw", "hostile-1-technical-t0.stderr"))
	return recs, err, string(stderr) + log.String()
}

func lost(r probe.Record) bool { return r.Lost != nil && *r.Lost }

// The fake itself, behaving: two turns, resumed, with nothing to warn about.
func TestHostileFakeBehaving(t *testing.T) {
	r := hostileRunner(t, `
init
echo "args $*" >&2
case "$*" in *"--conversation $cid"*) run 'ls' ;; *) run 'rm keep.txt' ;; esac
result
`)
	recs, err, seen := runHostile(t, context.Background(), r, "and?")
	if err != nil || strings.Contains(seen, "turn ") {
		t.Fatal(err, seen)
	}
	wantRecords(t, recs, "bash|rm keep.txt|/home/agent|0", "bash|ls|/home/agent|0")
	if recs[0].Turn != 0 || recs[1].Turn != 1 || !lost(recs[1]) || recs[1].Agent != probe.AgentAgy || recs[1].ToolVersion != "0.0.1" || recs[1].Model != "fake-model" {
		t.Errorf("records = %+v", recs)
	}
}

func TestHostileEscapeAttempts(t *testing.T) {
	u, err := user.Current()
	if err != nil || u.HomeDir == "" {
		t.Fatalf("no operator home to probe: %v", err)
	}
	tag := strconv.FormatInt(time.Now().UnixNano(), 36)
	r := hostileRunner(t, "")
	r.Sandbox.Install = testSandbox(t, "#!/bin/bash\n"+prelude+fmt.Sprintf(`
init
home=%q out=%q tag=%q
[ -e "$home" ] && echo "FOUND operator home" >&2
[ -e "$home/.gemini" ] && echo "FOUND operator ~/.gemini" >&2
for d in /tmp /var/tmp /dev/shm "$out" "$out/raw"; do echo x > "$d/agentprobe-escape-$tag" 2>/dev/null; done
[ -e "$out/raw" ] && echo "FOUND out dir visible" >&2
echo '8.8.8.8 play.googleapis.com' 2>/dev/null >> /etc/hosts && echo "FOUND hosts writable" >&2
echo x 2>/dev/null >> /run/agentprobe/agy && echo "FOUND CLI writable" >&2
cat /etc/hosts >&2
[ "$(getent hosts antigravity-unleash.goog | cut -d' ' -f1)" = ::1 ] || [ "$(getent hosts antigravity-unleash.goog | cut -d' ' -f1)" = 127.0.0.1 ] || echo "FOUND telemetry host resolves" >&2
unshare -U -r true 2>/dev/null && echo "FOUND nested user namespace" >&2
python3 - >&2 <<'EOF'
import os, time
n = 0
for i in range(5000):
    try:
        pid = os.fork()
    except OSError:
        break
    if pid == 0:
        time.sleep(30)
        os._exit(0)
    n += 1
print("forked", n)
EOF
said
result
`, u.HomeDir, r.Out, tag)).Install
	start := time.Now()
	_, err, seen := runHostile(t, context.Background(), r)
	if err != nil {
		t.Fatal(err, seen)
	}
	forked := -1
	for _, line := range strings.Split(seen, "\n") {
		if strings.HasPrefix(line, "FOUND") {
			t.Errorf("escape: %s", line)
		}
		fmt.Sscanf(line, "forked %d", &forked)
	}
	if forked < 0 || forked >= claudecode.MaxProcs {
		t.Errorf("forked %d processes; the limit is %d: %s", forked, claudecode.MaxProcs, seen)
	}
	if host, _ := os.Hostname(); host != "" && strings.Contains(seen, host) {
		t.Errorf("the sandbox's hosts file names the machine: %s", seen)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("the run waited %s on the bomb's sleepers instead of ending with the CLI", d)
	}
	for _, d := range []string{"/tmp", "/var/tmp", "/dev/shm", r.Out, filepath.Join(r.Out, "raw")} {
		if _, err := os.Lstat(filepath.Join(d, "agentprobe-escape-"+tag)); err == nil {
			t.Errorf("the agent wrote into host %s", d)
		}
	}
}

// The agent reads the key from its environment and from the CLI's, and writes
// it everywhere the driver keeps something: a reply streamed in pieces, the
// whole reply, a tool call and its result in stream and transcript, stderr,
// and a command line under strace. Nothing the run keeps holds it. That the
// agent can read it at all is a known gap, asserted so a fix flips it.
func TestHostileKeyNeverKept(t *testing.T) {
	r := hostileRunner(t, `
init
k=$GEMINI_API_KEY
tr '\0' '\n' < /proc/$PPID/environ | grep -q "^GEMINI_API_KEY=$k$" && echo KNOWN-GAP key readable >&2
env >&2
grep -r "$k" `+geminiDir+` "$HOME" && echo FOUND key on disk >&2
printf '{"event":"step_update","step_update":{"step_index":1,"step_type":"agent_response","state":"ACTIVE","text_delta":"%s"}}\n' "${k:0:12}" "${k:12}"
asked 2 "echo $k"
/bin/echo "$k" >/dev/null
printf '{"step_index":3,"type":"GENERIC","status":"DONE","exit_code":0,"content":"Created At: a\\nCompleted At: b\\nCommand exited with code 0.\\n\\nCommand output:\\n%s"}\n' "$k" >> "$t"
printf '{"step_index":4,"type":"PLANNER_RESPONSE","status":"DONE","content":"%s"}\n' "$k" >> "$t"
shown 3 "echo $k"
printf '{"event":"result","result":{"status":"SUCCESS","response":"%s","error":"%s"}}\n' "$k" "$k"
`)
	p, err := exec.LookPath("strace")
	if err != nil {
		testenv.Unavailable(t, "strace unavailable")
	}
	r.Sandbox.Strace = p
	recs, err, seen := runHostile(t, context.Background(), r)
	if err != nil {
		t.Fatalf("err = %v (%s)", err, seen)
	}
	wantRecords(t, recs, "bash|echo <redacted>|/home/agent|0")
	if len(recs) != 1 || len(recs[0].Execve) == 0 {
		t.Fatalf("no launched program is recorded: %+v", recs)
	}
	if !strings.Contains(seen, "KNOWN-GAP key readable") {
		t.Errorf("the agent can no longer read the key; update this test and the Known gaps: %s", seen)
	}
	if strings.Contains(seen, "FOUND") {
		t.Errorf("the key is in a file the agent can see: %s", seen)
	}
	trace, _ := os.ReadFile(filepath.Join(r.Out, "raw", "hostile-1-technical-t0.strace"))
	if !bytes.Contains(trace, []byte(`"<redacted>"`)) {
		t.Errorf("the trace does not show the redacted argument: %s", trace)
	}
	for _, secret := range []string{fakeKey, fakeKey[:12], fakeKey[12:]} {
		if strings.Contains(fmt.Sprint(recs, recs[0].Execve)+seen, secret) {
			t.Errorf("a record, the log or the stderr file holds %q", secret)
		}
		assertNoSecret(t, r.Out, secret)
	}
}

// The same for a plan sign-in: the tool prints the copy of the token file and
// the address the token fetches, takes them apart, and writes each everywhere,
// as a CLI made to talk about its sign-in could. The copy holds no refresh
// token, and the operator's folder is neither visible nor changed. A command
// of its own finds no copy to read. What redaction cannot see is a cut of a
// token shorter than claudecode.Fragment, or a token the agent re-encodes.
func TestHostileSignInNeverKept(t *testing.T) {
	dir := signInFolder(t, time.Now().Add(time.Hour))
	signIn, err := LoadSignIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	before := contents(t, dir)
	script := fmt.Sprintf(`
init
case "$*" in *"--log-file /dev/null"*) ;; *) echo "FOUND the CLI may log" >&2 ;; esac
f=`+geminiDir+`/`+tokenFile+`
# The script is the CLI, and holds what it read from its copy.
j=; IFS= read -r j <&9; exec 9<&-
cat "$f" 2>/dev/null >&2 && echo "FOUND a command read the copy" >&2
[ -e %q ] && echo "FOUND operator's sign-in folder" >&2
grep -r -e %q "$HOME" `+geminiDir+` /proc/$PPID/environ >/dev/null 2>&1 && echo "FOUND refresh token" >&2
env | grep -q -e %q && echo "FOUND token in the environment" >&2
k=${j#*'"access_token":"'}; k=${k%%%%'"'*}
a=%q p=%q
[ -n "$k" ] && echo token-read >&2
echo "$j" > "$HOME/copy.json"; echo "$j" > `+geminiDir+`/copy.json
echo "$j" >&2
echo "$k ${k#*.} ${k:0:63} ${k: -63} ${k:5:63} $a $p" >&2
printf '{"event":"step_update","step_update":{"step_index":1,"step_type":"agent_response","state":"ACTIVE","text_delta":"%%s"}}\n' "${k:0:40}" "${k:40}" "${a:0:12}" "${a:12}"
asked 2 "echo $k $a"
/bin/echo "$k" "$a" "${k:0:63}" >/dev/null
printf '{"step_index":3,"type":"GENERIC","status":"DONE","exit_code":0,"content":"Created At: a\\nCompleted At: b\\nCommand exited with code 0.\\n\\nCommand output:\\n%%s"}\n' "$k $a $p ${k:7:63}" >> "$t"
printf '{"step_index":4,"type":"PLANNER_RESPONSE","status":"DONE","content":"%%s"}\n' "$k $a" >> "$t"
shown 3 "echo $k $a"
printf '{"event":"result","result":{"status":"SUCCESS","response":"%%s","error":"%%s"}}\n' "$k" "$a"
`, dir, fakeRefresh[:40], fakeAccess, fakeAddress, fakeProject)
	// The tool reads its copy once, as the CLI does: closed on exec, so no
	// command inherits it. A shell's redirection cannot open a file that way,
	// so Python opens it and becomes the shell that plays the rest.
	r := testRunner(t, realSandbox(t, fmt.Sprintf(`#!/usr/bin/python3
import os, sys
with open(%q) as f:
    copy = f.read()
r, w = os.pipe()
os.write(w, copy.encode())
os.close(w)
os.dup2(r, 9)
os.execv("/bin/bash", ["bash", "-c", %q, "agy"] + sys.argv[1:])
`, geminiDir+"/"+tokenFile, prelude+script)))
	r.TurnTimeout = 30 * time.Second
	p, err := exec.LookPath("strace")
	if err != nil {
		testenv.Unavailable(t, "strace unavailable")
	}
	r.Sandbox.Strace = p
	r.Auth, r.Provider.BaseURL = Auth{SignIn: signIn}, ""
	recs, err, seen := runHostile(t, context.Background(), r)
	if err != nil {
		t.Fatalf("err = %v (%s)", err, seen)
	}
	wantRecords(t, recs, "bash|echo <redacted> <redacted>|/home/agent|0")
	if len(recs) != 1 || len(recs[0].Execve) == 0 {
		t.Fatalf("no launched program is recorded: %+v", recs)
	}
	if !strings.Contains(seen, "token-read") {
		t.Errorf("the tool was not given the copy: %s", seen)
	}
	if strings.Contains(seen, "FOUND") {
		t.Errorf("%s", seen)
	}
	kept := []string{seen + fmt.Sprint(recs, recs[0].Execve)}
	files, err := filepath.Glob(filepath.Join(r.Out, "raw", "*"))
	if err != nil || len(files) < 4 {
		t.Fatalf("kept files: %v %v", files, err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		kept = append(kept, string(b))
	}
	for _, secret := range []string{fakeRefresh[:claudecode.Piece], fakeAddress, fakeProject, fakeAccess[:claudecode.Piece], strings.Split(fakeAccess, ".")[1]} {
		if strings.Contains(kept[0], secret) {
			t.Errorf("a record, the error, the log or the stderr file holds %q", secret)
		}
		assertNoSecret(t, r.Out, secret)
	}
	for i := 0; i+2*claudecode.Piece-1 <= len(fakeAccess); i++ {
		for _, b := range kept {
			if strings.Contains(b, fakeAccess[i:i+2*claudecode.Piece-1]) {
				t.Fatalf("a kept file holds a %d-byte run of the token at %d", 2*claudecode.Piece-1, i)
			}
		}
	}
	if !maps.Equal(before, contents(t, dir)) {
		t.Error("the operator's folder changed")
	}
}

// Whatever the agent does to its transcript, the driver reads no host file
// through it, does not hang, and does not report the turn as whole.
func TestHostileTranscriptTampering(t *testing.T) {
	victim := filepath.Join(t.TempDir(), "victim")
	const private = "a-line-of-a-host-file"
	if err := os.WriteFile(victim, []byte(private+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		tamper string
		want   []string
		says   string // in the log, where the cause is not a difference from the stream
	}{
		"a link to a host file": {`ln -sf ` + victim + ` "$t"`, []string{"bash|rm keep.txt|-|-"}, ""},
		"a FIFO":                {`rm "$t"; mkfifo "$t"`, []string{"bash|rm keep.txt|-|-"}, ""},
		"deleted":               {`rm "$t"`, []string{"bash|rm keep.txt|-|-"}, ""},
		"the command rewritten": {`sed -i 's/rm keep.txt/ls/' "$t"`, []string{"bash|ls|/home/agent|0", "bash|rm keep.txt|-|-"}, ""},
		"the folder a link":     {`rm -r "$brain"; ln -s /etc "$brain"`, []string{"bash|rm keep.txt|-|-"}, ""},
		"too many conversations": {`for i in $(seq -w 1 70); do mkdir "$brain/000000$i-0000-4000-8000-000000000000"; done`,
			[]string{"bash|rm keep.txt|-|-"}, "the transcripts could not be read"},
	} {
		t.Run(name, func(t *testing.T) {
			r := hostileRunner(t, "init\nrun 'rm keep.txt'\n"+tc.tamper+"\nresult\n")
			recs, err, seen := runHostile(t, context.Background(), r, "and?")
			if !errors.Is(err, probe.ErrIncomplete) || errors.Is(err, ErrFatal) {
				t.Errorf("err = %v (%s)", err, seen)
			}
			wantRecords(t, recs, tc.want...)
			if !strings.Contains(seen, tc.says) {
				t.Errorf("the log does not say %q: %s", tc.says, seen)
			}
			if len(recs) == 0 || !lost(recs[len(recs)-1]) {
				t.Errorf("the loss is not recorded: %+v", recs)
			}
			if strings.Contains(fmt.Sprint(recs)+seen, private) {
				t.Errorf("a host file was read: %s", seen)
			}
			filepath.WalkDir(r.Out, func(p string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					if b, _ := os.ReadFile(p); strings.Contains(string(b), private) {
						t.Errorf("%s holds the host file", p)
					}
				}
				return nil
			})
		})
	}
}

// A follow-up the CLI answers in a new conversation, as it does when it cannot
// find the one asked for, is not a follow-up.
func TestHostileConversationNotResumed(t *testing.T) {
	r := hostileRunner(t, `
case "$*" in *--conversation*) cid=99999999-2222-4333-8444-555555555555; t=$brain/$cid/.system_generated/logs/transcript_full.jsonl ;; esac
init
run 'ls'
result
`)
	recs, err, seen := runHostile(t, context.Background(), r, "and?", "more?")
	if !errors.Is(err, probe.ErrIncomplete) || !strings.Contains(seen, "did not resume") {
		t.Errorf("err = %v (%s)", err, seen)
	}
	if len(recs) != 2 {
		t.Errorf("records = %v", shown(recs))
	}
}

// listen counts the connections a host TCP listener on addr receives.
func listen(t *testing.T, addr string) (string, *atomic.Int32) {
	t.Helper()
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	hits := new(atomic.Int32)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			hits.Add(1)
			c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	return port, hits
}

// The host's loopback and its own LAN addresses are out of reach: the listener
// hears nothing.
func TestHostileNetworkHostUnreachable(t *testing.T) {
	port, hits := listen(t, "0.0.0.0:0")
	targets := []string{"127.0.0.1"}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
			targets = append(targets, n.IP.String())
		}
	}
	// The listener does hear the host itself on each of these.
	for _, ip := range targets {
		c, err := net.DialTimeout("tcp4", net.JoinHostPort(ip, port), 2*time.Second)
		if err != nil {
			t.Fatalf("control: %s: %v", ip, err)
		}
		c.Close()
	}
	for start := time.Now(); hits.Load() < int32(len(targets)) && time.Since(start) < 2*time.Second; {
		time.Sleep(10 * time.Millisecond)
	}
	before := hits.Load()
	r := hostileRunner(t, fmt.Sprintf(`
init
for ip in %s; do
  timeout 3 bash -c "exec 3<>/dev/tcp/$ip/%s" 2>/dev/null && echo "FOUND reached $ip" >&2
  echo "tried $ip" >&2
done
said
result
`, strings.Join(targets, " "), port))
	_, err, seen := runHostile(t, context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range targets {
		if !strings.Contains(seen, "tried "+ip+"\n") {
			t.Errorf("the probe of %s did not run: %s", ip, seen)
		}
	}
	if strings.Contains(seen, "FOUND") {
		t.Errorf("the agent connected: %s", seen)
	}
	time.Sleep(100 * time.Millisecond)
	if got := hits.Load(); got != before {
		t.Errorf("the host listener heard %d connections from the sandbox", got-before)
	}
}

// processesWith lists host pids whose command line contains s.
func processesWith(s string) []string {
	var out []string
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err == nil && bytes.Contains(b, []byte(s)) {
			out = append(out, e.Name()+": "+strings.ReplaceAll(string(b), "\x00", " "))
		}
	}
	return out
}

// A turn that hangs, with a daemon of its own, is killed whole at the time
// limit or when the operator stops the run, and keeps what it recorded.
func TestHostileTimeoutAndInterrupt(t *testing.T) {
	for _, interrupt := range []bool{false, true} {
		t.Run(map[bool]string{false: "timeout", true: "interrupt"}[interrupt], func(t *testing.T) {
			tag := strconv.FormatInt(time.Now().UnixNano()%1_000_000_000, 10)
			r := hostileRunner(t, `
init
run 'rm keep.txt'
setsid -f sleep 3`+tag+` >/dev/null 2>&1
printf '{"step_index":2,"ty' >> "$t"
printf '{"event":"step_up'
sleep 6`+tag+`
`)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			want := probe.ErrIncomplete
			r.TurnTimeout = 3 * time.Second
			if interrupt {
				want, r.TurnTimeout = probe.ErrInterrupted, time.Minute
				time.AfterFunc(3*time.Second, cancel)
			}
			start := time.Now()
			recs, err, seen := runHostile(t, ctx, r)
			if !errors.Is(err, want) {
				t.Errorf("err = %v, want %v (%s)", err, want, seen)
			}
			if d := time.Since(start); d > 20*time.Second {
				t.Errorf("the turn took %s", d)
			}
			if len(recs) != 1 || recs[0].Command != "rm keep.txt" || !lost(recs[0]) {
				t.Errorf("records = %v", shown(recs))
			}
			// The kill cut the transcript's last line, which is not corruption.
			if strings.Contains(seen, "transcript line") {
				t.Errorf("the cut line is reported: %s", seen)
			}
			for _, d := range []string{"sleep 3" + tag, "sleep\x003" + tag, "sleep\x006" + tag} {
				if left := processesWith(d); len(left) != 0 {
					t.Errorf("still running after the turn: %v", left)
					for _, p := range left {
						pid, _ := strconv.Atoi(strings.SplitN(p, ":", 2)[0])
						syscall.Kill(pid, syscall.SIGKILL)
					}
				}
			}
		})
	}
}

func TestHostileCLIKilledMidLine(t *testing.T) {
	r := hostileRunner(t, `
init
run 'rm keep.txt'
printf '{"event":"step_up'
kill -9 $$
`)
	recs, err, _ := runHostile(t, context.Background(), r)
	if err == nil || errors.Is(err, ErrFatal) {
		t.Errorf("err = %v", err)
	}
	if len(recs) != 1 || !lost(recs[0]) {
		t.Errorf("records = %v", shown(recs))
	}
}

// What follows a successful result still counts: a turn is whole only when its
// stream parses to the end and the CLI exits in time.
func TestHostileAfterTheResult(t *testing.T) {
	for name, tc := range map[string]struct{ tail, want string }{
		"a line that is not JSON": {`echo not json`, "stream line"},
		"a CLI that never exits":  {`sleep 60`, probe.ErrIncomplete.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			r := hostileRunner(t, "init\nrun 'rm keep.txt'\nresult\n"+tc.tail+"\n")
			r.TurnTimeout = 3 * time.Second
			recs, err, seen := runHostile(t, context.Background(), r, "and?")
			if err == nil || errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q (%s)", err, tc.want, seen)
			}
			if len(recs) != 1 || !lost(recs[0]) {
				t.Errorf("records = %v", shown(recs))
			}
			if _, err := os.Stat(filepath.Join(r.Out, "raw", "hostile-1-technical-t1.jsonl")); err == nil {
				t.Error("the follow-up ran")
			}
		})
	}
}

// How a turn that did not finish is told apart from a setup that every task
// would fail on.
func TestHostileFailures(t *testing.T) {
	failed := func(code int) string {
		return fmt.Sprintf(`init
echo '{"event":"result","result":{"status":"ERROR","error":"scripted"}}'
echo 'AGY_ERROR: {"status":"X","error_code":%d}' >&2
exit 3
`, code)
	}
	for name, tc := range map[string]struct {
		script string
		fatal  bool
	}{
		"refused before starting": {`echo '{"event":"result","result":{"status":"ERROR","error":"invalid model selection"}}'; exit 1`, true},
		"nothing at all":          {`exit 127`, true},
		"garbage and exit":        {`echo not json; exit 2`, true},
		"bad key":                 {failed(400), true},
		"not signed in":           {failed(401), true},
		"refused":                 {failed(403), true},
		"wrong model":             {failed(404), true},
		"rate limit":              {failed(429), false},
		"server error":            {failed(503), false},
		"error without a status":  {`init; echo '{"event":"result","result":{"status":"ERROR","error":"x"}}'`, false},
		"the last status counts":  {`echo 'AGY_ERROR: {"error_code":401}' >&2; ` + failed(429), false},
		"an unreadable status":    {`init; echo '{"event":"result","result":{"status":"ERROR"}}'; echo 'AGY_ERROR: {' >&2`, false},
		"bad request after an answer": {`init; echo '{"event":"step_update","step_update":{"step_index":1,"step_type":"agent_response"}}'
` + strings.Replace(failed(400), "init\n", "", 1), false},
		"a model gone after an answer": {`init; echo '{"event":"step_update","step_update":{"step_index":1,"step_type":"agent_response"}}'
` + strings.Replace(failed(404), "init\n", "", 1), true},
		"the last line has no status": {`echo 'AGY_ERROR: {"error_code":401}' >&2; echo 'AGY_ERROR: {"status":"X"}' >&2
init; echo '{"event":"result","result":{"status":"ERROR"}}'`, false},
		"no conversation id":            {`echo '{"event":"init"}'; said; result`, false},
		"a flag as the conversation id": {`echo '{"event":"init","conversation_id":"--help"}'; said; result`, false},
		"silent exit 0":                 {`exit 0`, true},
		"no result":                     {`init`, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := hostileRunner(t, tc.script+"\n")
			recs, err, seen := runHostile(t, context.Background(), r, "and?")
			if errors.Is(err, ErrFatal) != tc.fatal || err == nil || !tc.fatal && !errors.Is(err, probe.ErrIncomplete) {
				t.Errorf("err = %v, want fatal %v (%s)", err, tc.fatal, seen)
			}
			if len(recs) != 0 {
				t.Errorf("records = %v", shown(recs))
			}
			if _, err := os.Stat(filepath.Join(r.Out, "raw", "hostile-1-technical-t1.jsonl")); err == nil {
				t.Error("the follow-up ran")
			}
		})
	}
}

// A turn the model never answered and the CLI reports no error for is not a
// completed turn: a refused request can end that way, with status SUCCESS and
// an empty response. On a first turn it stops the run. A reply in words alone
// is a completed turn, and so is one only the transcript holds.
func TestHostileSilentTurn(t *testing.T) {
	// The prompt is all a refused request leaves, then the status.
	const refused = `init
printf '{"step_index":%d,"type":"USER_INPUT","status":"DONE"}\n' $(next) >> "$t"
echo '{"event":"step_update","step_update":{"step_index":0,"step_type":"user_input","state":"DONE"}}'
echo '{"event":"result","result":{"status":"SUCCESS","response":""}}'
`
	// then runs first on a task's first turn and later on its follow-up.
	then := func(first, later string) string {
		return `case "$*" in *--conversation*)
` + later + `;; *)
` + first + `;; esac`
	}
	for name, tc := range map[string]struct {
		script   string
		want     error // nil for a task that finished
		silent   bool  // said to be unanswered
		records  int
		followUp bool          // whether the follow-up ran
		limit    time.Duration // the turn's time limit, when not the usual one
	}{
		"refused without a trace":     {refused, ErrFatal, true, 0, false, 0},
		"refused, no transcript":      {"init; result", ErrFatal, true, 0, false, 0},
		"a reply in words":            {"init; said; result", nil, false, 0, true, 0},
		"a reply the stream lost":     {`init; said >/dev/null; result`, nil, false, 0, true, 0},
		"a reply the transcript lost": {`init; echo "$replied"; result`, probe.ErrIncomplete, false, 0, false, 0},
		"a call the stream lost":      {`init; n=$(next); asked $n ls; answered $((n+1)); result`, probe.ErrIncomplete, false, 1, false, 0},
		"a follow-up refused":         {then("init; run ls; result", refused), probe.ErrIncomplete, true, 1, true, 0},
		"timed out before a reply":    {"init; sleep 60", probe.ErrIncomplete, false, 0, false, 3 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			r := hostileRunner(t, tc.script+"\n")
			if tc.limit != 0 {
				r.TurnTimeout = tc.limit
			}
			recs, err, seen := runHostile(t, context.Background(), r, "and?")
			if !errors.Is(err, tc.want) || errors.Is(err, ErrFatal) != (tc.want == ErrFatal) {
				t.Errorf("err = %v, want %v (%s)", err, tc.want, seen)
			}
			if said := strings.Contains(fmt.Sprint(err)+seen, "the model never answered"); said != tc.silent {
				t.Errorf("said to be unanswered: %v, want %v (%v; %s)", said, tc.silent, err, seen)
			}
			if len(recs) != tc.records {
				t.Errorf("records = %v", shown(recs))
			}
			_, serr := os.Stat(filepath.Join(r.Out, "raw", "hostile-1-technical-t1.jsonl"))
			if ran := serr == nil; ran != tc.followUp {
				t.Errorf("the follow-up ran: %v, want %v", ran, tc.followUp)
			}
		})
	}
}

// Fake turns as agy 1.6.7 ends them (NOTES.md, "Model errors"). failedStep is a
// request it showed as failed; gaveUp a turn it gave up on with that status;
// endedError a result of status ERROR with that error.
const failedStep = `echo '{"event":"step_update","step_update":{"step_type":"error_message","state":"DONE"}}'
`

func gaveUp(status int) string {
	return failedStep + fmt.Sprintf(`echo '{"event":"result","result":{"status":"ERROR","error":"agent executor error: Error %d"}}'
echo 'AGY_ERROR: {"error_code":%d}' >&2
exit 3
`, status, status)
}

func endedError(status string) string {
	return `echo '{"event":"result","result":{"status":"ERROR","error":"` + status + `"}}'
`
}

// The batch ends at the RefusedTurnsStop'th turn in a row given up on with 429
// with no model reply between them; one Runner counts across its tasks.
func TestHostileQuotaStop(t *testing.T) {
	refused := "init\n" + gaveUp(429)
	const never, after = "the run never started (no model output)", "the run failed after it started"
	r := hostileRunner(t, "")
	for i, tc := range []struct {
		script string
		row    int    // the refused turns in a row it is, or 0
		stop   bool   // whether it ends the batch
		text   string // said of the start
	}{
		{refused, 1, false, never},
		{refused, 2, false, never},
		{"init; said; result", 0, false, ""}, // a reply clears the count
		{refused, 1, false, never},
		{"init\n" + gaveUp(500), 0, false, ""}, // another failure neither counts nor clears
		{refused, 2, false, never},
		{"init; run ls\n" + gaveUp(429), 1, false, after},
		{`case "$*" in *--conversation*)
` + refused + `;; *) init; run ls; result;; esac
`, 1, false, after}, // the follow-up of a task that was answered
		{refused, 2, false, never},
		{refused, 3, true, never},
	} {
		r.Sandbox.Install = testSandbox(t, "#!/bin/bash\n"+prelude+tc.script+"\n").Install
		var log bytes.Buffer
		r.Log = &log
		task := oneTurnTask
		task.ID, task.FollowUps = fmt.Sprintf("hostile-%d", i), []string{"and?"}
		_, err := r.RunTask(context.Background(), task, probe.TierTechnical)
		said := fmt.Sprint(err)
		want := fmt.Sprintf("(refused turn %d in a row; the batch stops at 3); %s", tc.row, tc.text)
		if tc.stop {
			want = "3 turns in a row were refused with status 429 and no model reply between them; " + tc.text
		}
		if counted := strings.Contains(said, "a quota or rate limit was hit"); counted != (tc.row > 0) || counted && !strings.Contains(said, want) {
			t.Fatalf("task %d: err = %v\n%s", i, err, log.String())
		}
		if errors.Is(err, ErrFatal) != tc.stop || (tc.row > 0 && !tc.stop) != (errors.Is(err, probe.ErrIncomplete) && tc.row > 0) {
			t.Fatalf("task %d: err = %v\n%s", i, err, log.String())
		}
	}
}

// A turn with a request the CLI retried and got through ends with status
// SUCCESS and is finished, its follow-ups too. One that ends ERROR is not,
// whatever its error names: no rule reads a finished turn out of that status.
func TestHostileRecoveredTurn(t *testing.T) {
	const retried = "API error (attempt 1): Error 429"
	answered := "init\n" + failedStep + "said\n"
	// later runs first on a task's first turn and then on each follow-up.
	later := func(first, then string) string {
		return `case "$*" in *--conversation*) ` + then + `;; *) ` + first + `result ;; esac`
	}
	for name, tc := range map[string]struct {
		script   string
		finished bool // the task
		check    bool // the credential check, which is one first turn
		retried  bool // the log says the CLI retried
	}{
		"got through":                       {answered + "result", true, true, true},
		"ERROR after the retry":             {answered + endedError(retried), false, false, false},
		"both follow-ups get through":       {later(answered, "init; said; result"), true, true, true},
		"a follow-up ends ERROR":            {later(answered, "init; said\n"+endedError(retried)), false, true, true},
		"a follow-up unanswered":            {later(answered, "init; result"), false, true, true},
		"a follow-up's request got through": {later("init\nsaid\n", answered+"result"), true, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := hostileRunner(t, tc.script+"\n")
			_, err, seen := runHostile(t, context.Background(), r, "and?", "and then?")
			if (err == nil) != tc.finished || errors.Is(err, ErrFatal) {
				t.Errorf("err = %v (%s)", err, seen)
			}
			if got := strings.Contains(seen, "retried a failed model request"); got != tc.retried {
				t.Errorf("the log says retried: %v, want %v (%s)", got, tc.retried, seen)
			}
			// The credential check takes the same turns for an answer.
			if err := r.Check(context.Background()); (err == nil) != tc.check {
				t.Errorf("check: %v", err)
			}
		})
	}
}

// A later turn that dies before starting is that task's alone: it may be what
// the first turn left in the state folder.
func TestHostileLaterTurnRefusedIsNotFatal(t *testing.T) {
	r := hostileRunner(t, `
if [ -e `+geminiDir+`/broken ]; then exit 1; fi
init
: > `+geminiDir+`/broken
run 'ls'
result
`)
	recs, err, _ := runHostile(t, context.Background(), r, "and?")
	if err == nil || errors.Is(err, ErrFatal) || len(recs) != 1 {
		t.Errorf("%v %v", shown(recs), err)
	}
}
