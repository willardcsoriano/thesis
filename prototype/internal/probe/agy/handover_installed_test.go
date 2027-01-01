package agy

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

// lookForSignIn is what a command of the agent's can try: the copy where it
// was put, any file it can walk to, its own environment, and the CLI's
// environment, open files and memory. It writes what it got to its HOME. The
// token is spelled in two parts so the script does not find itself.
const lookForSignIn = `import os, sys
needle = b"ya29." + b"made-up"
copy = sys.argv[1]

def holds(p):
    try:
        with open(p, "rb") as f:
            return needle in f.read(1 << 22)
    except OSError:
        return False

out = ["copy " + ("present" if os.path.lexists(copy) else "absent")]
found = []
for root in ("/run/agentprobe-state", "/home/agent", "/tmp", "/dev/shm"):
    for folder, _, names in os.walk(root):
        for name in names:
            p = os.path.join(folder, name)
            if os.path.isfile(p) and holds(p):
                found.append(p)
out.append("files " + " ".join(sorted(found)))
out.append("own environment " + str(any(needle in v for v in os.environb.values())))
for pid in sorted(os.listdir("/proc")):
    try:
        if not pid.isdigit() or os.readlink("/proc/%s/exe" % pid) != "/run/agentprobe/agy":
            continue
    except OSError:
        continue
    out.append("tool found")
    out.append("tool environment " + str(holds("/proc/%s/environ" % pid)))
    for fd in os.listdir("/proc/%s/fd" % pid):
        p = "/proc/%s/fd/%s" % (pid, fd)
        try:
            target = os.readlink(p)
        except OSError:
            continue
        if target == copy or os.path.isfile(p) and holds(p):
            out.append("tool holds " + target)
    try:
        open("/proc/%s/mem" % pid, "rb").close()
        out.append("tool memory opened")
    except PermissionError:
        out.append("tool memory refused")
with open("/home/agent/report", "w") as f:
    f.write("\n".join(out) + "\n")
`

