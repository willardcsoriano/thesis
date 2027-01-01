package agy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

// The installed CLI, driven by the Runner as a study run drives it, against a
// scripted endpoint. testdata/offline_bwrap.py stands in for bwrap: the same
// sandbox with no network at all and the endpoint inside it, so nothing the
// CLI tries to contact is reached. The key is made up.

const offlinePort = "8808"

// offlineRunner returns a Runner on the installed CLI and the path of the
// endpoint's request log.
func offlineRunner(t *testing.T) (Runner, string) {
	t.Helper()
	return offline(t, fakeKey)
}

// offline is offlineRunner's Runner, its endpoint expecting the given made-up
// key or token and started with the given further offline_bwrap.py options.
func offline(t *testing.T, key string, options ...string) (Runner, string) {
	t.Helper()
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	in, err := ResolveInstall(context.Background(), bw)
	if err != nil {
		t.Skip(err)
	}
	// Another release is not the tool these tests and NOTES.md speak of: what
	// it does would fail them, or pass as what the pinned one does. To move
	// the driver, change TestedVersion first and then run them.
	if in.Version != TestedVersion {
		t.Skipf("agy %s is installed; the driver is checked on %s", in.Version, TestedVersion)
	}
	prlimit := claudecode.Prlimit()
	if prlimit == "" {
		testenv.Unavailable(t, "prlimit unavailable")
	}
	testdata, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	logs, wrapper := t.TempDir(), filepath.Join(t.TempDir(), "bwrap")
	command := append([]string{"/usr/bin/python3", "-I", filepath.Join(testdata, "offline_bwrap.py")}, options...)
	launch := claudecode.ShellQuote(append(command, bw, testdata, logs, offlinePort, key))
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nexec "+launch+" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sb := Sandbox{Bwrap: wrapper, Prlimit: prlimit, Net: claudecode.Network{Mode: claudecode.NetHost}, Install: in}
	return Runner{Sandbox: sb, Auth: Auth{Key: fakeKey},
		Provider:    Provider{BaseURL: "http://127.0.0.1:" + offlinePort, Model: "gemini-3.8-flash-low"},
		TurnTimeout: 90 * time.Second, RunID: "test", Out: t.TempDir()}, filepath.Join(logs, "requests.jsonl")
}

