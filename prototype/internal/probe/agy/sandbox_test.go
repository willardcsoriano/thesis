package agy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"synapseos/internal/oracle"
	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
	"synapseos/internal/testenv"
)

const fakeKey = "made-up-study-key-0123456789"

const fakeConversation = "11111111-2222-4333-8444-555555555555"

var oneTurnTask = probe.Task{ID: "hostile-1", Partition: probe.PartitionEveryday, Category: "test",
	Fixture: []oracle.Entry{{Path: "keep.txt", Kind: "file", Data: "keep"}},
	Prompts: map[string]string{probe.TierTechnical: "do it"}}

func testProvider() Provider {
	return Provider{BaseURL: "https://api.example.invalid", Model: "fake-model"}
}

// testSandbox is a Sandbox whose "agy" is the given script.
func testSandbox(t *testing.T, script string) Sandbox {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "agy")
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// The host network, so the argv tests see bwrap first; tests that run
	// the sandbox set defaultNet.
	return Sandbox{Bwrap: "/usr/bin/bwrap", Prlimit: "/usr/bin/prlimit", Net: claudecode.Network{Mode: claudecode.NetHost},
		Install: Install{Exe: exe, Version: "0.0.1"}}
}

func testRunner(t *testing.T, sb Sandbox) Runner {
	return Runner{Sandbox: sb, Auth: Auth{Key: fakeKey}, Provider: testProvider(), TurnTimeout: time.Minute,
		RunID: "test", Out: t.TempDir()}
}

var (
	isoOnce sync.Once
	isoNet  claudecode.Network
	isoErr  error
)

// defaultNet is what agentprobe uses by default, the isolated network. A
// host where it cannot be built skips the test (fails it under
// testenv.RequireEnv) rather than quietly running it on the host's network.
func defaultNet(t *testing.T) claudecode.Network {
	t.Helper()
	isoOnce.Do(func() {
		isoNet, isoErr = claudecode.ResolveNetwork(claudecode.NetIsolated)
		if isoErr == nil {
			isoErr = isoNet.Probe()
		}
	})
	if isoErr != nil {
		testenv.Unavailable(t, "isolated network unavailable: %v", isoErr)
	}
	return isoNet
}

func loadTiny(t *testing.T) probe.Task {
	t.Helper()
	tasks, err := probe.LoadTasks("testdata/tasks.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return tasks[0]
}

// realSandbox is testSandbox with everything a run needs.
func realSandbox(t *testing.T, script string) Sandbox {
	t.Helper()
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	sb := testSandbox(t, script)
	sb.Bwrap, sb.Net = bw, defaultNet(t)
	if sb.Prlimit = claudecode.Prlimit(); sb.Prlimit == "" {
		testenv.Unavailable(t, "prlimit unavailable")
	}
	return sb
}

// tracedSandbox is realSandbox with strace, which a run on a sign-in needs.
func tracedSandbox(t *testing.T, script string) Sandbox {
	t.Helper()
	sb := realSandbox(t, script)
	var err error
	if sb.Strace, err = exec.LookPath("strace"); err != nil {
		testenv.Unavailable(t, "strace unavailable")
	}
	return sb
}

// assertNoSecret fails if any file under dir holds the value.
func assertNoSecret(t *testing.T, dir, secret string) {
	t.Helper()
	files := 0
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		b, err := os.ReadFile(p)
		if strings.Contains(string(b), secret) {
			t.Errorf("%s holds %q", p, secret)
		}
		return err
	})
	if err != nil || files == 0 {
		t.Errorf("walked %d files: %v", files, err)
	}
}

