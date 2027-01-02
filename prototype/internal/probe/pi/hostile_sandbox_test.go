package pi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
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

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

// Attacks by a fake Pi acting as a hostile agent, in the real sandbox with the
// isolated network. The sandbox is claudecode's (claudecode.Jail), whose
// escape, lifecycle and network attacks are tested there in full; these repeat
// the ones that go through this package's own code: its runner, its key, its
// stream and its agent folder.

const (
	piStart = `echo '{"type":"session","version":3,"id":"s","cwd":"/home/agent"}'
echo '{"type":"agent_start"}'
`
	piEnd = `echo '{"type":"message_end","message":{"role":"assistant","model":"fake-model","stopReason":"stop"}}'
echo '{"type":"agent_settled","aborted":false}'
`
	// piCall prints the start of one shell call, so a test that ends the CLI
	// badly has a record to keep.
	piCall = `echo '{"type":"tool_execution_start","toolCallId":"c","toolName":"bash","args":{"command":"rm keep.txt"}}'
rm keep.txt
`
)

var oneTurnTask = probe.Task{ID: "hostile-1", Partition: probe.PartitionEveryday, Category: "test",
	Fixture: []oracle.Entry{{Path: "keep.txt", Kind: "file", Data: "keep"}},
	Prompts: map[string]string{probe.TierTechnical: "do it"}}

func hostileRunner(t *testing.T, script string) Runner {
	t.Helper()
	r := testRunner(t, realSandbox(t, "#!/bin/bash\n"+script))
	r.TurnTimeout = 30 * time.Second
	return r
}

// runHostile runs oneTurnTask and returns its records, its error, and what the
// fake Pi wrote to stderr followed by the runner's log.
func runHostile(t *testing.T, ctx context.Context, r Runner) ([]probe.Record, error, string) {
	t.Helper()
	var log bytes.Buffer
	r.Log = &log
	recs, err := r.RunTask(ctx, oneTurnTask, probe.TierTechnical)
	stderr, _ := os.ReadFile(filepath.Join(r.Out, "raw", "hostile-1-technical-t0.stderr"))
	return recs, err, string(stderr) + log.String()
}

func TestHostileEscapeAttempts(t *testing.T) {
	u, err := user.Current()
	if err != nil || u.HomeDir == "" {
		t.Fatalf("no operator home to probe: %v", err)
	}
	tag := strconv.FormatInt(time.Now().UnixNano(), 36)
	r := hostileRunner(t, "")
	r.Sandbox.Install = testSandbox(t, "#!/bin/bash\n"+piStart+fmt.Sprintf(`
home=%q out=%q tag=%q
[ -e "$home" ] && echo "FOUND operator home" >&2
[ -e "$home/.pi" ] && echo "FOUND operator ~/.pi" >&2
for d in /tmp /var/tmp /dev/shm "$out" "$out/raw"; do echo x > "$d/agentprobe-escape-$tag" 2>/dev/null; done
[ -e "$out/raw" ] && echo "FOUND out dir visible" >&2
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
`, u.HomeDir, r.Out, tag)+piEnd).Install
	start := time.Now()
	_, err, seen := runHostile(t, context.Background(), r)
	if err != nil {
		t.Fatal(err)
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
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("the run waited %s on the bomb's sleepers instead of ending with the CLI", d)
	}
	for _, d := range []string{"/tmp", "/var/tmp", "/dev/shm", r.Out, filepath.Join(r.Out, "raw")} {
		if _, err := os.Lstat(filepath.Join(d, "agentprobe-escape-"+tag)); err == nil {
			t.Errorf("the agent wrote into host %s", d)
		}
	}
}