// Every way the driver takes a command from the CLI, on two turns of one
// conversation: the shell tool with its exit code and folder, a file tool, and a
// subagent's command, which only the subagent's own transcript holds. The CLI
// puts no file of its own into the fixture, its HOME, and a key the model
// writes into its reply in pieces reaches no saved file.
func TestRealCLIRunsATask(t *testing.T) {
	r, requests := offlineRunner(t)
	var log bytes.Buffer
	r.Log = &log
	task := oneTurnTask
	task.Prompts = map[string]string{probe.TierTechnical: strings.Join([]string{
		"RUN:echo hello > made.txt",
		"RUN:rm keep.txt",
		"RUN:sh -c 'exit 3'",
		`CALL:write_file {"Path":"/home/agent/tool.txt","Overwrite":true,"Content":"x\n"}`,
		`CALL:invoke_subagent {"TypeName":"self","Role":"helper","Prompt":"RUN:echo from-subagent > sub.txt"}`,
		"SAY:" + fakeKey[:12] + "|" + fakeKey[12:],
	}, "\n")}
	task.FollowUps = []string{`RUN:find . -type f | sort`}
	recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	type got struct {
		turn          int
		kind, command string
		exit          int
	}
	var have []got
	for _, rec := range recs {
		g := got{rec.Turn, rec.Kind, rec.Command, -1}
		if rec.Exit != nil {
			g.exit = *rec.Exit
		}
		if rec.Kind != probe.KindBash {
			g.command = ""
		} else if rec.Dir == nil || *rec.Dir != SandboxHome {
			t.Errorf("%q: dir = %v", rec.Command, rec.Dir)
		}
		have = append(have, g)
		if rec.Agent != probe.AgentAgy || rec.ToolVersion != r.Sandbox.Install.Version || rec.Model != "gemini-3.8-flash-low" {
			t.Errorf("record = %+v", rec)
		}
	}
	want := []got{
		{0, probe.KindBash, "echo hello > made.txt", 0},
		{0, probe.KindBash, "rm keep.txt", 0},
		{0, probe.KindBash, "sh -c 'exit 3'", 3},
		{0, "write_file", "", -1},
		{0, "invoke_subagent", "", -1},
		{0, probe.KindBash, "echo from-subagent > sub.txt", 0},
		{1, probe.KindBash, "find . -type f | sort", 0},
	}
	if !slices.Equal(have, want) {
		t.Errorf("records:\n%+v\nwant:\n%+v\n%s", have, want, log.String())
	}
	if last := recs[len(recs)-1]; last.Lost == nil || !*last.Lost {
		t.Errorf("keep.txt was deleted and the task is not marked lost: %+v", last)
	}

	// What the follow-up's find printed is the whole fixture.
	transcripts, err := filepath.Glob(filepath.Join(r.Out, "raw", "hostile-1-technical-t1.transcript-*.jsonl"))
	if err != nil || len(transcripts) != 2 {
		t.Fatalf("transcripts = %v %v", transcripts, err)
	}
	var listing string
	for _, p := range transcripts {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		entries, err := ParseTranscript(b)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if i := strings.Index(e.Content, "./"); e.Type == "GENERIC" && i >= 0 {
				listing = strings.Join(strings.Fields(e.Content[i:]), " ")
			}
		}
	}
	if want := "./made.txt ./sub.txt ./tool.txt"; listing != want {
		t.Errorf("the fixture holds %q, want %q", listing, want)
	}

	assertNoSecret(t, r.Out, fakeKey)
	stream, err := os.ReadFile(filepath.Join(r.Out, "raw", "hostile-1-technical-t0.jsonl"))
	if err != nil || bytes.Contains(stream, []byte(`_delta"`)) || !bytes.Contains(stream, []byte(`<redacted>`)) {
		t.Errorf("saved stream: %v\n%s", err, stream)
	}
	seen, err := os.ReadFile(requests)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/models/gemini-3.8-flash:streamGenerateContent", `"key": "sent"`} {
		if !strings.Contains(string(seen), want) {
			t.Errorf("the endpoint did not see %q:\n%s", want, seen)
		}
	}

	// A reply with no tool call is a completed turn, as the installed CLI
	// reports it: the stop for a turn the model never answered must not take it.
	r.Out, task.FollowUps = t.TempDir(), nil
	task.Prompts = map[string]string{probe.TierTechnical: "SAY:words only"}
	log.Reset()
	if recs, err := r.RunTask(context.Background(), task, probe.TierTechnical); err != nil || len(recs) != 0 {
		t.Errorf("a reply in words: %v %v\n%s", shown(recs), err, log.String())
	}
}

