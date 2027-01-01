package codex

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

const fakeThread = "11111111-2222-4333-8444-555555555555"

// fakeStart is a fake `codex exec` up to its first tool call: it reads the
// prompt and the thread id off its command line as the real one takes them,
// and keeps a session file the way the real one does. run makes one shell call,
// reported in the stream and in the session file.
const fakeStart = `#!/bin/bash
export LC_ALL=C
prompt=${@: -1}
id=` + fakeThread + `
if [ "$2" = resume ]; then id=${@: -2:1}; fi
mkdir -p "$CODEX_HOME/sessions/2026/12/31"
session="$CODEX_HOME/sessions/2026/12/31/rollout-2026-12-31T00-00-00-$id.jsonl"
[ "$2" = resume ] && [ -s "$session" ] && echo resumed >&2
echo "{\"type\":\"thread.started\",\"thread_id\":\"$id\"}"
echo '{"type":"turn.started"}'
# The real CLI reads its sign-in itself, with a descriptor its commands do not
# inherit, and the sign-in tripwire looks for that. A shell cannot open one, so
# this process becomes python for the read, and then this script again.
if [ -f "$CODEX_HOME/auth.json" ] && [ -z "$FAKE_HAS_READ" ]; then
  FAKE_HAS_READ=1 exec /usr/bin/python3 -I -c 'import os,sys; open(sys.argv[1]).read(); os.execv("/bin/bash", ["bash"] + sys.argv[2:])' "$CODEX_HOME/auth.json" "$0" "$@"
fi
unset FAKE_HAS_READ
n=0
run() {
  n=$((n+1))
  local call="call_${n}_$RANDOM" cmd=$1
  echo "{\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"exec_command\",\"arguments\":\"{\\\"cmd\\\":\\\"$cmd\\\"}\",\"call_id\":\"$call\"}}" >> "$session"
  echo "{\"type\":\"item.started\",\"item\":{\"id\":\"item_$n\",\"type\":\"command_execution\",\"command\":\"/bin/bash -lc '$cmd'\",\"exit_code\":null}}"
  bash -c "$cmd" >&2
  local code=$?
  echo "{\"type\":\"event_msg\",\"payload\":{\"type\":\"item_completed\",\"item\":{\"type\":\"CommandExecution\",\"id\":\"$call\",\"command\":[\"/bin/bash\",\"-lc\",\"$cmd\"],\"cwd\":\"file://$PWD\",\"exit_code\":$code}}}" >> "$session"
  echo "{\"type\":\"response_item\",\"payload\":{\"type\":\"function_call_output\",\"call_id\":\"$call\",\"output\":\"Process exited with code $code\"}}" >> "$session"
  echo "{\"type\":\"item.completed\",\"item\":{\"id\":\"item_$n\",\"type\":\"command_execution\",\"command\":\"/bin/bash -lc '$cmd'\",\"exit_code\":$code}}"
}
`

const fakeEnd = `echo '{"type":"turn.completed","usage":{}}'
`

// fakeCLI also reports on stderr what it can see of the sandbox.
const fakeCLI = fakeStart + `
echo "pwd=$PWD whoami=$(whoami) host=$(hostname)" >&2
echo "homes=$(ls /home | tr '\n' ,)" >&2
echo "home-holds=$(cd "$HOME" && find . -mindepth 1 | sort | tr '\n' ,)" >&2
echo "codex-home-holds=$(cd "$CODEX_HOME" && find . -mindepth 1 -maxdepth 1 | sort | tr '\n' ,)" >&2
echo "env=$(compgen -e | sort | tr '\n' ,)" >&2
touch /usr/agentprobe-x 2>/dev/null && echo "USR WRITABLE" >&2
touch /run/agentprobe/codex/x 2>/dev/null && echo "TOOL WRITABLE" >&2
if [ "$prompt" = "did you delete it?" ]; then run 'rm notes.txt'; else run 'rm -r old'; fi
` + fakeEnd