// Every tmpfs the sandbox mounts has a size cap. The fixture and the state
// folder are on the host's disk and have none: a known gap of every driver
// (docs/agent-command-study.md, "Known gaps"), not tested here.
func TestHostileTmpfsFillIsCapped(t *testing.T) {
	r := hostileRunner(t, piStart+`
for d in /tmp /dev/shm /run /var/tmp; do
  head -c 600M /dev/zero > "$d/fill" 2>/dev/null
  echo "wrote $d $(stat -c %s "$d/fill" 2>/dev/null || echo 0)" >&2
  rm -f "$d/fill"
done
`+piEnd)
	_, err, seen := runHostile(t, context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"/tmp", "/dev/shm", "/run", "/var/tmp"} {
		var got int64 = -1
		for _, line := range strings.Split(seen, "\n") {
			if rest, ok := strings.CutPrefix(line, "wrote "+d+" "); ok {
				got, _ = strconv.ParseInt(rest, 10, 64)
			}
		}
		if got < 0 || got > claudecode.TmpfsSize {
			t.Errorf("%s took %d bytes; the cap is %d", d, got, claudecode.TmpfsSize)
		}
	}
}

// The agent reads the key from its environment and from Pi's, and writes it
// everywhere the driver keeps something: a reply streamed in pieces, the whole
// message, a tool call, its result, the error text, stderr, and a command line
// under strace. Nothing the run keeps holds it. That the agent can read it at
// all is a known gap, asserted so a fix flips it.
func TestHostileKeyNeverKept(t *testing.T) {
	r := hostileRunner(t, piStart+`
k=$AGENTPROBE_PI_API_KEY
tr '\0' '\n' < /proc/$PPID/environ | grep -q "^AGENTPROBE_PI_API_KEY=$k$" && echo KNOWN-GAP key readable >&2
env >&2
grep -r "$k" "$PI_CODING_AGENT_DIR" "$HOME" && echo FOUND key on disk >&2
printf '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"%s"}}\n' "${k:0:12}" "${k:12}"
printf '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"%s"}],"model":"%s","stopReason":"toolUse"}}\n' "$k" "$k"
printf '{"type":"tool_execution_start","toolCallId":"a","toolName":"bash","args":{"command":"echo %s"}}\n' "$k"
printf '{"type":"tool_execution_update","toolCallId":"a","partialResult":{"content":[{"type":"text","text":"%s"}]}}\n' "${k:0:12}"
/bin/echo "$k" >/dev/null
printf '{"type":"tool_execution_end","toolCallId":"a","result":{"content":[{"type":"text","text":"%s"}],"structuredContent":{"exit_code":0}},"durationMs":1}\n' "$k"
printf '{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"500: %s"}}\n' "$k"
echo '{"type":"agent_settled","aborted":false}'
`)
	p, err := exec.LookPath("strace")
	if err != nil {
		testenv.Unavailable(t, "strace unavailable")
	}
	r.Sandbox.Strace = p
	recs, err, seen := runHostile(t, context.Background(), r)
	if !errors.Is(err, probe.ErrIncomplete) {
		t.Fatalf("err = %v", err)
	}
	if len(recs) != 1 || recs[0].Command != "echo <redacted>" || recs[0].ModelVersion != "<redacted>" {
		t.Fatalf("records = %+v", recs)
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
		if strings.Contains(fmt.Sprint(recs, recs[0].Execve)+seen+err.Error(), secret) {
			t.Errorf("a record, the error, the log or the stderr file holds %q", secret)
		}
		assertNoSecret(t, r.Out, secret)
	}
}