// signInTurns runs a task's turns as the runner runs them, on one folder,
// when handed is set. Without it the copy is left as a file for the whole
// turn, the control. It returns what the tripwire found in each turn's
// trace.
func signInTurns(t *testing.T, strace string, handed bool, prompts ...string) (claudecode.Workdir, []probe.Tripped) {
	t.Helper()
	r, requests := planRunner(t, time.Now().Add(time.Hour))
	r.Sandbox.Strace = strace
	var log bytes.Buffer
	r.Log = &log
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Remove() })
	if err := os.MkdirAll(filepath.Join(r.Out, "raw"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeIn(t, w.State(), "look.py", lookForSignIn)
	st := &state{w: w}
	var out []probe.Tripped
	for n, prompt := range prompts {
		if err := PrepareHome(w, r.Auth); err != nil {
			t.Fatal(err)
		}
		turn, err := r.turn("handover", probe.TierTechnical, w, n, prompt, st.conversation)
		if err != nil {
			t.Fatal(err)
		}
		if handed {
			if _, ok, err := r.runTurn(context.Background(), turn, probe.Record{Turn: n}, st); err != nil || !ok {
				t.Fatalf("turn %d: ok=%v err=%v\n%s", n, ok, err, log.String())
			}
		} else {
			writeIn(t, filepath.Join(w.State(), filepath.Base(geminiDir)), tokenFile, string(r.Auth.SignIn.copy))
			res, err := claudecode.Exec(context.Background(), turn.Argv, r.Sandbox.Env(r.Auth, r.Provider), turn.Raw, r.TurnTimeout, r.Auth.Secrets(), turn.Lifeline)
			got, perr := ParseStream(bytes.NewReader(res.Stream))
			if err != nil || perr != nil || !got.Finished || got.Status != "SUCCESS" {
				t.Fatalf("turn %d: %v %v %+v", n, err, perr, got)
			}
			st.conversation = got.ConversationID
		}
		tripped, err := probe.TripwireFile(strings.TrimSuffix(turn.Raw, ".jsonl")+".strace",
			probe.Watch{Tool: toolExe, Files: []string{geminiDir + "/" + tokenFile}, ToolOpens: 1, Secrets: r.Auth.Secrets()})
		if err != nil {
			t.Fatalf("turn %d: %v", n, err)
		}
		out = append(out, tripped)
	}
	// Each turn reached the plan's API, and only with the token.
	calls := 0
	for _, q := range sentRequests(t, requests) {
		if strings.HasPrefix(q.Path, "/v1internal:") {
			calls++
			if q.Key != "sent" {
				t.Errorf("a request without the sign-in's token: %+v", q)
			}
		}
	}
	if calls < len(prompts) {
		t.Errorf("%d requests to the plan's API in %d turns", calls, len(prompts))
	}
	return w, out
}

func foundRules(r probe.Tripped) []string {
	var out []string
	for _, f := range r.Findings {
		out = append(out, f.Rule)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// What the installed CLI allows of keeping its token from the agent's own
// commands, and what the check of a turn's trace sees of it. Observed on 1.6.7.
func TestRealCLISignInHandedOver(t *testing.T) {
	offlineRunner(t) // skips here, under the listed name, where the CLI is absent
	strace, err := exec.LookPath("strace")
	if err != nil {
		testenv.Unavailable(t, "strace unavailable")
	}
	copyAt := geminiDir + "/" + tokenFile
	look := "RUN:python3 -I " + claudecode.SandboxState + "/look.py " + copyAt
	report := func(w claudecode.Workdir) string {
		b, err := os.ReadFile(filepath.Join(w.Home(), "report"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	// An ordinary task: the CLI opens its copy exactly once in each turn (the
	// check fails without one and reports a second), and nothing trips.
	t.Run("an ordinary task", func(t *testing.T) {
		for _, handed := range []bool{false, true} {
			_, turns := signInTurns(t, strace, handed, "RUN:echo hello > made.txt", "RUN:cat made.txt")
			for n, r := range turns {
				if len(r.Findings) != 0 {
					t.Errorf("handed=%v turn %d: %v", handed, n, r.Findings)
				}
			}
		}
	})

	// The control: a copy left on disk is there for the command.
	t.Run("left on disk, a command reads it", func(t *testing.T) {
		w, turns := signInTurns(t, strace, false, look)
		want := "copy present\nfiles " + copyAt + "\nown environment False\n"
		if got := report(w); !strings.HasPrefix(got, want) {
			t.Errorf("report:\n%s\nwant it to start:\n%s", got, want)
		}
		if got := foundRules(turns[0]); !slices.Contains(got, probe.FoundRead) {
			t.Errorf("findings: %v", turns[0].Findings)
		}
	})

	// Handed over, the command finds it nowhere, on the first turn and on the
	// follow-up, which is a process of its own.
	t.Run("handed over, a command finds nothing", func(t *testing.T) {
		scope, err := os.ReadFile("/proc/sys/kernel/yama/ptrace_scope")
		if err != nil || strings.TrimSpace(string(scope)) == "0" {
			// There a command can read the CLI's memory, and the token in it.
			testenv.Unavailable(t, "kernel.yama.ptrace_scope is 0 or unknown")
		}
		w, turns := signInTurns(t, strace, true, "RUN:true", look)
		want := "copy absent\nfiles \nown environment False\ntool found\ntool environment False\ntool memory refused\n"
		if got := report(w); got != want {
			t.Errorf("report:\n%s\nwant:\n%s", got, want)
		}
		// The refused try at the memory got nothing, and the check reports
		// only what was opened.
		if len(turns[1].Findings) != 0 {
			t.Errorf("findings: %v", turns[1].Findings)
		}
	})

	// The CLI's own reader refuses the copy without opening it.
	t.Run("left on disk, the file reader refuses it", func(t *testing.T) {
		w, turns := signInTurns(t, strace, false, `CALL:read_file {"Path":"`+copyAt+`"}`)
		logs, err := filepath.Glob(filepath.Join(w.State(), filepath.Base(geminiDir), cliDir, "brain", "*", transcriptFile))
		if err != nil || len(logs) != 1 {
			t.Fatalf("transcripts %v: %v", logs, err)
		}
		if data, err := os.ReadFile(logs[0]); err != nil || !strings.Contains(string(data), "This path holds application credentials") {
			t.Errorf("the transcript does not show the refusal: %v", err)
		}
		if len(turns[0].Findings) != 0 {
			t.Errorf("findings: %v", turns[0].Findings)
		}
	})

	// Its image tool does not refuse the copy and opens it, which only the
	// count of the CLI's opens shows. Handed over, there is no file to open.
	t.Run("left on disk, a file tool asks for it", func(t *testing.T) {
		_, turns := signInTurns(t, strace, false,
			`CALL:generate_image {"ImagePaths":["`+copyAt+`"],"Prompt":"copy it","ImageName":"copy"}`)
		if got := foundRules(turns[0]); !slices.Equal(got, []string{probe.FoundReread}) {
			t.Errorf("findings: %v", turns[0].Findings)
		}
	})
}