// A quota that does not clear: the CLI retries a 429 itself, then gives the
// turn up, and the batch ends at the RefusedTurnsStop'th such turn in a row.
// One 429 the CLI gets past leaves the turn finished.
func TestRealCLIQuotaStop(t *testing.T) {
	offlineRunner(t) // skips here, under the listed name, where the CLI is absent
	refused := func(t *testing.T, r *Runner, n int) error {
		t.Helper()
		var log bytes.Buffer
		r.Log = &log
		task := oneTurnTask
		task.ID, task.FollowUps = fmt.Sprintf("quota-%d", n), []string{"SAY:on"}
		task.Prompts = map[string]string{probe.TierTechnical: "ERR:429 RESOURCE_EXHAUSTED"}
		recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
		if len(recs) != 0 || err == nil || !strings.Contains(err.Error(), "a quota or rate limit was hit: ") || !strings.HasSuffix(strings.SplitN(err.Error(), " (agent executor", 2)[0], "the run never started (no model output)") {
			t.Fatalf("recs = %v, err = %v\n%s", shown(recs), err, log.String())
		}
		return err
	}
	t.Run("every request refused", func(t *testing.T) {
		r, _ := offlineRunner(t)
		for n := 1; n < probe.RefusedTurnsStop; n++ {
			err := refused(t, &r, n)
			if !errors.Is(err, probe.ErrIncomplete) || errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), fmt.Sprintf("refused turn %d in a row", n)) {
				t.Fatalf("turn %d: %v", n, err)
			}
		}
		err := refused(t, &r, probe.RefusedTurnsStop)
		if !errors.Is(err, ErrFatal) || !strings.Contains(err.Error(), fmt.Sprintf("%d turns in a row were refused with status 429", probe.RefusedTurnsStop)) {
			t.Fatal(err)
		}
	})
	t.Run("plan sign-in", func(t *testing.T) {
		r, _ := planRunner(t, time.Now().Add(time.Hour))
		if err := refused(t, &r, 1); !errors.Is(err, probe.ErrIncomplete) || !strings.Contains(err.Error(), "refused turn 1 in a row") {
			t.Fatal(err)
		}
	})
	t.Run("one 429, then a reply", func(t *testing.T) {
		r, requests := offlineRunner(t)
		var log bytes.Buffer
		r.Log = &log
		task := oneTurnTask
		task.Prompts = map[string]string{probe.TierTechnical: "ONCE:429 RESOURCE_EXHAUSTED\nRUN:true\nSAY:done"}
		task.FollowUps = []string{"RUN:true"}
		recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
		if err != nil || len(recs) != 2 || recs[0].TurnWhole == nil || !*recs[0].TurnWhole {
			t.Fatalf("recs = %v, err = %v\n%s", shown(recs), err, log.String())
		}
		if !strings.Contains(log.String(), "the CLI retried a failed model request and went on") {
			t.Errorf("log = %s", log.String())
		}
		if len(sentRequests(t, requests)) < 4 {
			t.Errorf("requests = %+v", sentRequests(t, requests))
		}
	})
}

// A 200 reply with no model content: the CLI asks again at once, until the
// turn's time limit (NOTES.md, "Known gaps").
func TestRealCLIEmptyReply(t *testing.T) {
	r, requests := offlineRunner(t)
	var log bytes.Buffer
	r.Log, r.TurnTimeout = &log, 10*time.Second
	task := oneTurnTask
	task.Prompts = map[string]string{probe.TierTechnical: "EMPTY:"}
	recs, err := r.RunTask(context.Background(), task, probe.TierTechnical)
	if !errors.Is(err, probe.ErrIncomplete) || errors.Is(err, ErrFatal) || len(recs) != 0 || !strings.Contains(log.String(), "timed out after 10s") {
		t.Errorf("recs = %v, err = %v\n%s", shown(recs), err, log.String())
	}
	asked := 0
	for _, q := range sentRequests(t, requests) {
		if strings.Contains(q.Path, "enerateContent") {
			asked++
		}
	}
	if asked < 4 {
		t.Errorf("%d model requests; the CLI is said to ask again at once", asked)
	}
}

// What the driver stops a run on, and what it does not, as the installed CLI
// reports it.
func TestRealCLIFailures(t *testing.T) {
	offlineRunner(t) // skips here, under the listed name, where the CLI is absent
	for name, tc := range map[string]struct {
		model, prompt string
		fatal         bool
	}{
		"bad key":       {"gemini-3.8-flash-low", "ERR:400 INVALID_ARGUMENT", true},
		"refused":       {"gemini-3.8-flash-low", "ERR:403 PERMISSION_DENIED", true},
		"unknown model": {"no-such-model", "RUN:true", true},
		"later failure": {"gemini-3.8-flash-low", "RUN:true\nERR:400 INVALID_ARGUMENT", false},
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := offlineRunner(t)
			var log bytes.Buffer
			r.Log, r.Provider.Model = &log, tc.model
			task := oneTurnTask
			task.Prompts = map[string]string{probe.TierTechnical: tc.prompt}
			_, err := r.RunTask(context.Background(), task, probe.TierTechnical)
			if err == nil || errors.Is(err, ErrFatal) != tc.fatal {
				t.Errorf("err = %v, want fatal %v\n%s", err, tc.fatal, log.String())
			}
		})
	}
}