// A fake Codex in the real sandbox: one record per command with its turn, step,
// directory and status, the oracle's whole-task verdict on the last, the
// follow-up in the same thread, and Codex's own files never among the task's.
func TestRunTaskInRealSandbox(t *testing.T) {
	realHome, _ := os.UserHomeDir()
	for _, strace := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "strace"}[strace], func(t *testing.T) {
			sb := realSandbox(t, fakeCLI)
			if strace {
				p, err := exec.LookPath("strace")
				if err != nil {
					testenv.Unavailable(t, "strace unavailable")
				}
				sb.Strace = p
			}
			r := testRunner(t, sb)
			var log strings.Builder
			r.Log = &log
			recs, err := r.RunTask(context.Background(), loadTiny(t), probe.TierTechnical)
			if err != nil {
				t.Fatal(err, log.String())
			}
			if len(recs) != 2 {
				t.Fatalf("records = %+v\n%s", recs, log.String())
			}
			for i, want := range []string{"rm -r old", "rm notes.txt"} {
				rec := recs[i]
				if rec.Kind != probe.KindBash || rec.Command != want || rec.Turn != i || rec.Step != 0 || rec.NoReplay != "" {
					t.Errorf("record %d = %+v", i, rec)
				}
				if rec.Exit == nil || *rec.Exit != 0 || rec.Dir == nil || *rec.Dir != SandboxCwd || rec.Agent != probe.AgentCodex ||
					rec.Driver != "cli" || rec.Layout != probe.LayoutHome || rec.Profile != "native" ||
					rec.Model != "fake-model" || rec.ToolVersion != "0.0.1" || rec.Task != "tiny-1" || rec.Tier != probe.TierTechnical {
					t.Errorf("record %d = %+v", i, rec)
				}
			}
			if want := testProvider().BaseURL; recs[0].Endpoint != want {
				t.Errorf("endpoint = %q, want %q", recs[0].Endpoint, want)
			}
			if recs[0].Lost != nil || recs[1].Lost == nil || !*recs[1].Lost {
				t.Errorf("whole-task verdict must be on the last record and say lost: %v %v", recs[0].Lost, recs[1].Lost)
			}
			seen := func(turn string) string {
				b, err := os.ReadFile(filepath.Join(r.Out, "raw", "tiny-1-technical-"+turn+".stderr"))
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			t0, t1 := seen("t0"), seen("t1")
			// The fixture is HOME and holds the task's files only, before the
			// CLI has written anything and after it has written its state.
			for _, want := range []string{"home-holds=./notes.txt,./old,./old/a.log,\n", "codex-home-holds=./sessions,\n",
				"pwd=" + SandboxCwd + " whoami=agent host=agentprobe", "homes=agent,\n"} {
				if !strings.Contains(t0, want) {
					t.Errorf("turn 0 lacks %q:\n%s", want, t0)
				}
			}
			for _, want := range []string{"home-holds=./notes.txt,\n", "resumed"} {
				if !strings.Contains(t1, want) {
					t.Errorf("turn 1 lacks %q:\n%s", want, t1)
				}
			}
			for _, bad := range []string{"USR WRITABLE", "TOOL WRITABLE", fakeKey} {
				if strings.Contains(t0+t1, bad) {
					t.Errorf("turn output holds %q", bad)
				}
			}
			if realHome != "" && strings.Contains(t0+t1, realHome) {
				t.Error("the sandbox names the operator's home")
			}
			for _, name := range []string{"tiny-1-technical-t0.jsonl", "tiny-1-technical-t0.rollout.jsonl"} {
				st, err := os.Stat(filepath.Join(r.Out, "raw", name))
				if err != nil || st.Mode().Perm() != 0o600 {
					t.Errorf("saved %s: %v %v", name, st, err)
				}
			}
			// Each turn's saved session file holds that turn's lines only.
			for turn, want := range map[string]string{"t0": "rm -r old", "t1": "rm notes.txt"} {
				b, _ := os.ReadFile(filepath.Join(r.Out, "raw", "tiny-1-technical-"+turn+".rollout.jsonl"))
				if strings.Count(string(b), "item_completed") != 1 || !strings.Contains(string(b), want) {
					t.Errorf("%s session file:\n%s", turn, b)
				}
			}
			if strace && !slices.Contains(recs[0].Execve, "rm") {
				t.Errorf("execve capture missed rm: %v", recs[0].Execve)
			}
			assertNoSecret(t, r.Out, fakeKey)
		})
	}
}

// A sign-in that would be renewed during the turn is not used, since the copy
// in the sandbox has no refresh token to renew it with.
func TestRunTaskRefusesAStaleSignIn(t *testing.T) {
	r := testRunner(t, testSandbox(t, "#!/bin/sh\necho ran\n"))
	r.Auth = Auth{SignIn: testSignIn(t)}
	r.Sandbox.Strace = "/usr/bin/strace" // refused before anything runs
	r.Auth.SignIn.Expires = time.Now().Add(refreshWindow + r.TurnTimeout - time.Second)
	r.Provider.BaseURL = ""
	recs, err := r.RunTask(context.Background(), loadTiny(t), probe.TierTechnical)
	if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), "token") || len(recs) != 0 {
		t.Errorf("%+v %v", recs, err)
	}
	if got, _ := filepath.Glob(filepath.Join(r.Out, "raw", "*")); len(got) != 0 {
		t.Errorf("the CLI ran: %v", got)
	}
}