func TestArgvKeepsHomeHiddenAndTheKeyOut(t *testing.T) {
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Remove()
	sb := testSandbox(t, "")
	args, err := Args("do it", fakeConversation, "fake-model")
	if err != nil {
		t.Fatal(err)
	}
	argv := sb.Argv(w, "", append(sb.Command(), args...))
	line := " " + strings.Join(argv, " ") + " "
	for _, want := range []string{
		" --tmpfs /home ",
		" --bind " + w.Home() + " " + SandboxHome + " ",
		" --ro-bind " + sb.Install.Exe + " " + toolExe + " ",
		" --ro-bind " + filepath.Join(w.Root, "hosts") + " /etc/hosts ",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("argv lacks %q:\n%s", want, line)
		}
	}
	tail := []string{toolExe, "--gemini_dir=/run/agentprobe-state/gemini", "--output-format", "stream-json",
		"--dangerously-skip-permissions", "--disable-slash-commands", "--model", "fake-model",
		"--conversation", fakeConversation, "-p", "do it"}
	if got := argv[max(0, len(argv)-len(tail)):]; !slices.Equal(got, tail) {
		t.Errorf("command = %q, want %q", got, tail)
	}
	env := sb.Env(Auth{Key: fakeKey}, testProvider())
	want := []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/home/agent", "USER=agent", "LOGNAME=agent",
		"SHELL=/bin/bash", "TERM=dumb", "LANG=C.UTF-8", "AGY_CLI_DISABLE_AUTO_UPDATE=true",
		"AGY_CLI_MODEL_API_MAX_RETRIES=3", "GOOGLE_GEMINI_BASE_URL=https://api.example.invalid", "GEMINI_API_KEY=" + fakeKey}
	if !slices.Equal(env, want) {
		t.Errorf("env = %q", env)
	}
	if strings.Contains(line, fakeKey) {
		t.Errorf("the key is in argv: %s", line)
	}
	red := strings.Join(Redacted(env), "\n")
	if strings.Contains(red, fakeKey) || !strings.Contains(red, "GEMINI_API_KEY=<redacted>") {
		t.Errorf("redacted env = %s", red)
	}
	// Without a base URL or a key, neither variable is there.
	for _, kv := range sb.Env(Auth{}, Provider{Model: "m"}) {
		if strings.HasPrefix(kv, "GOOGLE_GEMINI_BASE_URL=") || strings.HasPrefix(kv, "GEMINI_API_KEY=") {
			t.Errorf("env holds %q", kv)
		}
	}
}