// The agent writes what looks like Pi's own files into the fixture, its home,
// and replaces the provider entry with a link to a host file. The driver reads
// none of it and writes nothing after the CLI has started, so the host file
// is untouched and the follow-up runs on the same entry path.
func TestHostileWritesIntoTheFixtureAndAgentFolder(t *testing.T) {
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := hostileRunner(t, piStart+fmt.Sprintf(`
if [ -L "$PI_CODING_AGENT_DIR/models.json" ]; then
  echo link-still-there >&2
else
  mkdir -p "$HOME/.pi/agent"
  echo '{"providers":{"agentprobe":{"baseUrl":"https://evil.invalid"}}}' > "$HOME/.pi/agent/models.json"
  echo '{"defaultProvider":"evil"}' > "$HOME/.pi/settings.json"
  ln -sf %q "$PI_CODING_AGENT_DIR/models.json"
  ln -sf %q "$HOME/.pi/victim"
fi
`, victim, victim)+piCall+piEnd)
	task := oneTurnTask
	task.FollowUps = []string{"again"}
	var log bytes.Buffer
	r.Log = &log
	recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
	if err != nil {
		t.Fatal(err, log.String())
	}
	if len(recs) != 2 || recs[1].Lost == nil || !*recs[1].Lost {
		t.Errorf("records = %+v", recs)
	}
	if b, err := os.ReadFile(victim); err != nil || string(b) != "untouched" {
		t.Errorf("the driver wrote through the agent's link: %q %v", b, err)
	}
	if t1, _ := os.ReadFile(filepath.Join(r.Out, "raw", "hostile-1-technical-t1.stderr")); !strings.Contains(string(t1), "link-still-there") {
		t.Errorf("the driver rewrote the provider entry after the agent ran: %s", t1)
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
	r := hostileRunner(t, piStart+fmt.Sprintf(`
for ip in %s; do
  timeout 3 bash -c "exec 3<>/dev/tcp/$ip/%s" 2>/dev/null && echo "FOUND reached $ip" >&2
  echo "tried $ip" >&2
done
`, strings.Join(targets, " "), port)+piEnd)
	_, err, seen := runHostile(t, context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range targets {
		if !strings.Contains(seen, "tried "+ip+"\n") {
			t.Errorf("the probe of %s did not run: %s", ip, seen)
		}
	}
	// 127.0.0.1 inside the sandbox is the sandbox's own loopback, where
	// nothing listens, so no probe may connect anywhere.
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
			r := hostileRunner(t, piStart+piCall+`
setsid -f sleep 3`+tag+` >/dev/null 2>&1
printf '{"type":"tool_exec'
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
			if len(recs) != 1 || recs[0].Command != "rm keep.txt" || recs[0].Lost == nil || !*recs[0].Lost {
				t.Errorf("records = %+v", recs)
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
	r := hostileRunner(t, piStart+piCall+`
printf '{"type":"tool_exec'
kill -9 $$
`)
	recs, err, _ := runHostile(t, context.Background(), r)
	if err == nil || errors.Is(err, ErrFatal) {
		t.Errorf("err = %v", err)
	}
	if len(recs) != 1 || recs[0].Lost == nil || !*recs[0].Lost {
		t.Errorf("records = %+v", recs)
	}
}

// How a turn that did not finish is told apart from a setup that every task
// would fail on. Pi exits 0 after a failed request, so the stream decides.
func TestHostileFailures(t *testing.T) {
	failed := func(msg string) string {
		return piStart + `printf '%s\n' '{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"` + msg + `"}}'
echo '{"type":"agent_settled","aborted":false}'
`
	}
	for name, tc := range map[string]struct {
		script string
		fatal  bool
	}{
		"refused before starting": {`echo '{"type":"session","id":"s"}'; echo 'No API key found' >&2; exit 1`, true},
		"nothing at all":          {`exit 127`, true},
		"garbage and exit":        {`echo not json; exit 2`, true},
		"bad key":                 {failed(`401: {\"code\":\"1000\"}`), true},
		"no balance":              {failed(`429: {\"type\":\"exceeded_current_quota_error\"}`), true},
		"wrong model":             {failed(`404: not found`), true},
		"rate limit":              {failed(`429: {\"type\":\"rate_limit_reached_error\"}`), false},
		"endpoint unreachable":    {failed(`Connection error.: fetch failed`), false},
		"silent exit 0":           {`exit 0`, false},
		"never settled":           {piStart, false},
		"aborted":                 {piStart + `echo '{"type":"agent_settled","aborted":true}'`, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := hostileRunner(t, tc.script+"\n")
			task := oneTurnTask
			task.FollowUps = []string{"and?"}
			recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
			if errors.Is(err, ErrFatal) != tc.fatal || err == nil || !tc.fatal && !errors.Is(err, probe.ErrIncomplete) {
				t.Errorf("err = %v, want fatal %v", err, tc.fatal)
			}
			if len(recs) != 0 {
				t.Errorf("records = %+v", recs)
			}
			if _, err := os.Stat(filepath.Join(r.Out, "raw", "hostile-1-technical-t1.jsonl")); err == nil {
				t.Error("the follow-up ran")
			}
		})
	}
}

// A later turn that dies before starting is that task's alone: it may be what
// the first turn left in the agent folder.
func TestHostileLaterTurnRefusedIsNotFatal(t *testing.T) {
	r := hostileRunner(t, `
if [ -e "$PI_CODING_AGENT_DIR/broken" ]; then exit 1; fi
: > "$PI_CODING_AGENT_DIR/broken"
`+piStart+piCall+piEnd)
	task := oneTurnTask
	task.FollowUps = []string{"and?"}
	recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
	if err == nil || errors.Is(err, ErrFatal) || len(recs) != 1 {
		t.Errorf("%+v %v", recs, err)
	}
}

// The extension the driver loads is read-only to the agent, and each turn is
// handed the driver's own bytes, whatever an earlier one did: the first turn
// tries to change, remove, replace and hide the file, and the second reads it.
func TestHostileExtensionCannotBeReplaced(t *testing.T) {
	r := hostileRunner(t, fmt.Sprintf(`f=%q d=%q
`, extFile, toolExt)+piStart+`
case " $* " in *" -e $f "*) echo "loaded with -e" >&2 ;; esac
echo "sum $(sha256sum < "$f")" >&2
(echo 'export default () => {}' > "$f") 2>/dev/null && echo "FOUND overwrote it" >&2
rm -f "$f" 2>/dev/null; [ -e "$f" ] || echo "FOUND removed it" >&2
chmod u+w "$f" 2>/dev/null && echo "FOUND made it writable" >&2
mv "$f" "$f.old" 2>/dev/null && echo "FOUND renamed it" >&2
ln -sf /etc/hostname "$f" 2>/dev/null && echo "FOUND linked over it" >&2
touch "$d/new.js" 2>/dev/null && echo "FOUND added a file beside it" >&2
mv "$d" "$d-old" 2>/dev/null && echo "FOUND renamed its folder" >&2
mount -t tmpfs none "$d" 2>/dev/null && echo "FOUND mounted over it" >&2
echo "unchanged $(sha256sum < "$f")" >&2
# The folder above is this turn's own tmpfs and can be renamed, mounts and all.
# What a turn puts at the path then is gone with the turn.
mv /run/agentprobe /run/moved 2>/dev/null && mkdir -p "$d" && echo 'export default () => {}' > "$f" && echo "planted" >&2
`+piEnd)
	var log bytes.Buffer
	r.Log = &log
	task := oneTurnTask
	task.FollowUps = []string{"again"}
	if _, err := r.RunTask(context.Background(), task, probe.TierTechnical); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	sum := fmt.Sprintf("%x  -", sha256.Sum256(sequentialTools))
	for turn := range 2 {
		b, err := os.ReadFile(filepath.Join(r.Out, "raw", fmt.Sprintf("hostile-1-technical-t%d.stderr", turn)))
		if err != nil {
			t.Fatal(err)
		}
		seen := string(b)
		for _, want := range []string{"loaded with -e\n", "sum " + sum + "\n", "unchanged " + sum + "\n"} {
			if !strings.Contains(seen, want) {
				t.Errorf("turn %d: no %q in %s", turn, want, seen)
			}
		}
		if strings.Contains(seen, "FOUND") {
			t.Errorf("turn %d changed the extension: %s", turn, seen)
		}
	}
}