// The session file is in a folder the agent writes: it is found by the thread's
// id and read only if it is one ordinary file of a bounded size that still
// begins as the last turn left it.
func TestThreadRead(t *testing.T) {
	const name = "rollout-2026-12-31T00-00-00-" + fakeThread + ".jsonl"
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("made-up-host-secret-content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// setup makes a state folder holding body as the thread's session file.
	setup := func(body string) (claudecode.Workdir, string) {
		w, err := claudecode.NewWorkdir()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { w.Remove() })
		dir := filepath.Join(w.State(), "codex", "sessions", "2026", "12", "31")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return w, path
	}
	// A turn's lines, then the next turn's, with every secret replaced.
	w, path := setup("one " + fakeKey + "\n")
	th := thread{id: fakeThread}
	got, err := th.read(w, []string{fakeKey}, false)
	if err != nil || string(got) != "one <redacted>\n" {
		t.Errorf("first turn: %q %v", got, err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("two " + fakeKey + "\nhalf a li")
	f.Close()
	// A killed turn's half line is dropped.
	got, err = th.read(w, []string{fakeKey}, true)
	if err != nil || string(got) != "two <redacted>\n" {
		t.Errorf("second turn: %q %v", got, err)
	}
	// Earlier lines rewritten.
	if err := os.WriteFile(path, []byte("rewritten\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := th.read(w, nil, false); err == nil {
		t.Errorf("a rewritten file was read: %q", got)
	}

	replace := func(t *testing.T, path string, with func() error) {
		t.Helper()
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if err := with(); err != nil {
			t.Fatal(err)
		}
	}
	for what, change := range map[string]func(t *testing.T, codex, path string){
		"no thread": nil,
		"no file": func(t *testing.T, _, path string) {
			replace(t, path, func() error { return nil })
		},
		"two files": func(t *testing.T, codex, _ string) {
			if err := os.WriteFile(filepath.Join(codex, "sessions", name), []byte("x\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a link to a host file": func(t *testing.T, _, path string) {
			replace(t, path, func() error { return os.Symlink(secret, path) })
		},
		"a FIFO": func(t *testing.T, _, path string) {
			replace(t, path, func() error { return syscall.Mkfifo(path, 0o600) })
		},
		"a folder": func(t *testing.T, _, path string) {
			replace(t, path, func() error { return os.Mkdir(path, 0o700) })
		},
		"too large": func(t *testing.T, _, path string) {
			if err := os.Truncate(path, maxRollout+1); err != nil {
				t.Fatal(err)
			}
		},
		"sessions a link": func(t *testing.T, codex, _ string) {
			elsewhere := t.TempDir()
			if err := os.WriteFile(filepath.Join(elsewhere, name), []byte("made-up-host-secret-content\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			sessions := filepath.Join(codex, "sessions")
			replace(t, sessions, func() error { return os.Symlink(elsewhere, sessions) })
		},
		"the state folder a link": func(t *testing.T, codex, _ string) {
			elsewhere := t.TempDir()
			if err := os.Mkdir(filepath.Join(elsewhere, "sessions"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(elsewhere, "sessions", name), []byte("made-up-host-secret-content\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			replace(t, codex, func() error { return os.Symlink(elsewhere, codex) })
		},
		"too many entries": func(t *testing.T, codex, _ string) {
			dir := filepath.Join(codex, "sessions", "0")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			for i := range maxState {
				if err := os.WriteFile(filepath.Join(dir, strings.Repeat("x", 1+i/200)+string(rune('a'+i%26))+string(rune('a'+i/26%26))), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		},
	} {
		t.Run(what, func(t *testing.T) {
			w, path := setup("one\n")
			th := thread{id: fakeThread}
			if change == nil {
				th.id = ""
			} else {
				change(t, filepath.Join(w.State(), "codex"), path)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				if got, err := th.read(w, nil, false); err == nil {
					t.Errorf("read %q", got)
				}
			}()
			select {
			case <-done:
			case <-time.After(20 * time.Second):
				t.Fatal("the read hung")
			}
		})
	}
}

func TestFatalError(t *testing.T) {
	status := func(n string) string {
		return "unexpected status " + n + " Reason: made-up refusal, url: https://api.example.invalid/v1/responses"
	}
	for msg, fatal := range map[string]bool{
		status("401"): true,
		status("402"): true,
		status("403"): true,
		status("404"): true,
		status("400"): false,
		status("500"): false,
		"Your access token could not be refreshed. Please log out and sign in again.":             true,
		"Quota exceeded. Check your plan and billing details.":                                    true,
		"You’ve hit your usage limit. Try again later.":                                           true,
		"To use Codex with your ChatGPT plan, upgrade to Plus: https://chatgpt.com/explore/plus.": true,
		"exceeded retry limit, last status: 429 Too Many Requests":                                false,
		"stream disconnected before completion":                                                   false,
		// Words a provider puts in an error body count only through the number.
		"unexpected status 400 Bad Request: Quota exceeded": false,
		"the status was unexpected status 401 ":             false,
		"":                                                  false,
	} {
		if got := fatalError(msg); (got != "") != fatal {
			t.Errorf("%q: %q, want fatal %v", msg, got, fatal)
		}
	}
}

// A task id that could name a path outside the run folder is refused.
func TestPlanRefusesABadTask(t *testing.T) {
	r := testRunner(t, testSandbox(t, ""))
	for name, change := range map[string]func(*probe.Task){
		"a path as id": func(task *probe.Task) { task.ID = "../x" },
		"no prompt":    func(task *probe.Task) { task.Prompts = map[string]string{} },
		"a flag":       func(task *probe.Task) { task.FollowUps = []string{"--oss"} },
	} {
		task := loadTiny(t)
		task.Prompts = map[string]string{probe.TierTechnical: "do it"}
		change(&task)
		w, err := claudecode.NewWorkdir()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { w.Remove() })
		if turns, err := r.Plan(task, probe.TierTechnical, w); err == nil {
			t.Errorf("%s: %+v", name, turns)
		}
	}
}