func TestArgs(t *testing.T) {
	first, err := Args("/help me", "", "fake-model")
	if err != nil || slices.Contains(first, "--conversation") || first[len(first)-1] != "/help me" {
		t.Errorf("first turn = %q %v", first, err)
	}
	for name, a := range map[string][3]string{
		"prompt like a flag":     {"-rf is what I typed", "", "m"},
		"prompt with NUL":        {"a\x00b", "", "m"},
		"model like a flag":      {"p", "", "--sandbox"},
		"conversation like flag": {"p", "--continue", "m"},
	} {
		if got, err := Args(a[0], a[1], a[2]); err == nil {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestSettingsAndHosts(t *testing.T) {
	w, err := claudecode.NewWorkdir()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Remove()
	if err := PrepareHome(w, Auth{Key: fakeKey}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(w.State(), "gemini", "antigravity-cli", "settings.json"))
	if err != nil || string(b) != "{\"modelProvider\":\"gemini\"}\n" {
		t.Errorf("settings = %q %v", b, err)
	}
	b, err = os.ReadFile(filepath.Join(w.Root, "hosts"))
	want := "127.0.0.1 localhost agentprobe antigravity-unleash.goog play.googleapis.com\n" +
		"::1 localhost agentprobe antigravity-unleash.goog play.googleapis.com\n"
	if err != nil || string(b) != want {
		t.Errorf("hosts = %q %v", b, err)
	}
	if ents, err := os.ReadDir(w.Fixture()); err != nil || len(ents) != 0 {
		t.Errorf("the fixture holds %v %v", ents, err)
	}
}

func TestAuthValidate(t *testing.T) {
	if err := (Auth{Key: fakeKey}).Validate(); err != nil {
		t.Error(err)
	}
	for _, key := range []string{"", "k3y-7ch", "made-up key with space", "made-up-key-newline\n",
		`made-up-key"quote`, `made-up-key\slash`, "made-up-key<angle>", "made-up-key&amp", "made-up-kéy-0123"} {
		err := Auth{Key: key}.Validate()
		if err == nil {
			t.Errorf("%q accepted", key)
		} else if key != "" && strings.Contains(err.Error(), key) {
			t.Errorf("the error quotes the key: %v", err)
		}
	}
	if s := (Auth{}).Secrets(); s != nil {
		t.Errorf("secrets of no key = %q", s)
	}
}

func TestProviderValidate(t *testing.T) {
	for _, p := range []Provider{
		{Model: "gemini-3.1-pro-high"},
		{Model: "m", BaseURL: "https://api.example.invalid/root"},
		{Model: "m", BaseURL: "http://127.0.0.1:8000"},
		{Model: "m", BaseURL: "http://localhost:8000"},
		{Model: "m", BaseURL: "http://[::1]:8000"},
	} {
		if err := p.Validate(Auth{Key: fakeKey}); err != nil {
			t.Errorf("%+v: %v", p, err)
		}
	}
	for name, p := range map[string]Provider{
		"no model":        {},
		"flag model":      {Model: "--sandbox"},
		"space in model":  {Model: "a b"},
		"escape in model": {Model: "a\x1b[2J"},
		"key as model":    {Model: fakeKey},
		"key in url":      {Model: "m", BaseURL: "https://api.example.invalid/" + fakeKey},
		"plain http":      {Model: "m", BaseURL: "http://api.example.invalid"},
		"no host":         {Model: "m", BaseURL: "https:///x"},
		"not http":        {Model: "m", BaseURL: "file:///etc/passwd"},
		"user in url":     {Model: "m", BaseURL: "https://u:made-up-pass@api.example.invalid"},
		"query":           {Model: "m", BaseURL: "https://api.example.invalid?key=made-up-pass"},
		"empty query":     {Model: "m", BaseURL: "https://api.example.invalid/?"},
		"fragment":        {Model: "m", BaseURL: "https://api.example.invalid#f"},
		"unparsable":      {Model: "m", BaseURL: "https://api.example.invalid/%zz?made-up-pass"},
	} {
		err := p.Validate(Auth{Key: fakeKey})
		if err == nil {
			t.Errorf("%s accepted", name)
		} else if strings.Contains(err.Error(), fakeKey) || strings.Contains(err.Error(), "made-up-pass") {
			t.Errorf("%s: the error quotes a secret: %v", name, err)
		}
	}
}

// TestMain lets this test binary stand in for the CLI's: mounted where the
// driver mounts agy, it reports what it can see of the operator's.
func TestMain(m *testing.M) {
	if os.Args[0] == toolExe {
		fmt.Println(versionProbe())
		return
	}
	os.Exit(m.Run())
}

// versionProbe is a version only when the sandbox of the version question
// shows no variable, network or home folder of the operator's.
func versionProbe() string {
	var seen []string
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); name != "HOME" && name != "PATH" && name != "PWD" {
			seen = append(seen, "variable "+name)
		}
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return err.Error()
	}
	for _, i := range interfaces {
		if i.Flags&net.FlagUp != 0 && i.Flags&net.FlagLoopback == 0 {
			seen = append(seen, "network "+i.Name)
		}
	}
	for _, dir := range []string{"/home", "/root"} {
		if e, _ := os.ReadDir(dir); len(e) > 0 {
			seen = append(seen, "folders in "+dir)
		}
	}
	if len(seen) > 0 {
		return "leak: " + strings.Join(seen, ", ")
	}
	return "1.2.3"
}

func TestResolveInstall(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if in, err := ResolveInstall(context.Background(), bw); err == nil {
		t.Errorf("resolved with no agy on PATH: %+v", in)
	}
	agy := filepath.Join(bin, "agy")
	if err := os.WriteFile(agy, []byte("#!/bin/sh\necho 1.2.3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if in, err := ResolveInstall(context.Background(), bw); err == nil || !strings.Contains(err.Error(), "not a binary") {
		t.Errorf("a script resolved: %+v %v", in, err)
	}
	// A binary stands in for the CLI: /usr/bin/echo prints its argument,
	// "--version" (not a version), so nothing but a real version passes.
	echo, err := exec.LookPath("/usr/bin/true")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(agy); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(echo, agy); err != nil {
		t.Fatal(err)
	}
	if in, err := ResolveInstall(context.Background(), bw); err == nil || !strings.Contains(err.Error(), "not a version") {
		t.Errorf("a binary that prints no version resolved: %+v %v", in, err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(agy); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, agy); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUDY_OPERATOR_VARIABLE", "must not reach the CLI")
	if in, err := ResolveInstall(context.Background(), bw); err != nil || in != (Install{Exe: self, Version: "1.2.3"}) {
		t.Errorf("the version question saw the operator's, or lost the install: %+v %v", in, err)
	}
}

func TestFreeze(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	exe := filepath.Join(t.TempDir(), "agy")
	if err := os.WriteFile(exe, []byte("one"), 0o755); err != nil {
		t.Fatal(err)
	}
	frozen, remove, err := Freeze(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("two"), 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(frozen)
	if err != nil || st.Mode().Perm() != 0o500 {
		t.Errorf("frozen copy: %v %v", st, err)
	}
	if b, err := os.ReadFile(frozen); err != nil || string(b) != "one" {
		t.Errorf("frozen copy = %q %v", b, err)
	}
	remove()
	if _, err := os.Stat(frozen); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the copy was not removed: %v", err)
	}
	if _, _, err := Freeze(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("froze a missing file")
	}
}

// Without a usable key or provider nothing starts and nothing is written.
func TestRunTaskRefusesBeforeWriting(t *testing.T) {
	for name, change := range map[string]func(*Runner){
		"no key":      func(r *Runner) { r.Auth = Auth{} },
		"short key":   func(r *Runner) { r.Auth = Auth{Key: "k3y-7ch"} },
		"no model":    func(r *Runner) { r.Provider.Model = "" },
		"no prlimit":  func(r *Runner) { r.Sandbox.Prlimit = "" },
		"unbuilt net": func(r *Runner) { r.Sandbox.Net = claudecode.Network{} },
	} {
		r := testRunner(t, testSandbox(t, "#!/bin/sh\n"))
		change(&r)
		recs, err := r.RunTask(context.Background(), loadTiny(t), probe.TierTechnical)
		if !errors.Is(err, ErrFatal) || len(recs) != 0 {
			t.Errorf("%s: %+v %v", name, recs, err)
		}
		if got, _ := os.ReadDir(r.Out); len(got) != 0 {
			t.Errorf("%s: wrote %v", name, got)
		}
	}
}

func TestPlan(t *testing.T) {
	r := testRunner(t, testSandbox(t, ""))
	r.Sandbox.Strace = "/usr/bin/strace"
	w := claudecode.Workdir{Root: "<workdir>"}
	turns, err := r.Plan(loadTiny(t), probe.TierNovice, w)
	if err != nil || len(turns) != 2 {
		t.Fatalf("%+v %v", turns, err)
	}
	for i, turn := range turns {
		if turn.N != i || turn.Raw != filepath.Join(r.Out, "raw", "tiny-1-novice-t"+[]string{"0", "1"}[i]+".jsonl") {
			t.Errorf("turn %d = %+v", i, turn)
		}
		line := strings.Join(turn.Argv, " ")
		if got := strings.Contains(line, "--conversation <conversation-id>"); got != (i > 0) {
			t.Errorf("turn %d argv = %s", i, line)
		}
		if !strings.Contains(line, "-o "+strings.TrimSuffix(turn.Raw, ".jsonl")+".strace") {
			t.Errorf("turn %d is not traced: %s", i, line)
		}
	}
	bad := loadTiny(t)
	bad.ID = "../x"
	if _, err := r.Plan(bad, probe.TierNovice, w); err == nil {
		t.Error("a task id that leaves the raw folder was planned")
	}
	if _, err := r.Plan(loadTiny(t), "no-such-tier", w); err == nil {
		t.Error("a tier without a prompt was planned")
	}
}

// An output folder outside the hidden directories would be readable inside, so
// it is masked.
func TestPlanMasksTheOutputFolder(t *testing.T) {
	r := testRunner(t, testSandbox(t, ""))
	// Any existing folder the sandbox does not hide anyway; Plan writes nothing.
	r.Out = "/usr/share"
	turns, err := r.Plan(oneTurnTask, probe.TierTechnical, claudecode.Workdir{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if argv := strings.Join(turns[0].Argv, " "); !strings.Contains(argv, "--tmpfs /usr/share ") {
		t.Errorf("the output folder is visible inside: %s", argv)
	}
}
