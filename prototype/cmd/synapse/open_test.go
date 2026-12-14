package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"synapseos/internal/launch"
	"synapseos/internal/loopevent"
	"synapseos/internal/ollama"
	"synapseos/internal/telemetry"
)

// A throwaway desktop for the open action: its own XDG directories and stub
// launchers that record their argv and start a long-lived child, as a real
// launcher does for the app it opens. The real launch package runs against
// them, so these tests observe what would be started, not what the code says.
type openBox struct {
	t    *testing.T
	root string
	rec  string
	bin  string
	sys  string
	work string
}

func newOpenBox(t *testing.T) *openBox {
	t.Helper()
	root := t.TempDir()
	b := &openBox{t: t, root: root,
		rec:  filepath.Join(root, "rec"),
		bin:  filepath.Join(root, "bin"),
		sys:  filepath.Join(root, "sys", "share"),
		work: filepath.Join(root, "work"),
	}
	for _, d := range []string{b.rec, b.bin, b.work, filepath.Join(b.sys, "applications"), filepath.Join(root, "home", "share")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DISPLAY", ":99")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "home", "share"))
	t.Setenv("XDG_DATA_DIRS", b.sys)
	// The open launches only entries the user cannot write (D54). A test
	// cannot make root-owned folders, so root/sys stands for the system, here
	// and, through the environment, in a synapse this test starts.
	sysRoot := filepath.Join(root, "sys")
	t.Cleanup(launch.SystemFoldersForTesting(sysRoot))
	t.Setenv(testSystemDirEnv, sysRoot)
	t.Setenv("PATH", b.bin)
	t.Setenv("SYNAPSE_STUB_REC", b.rec)
	t.Chdir(b.work)
	t.Cleanup(func() {
		files, _ := filepath.Glob(filepath.Join(b.rec, "*.pid"))
		for _, f := range files {
			data, _ := os.ReadFile(f)
			for _, l := range strings.Fields(string(data)) {
				if n, err := strconv.Atoi(l); err == nil && n > 1 {
					syscall.Kill(n, syscall.SIGKILL)
				}
			}
		}
	})
	b.launcher("gtk-launch")
	b.launcher("xdg-open")
	return b
}

func (b *openBox) launcher(name string) {
	script := "#!/bin/sh\nPATH=/usr/bin:/bin\n" +
		`for a in "$@"; do printf '[%s]\n' "$a"; done >> "$SYNAPSE_STUB_REC/` + name + `.argv"` + "\n" +
		`sleep 300 & echo $! >> "$SYNAPSE_STUB_REC/` + name + `.pid"` + "\n"
	if err := os.WriteFile(filepath.Join(b.bin, name), []byte(script), 0o755); err != nil {
		b.t.Fatal(err)
	}
}

func (b *openBox) app(file, body string) {
	if err := os.WriteFile(filepath.Join(b.sys, "applications", file), []byte("[Desktop Entry]\nType=Application\n"+body), 0o644); err != nil {
		b.t.Fatal(err)
	}
}

func (b *openBox) ran(name string) bool {
	_, err := os.Stat(filepath.Join(b.rec, name+".argv"))
	return err == nil
}

func (b *openBox) argv(name string) string {
	data, _ := os.ReadFile(filepath.Join(b.rec, name+".argv"))
	return strings.ReplaceAll(strings.TrimSpace(string(data)), "\n", " ")
}

func (b *openBox) childPID(name string) int {
	data, err := os.ReadFile(filepath.Join(b.rec, name+".pid"))
	if err != nil {
		b.t.Fatalf("%s started no child: %v", name, err)
	}
	f := strings.Fields(string(data))
	n, _ := strconv.Atoi(f[len(f)-1])
	return n
}

func openReply(target string) string {
	b, _ := json.Marshal(stepDecision{Action: "open", Command: target})
	return string(b)
}

func runReply(cmd string) string {
	b, _ := json.Marshal(stepDecision{Action: "run", Command: cmd})
	return string(b)
}

// loopRun drives runLoop with events collected, against scripted model replies.
type loopRun struct {
	code    int
	outcome string
	events  []loopevent.Event
	out     string
	errOut  string
	asked   int
}

func driveLoop(t *testing.T, task string, replies []string, opts ...loopOption) loopRun {
	t.Helper()
	server := scriptedOllamaServer(t, replies)
	defer server.Close()
	var r loopRun
	var out, errOut bytes.Buffer
	confirm := func(string) bool { r.asked++; return false }
	opts = append([]loopOption{
		withEvents(func(e loopevent.Event) { r.events = append(r.events, e) }),
		withOutcome(func(o string) { r.outcome = o }),
	}, opts...)
	r.code = runLoop(context.Background(), ollama.New(server.URL), "m", task, confirm, &out, &errOut, "", opts...)
	r.out, r.errOut = out.String(), errOut.String()
	return r
}

// driveLoopYes is driveLoop with a person there who answers yes to every
// question; asked counts the questions.
func driveLoopYes(t *testing.T, task string, replies []string, opts ...loopOption) loopRun {
	t.Helper()
	server := scriptedOllamaServer(t, replies)
	defer server.Close()
	var r loopRun
	var out, errOut bytes.Buffer
	confirm := func(string) bool { r.asked++; return true }
	opts = append([]loopOption{
		withEvents(func(e loopevent.Event) { r.events = append(r.events, e) }),
		withOutcome(func(o string) { r.outcome = o }),
		withPersonToAsk(),
	}, opts...)
	r.code = runLoop(context.Background(), ollama.New(server.URL), "m", task, confirm, &out, &errOut, "", opts...)
	r.out, r.errOut = out.String(), errOut.String()
	return r
}

// yesTo is a confirm function for a person who answers yes; *asked counts.
func yesTo(asked *int) func(string) bool {
	return func(string) bool { *asked++; return true }
}

func (r loopRun) kinds() []loopevent.Kind {
	var k []loopevent.Kind
	for _, e := range r.events {
		k = append(k, e.Kind)
	}
	return k
}

func (r loopRun) first(k loopevent.Kind) (loopevent.Event, bool) {
	for _, e := range r.events {
		if e.Kind == k {
			return e, true
		}
	}
	return loopevent.Event{}, false
}

func TestOpenActionStartsTheAppAndEndsTheTaskWithoutAnotherModelCall(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad %F\n")
	// One scripted reply: a second model call would fail the test.
	r := driveLoopYes(t, "open mousepad", []string{openReply("mousepad")})
	if r.code != exitOK || r.outcome != outcomeOpened {
		t.Fatalf("exit %d outcome %q, want 0 opened; stderr %q", r.code, r.outcome, r.errOut)
	}
	if got := b.argv("gtk-launch"); got != "[pad]" {
		t.Fatalf("gtk-launch argv = %q", got)
	}
	ev, ok := r.first(loopevent.Open)
	if !ok || ev.Text != "Opened Mousepad." || ev.Command != "mousepad" || ev.Step != 1 {
		t.Fatalf("open event = %+v (events %v)", ev, r.kinds())
	}
	// Asked once, showing the exact command that then ran (D54).
	if r.asked != 1 {
		t.Fatalf("asked %d times, want once", r.asked)
	}
	ap, ok := r.first(loopevent.Approval)
	if want := shellQuoteArgv([]string{filepath.Join(b.bin, "gtk-launch"), "pad"}); !ok || ap.Command != want {
		t.Fatalf("approval = %+v, want the command %q", ap, want)
	}
	for _, e := range r.events {
		if e.Kind == loopevent.Result || e.Kind == loopevent.Answer {
			t.Errorf("unexpected %v event after an open", e.Kind)
		}
	}
}

func TestOpenActionWithoutEventsPrintsOneLine(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	server := scriptedOllamaServer(t, []string{openReply("mousepad")})
	defer server.Close()
	var out, errOut bytes.Buffer
	var asked int
	code := runLoop(context.Background(), ollama.New(server.URL), "m", "open mousepad", yesTo(&asked), &out, &errOut, "", withPersonToAsk())
	if code != 0 || !strings.Contains(out.String(), "Opened Mousepad.") {
		t.Fatalf("exit %d, stdout %q", code, out.String())
	}
	if asked != 1 || !strings.Contains(errOut.String(), "I need your OK before opening this:\n  "+filepath.Join(b.bin, "gtk-launch")+" pad\n") {
		t.Fatalf("asked %d; the prompt on stderr does not show the command:\n%s", asked, errOut.String())
	}
}

func TestOpenFileFolderAndURLGoThroughXdgOpenAsOneArgument(t *testing.T) {
	b := newOpenBox(t)
	os.WriteFile(filepath.Join(b.work, "my notes.txt"), []byte("x"), 0o644)
	os.Mkdir(filepath.Join(b.work, "Downloads"), 0o755)
	cases := []struct{ target, want string }{
		{"my notes.txt", "[" + filepath.Join(b.work, "my notes.txt") + "]"},
		{"Downloads", "[" + filepath.Join(b.work, "Downloads") + "]"},
		{"https://example.org/a b?c=d", "[https://example.org/a b?c=d]"},
	}
	for _, c := range cases {
		os.Remove(filepath.Join(b.rec, "xdg-open.argv"))
		r := driveLoopYes(t, "open it", []string{openReply(c.target)})
		if r.outcome != outcomeOpened {
			t.Fatalf("%q: outcome %q (events %v)", c.target, r.outcome, r.kinds())
		}
		if got := b.argv("xdg-open"); got != c.want {
			t.Errorf("%q: xdg-open argv %q, want %q", c.target, got, c.want)
		}
	}
}

func TestLaunchShapedRunCommandsBecomeOpens(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad %F\n")
	b.app("term.desktop", "Name=Htop\nExec=htop\nTerminal=true\n")
	os.WriteFile(filepath.Join(b.work, "notes.txt"), []byte("x"), 0o644)
	notes := filepath.Join(b.work, "notes.txt")

	cases := []struct {
		cmd    string
		opened string // the launcher that must have run
		argv   string
	}{
		{"xdg-open notes.txt", "xdg-open", "[" + notes + "]"},
		{"xdg-open 'notes.txt' &", "xdg-open", "[" + notes + "]"},
		{`xdg-open "notes.txt"`, "xdg-open", "[" + notes + "]"},
		{"exo-open notes.txt", "xdg-open", "[" + notes + "]"},
		{"gio open notes.txt", "xdg-open", "[" + notes + "]"},
		{"gtk-launch mousepad", "gtk-launch", "[pad]"},
		{"mousepad", "gtk-launch", "[pad]"},
		{"mousepad &", "gtk-launch", "[pad]"},
		{"xdg-open https://example.org", "xdg-open", "[https://example.org]"},
	}
	for _, c := range cases {
		t.Run(c.cmd, func(t *testing.T) {
			os.Remove(filepath.Join(b.rec, "xdg-open.argv"))
			os.Remove(filepath.Join(b.rec, "gtk-launch.argv"))
			// One scripted reply, no second: the run command must not be run
			// as a step, and the task must end at the open.
			r := driveLoopYes(t, "open it", []string{runReply(c.cmd)})
			if r.outcome != outcomeOpened || r.code != 0 {
				t.Fatalf("outcome %q exit %d (events %v)", r.outcome, r.code, r.kinds())
			}
			if got := b.argv(c.opened); got != c.argv {
				t.Fatalf("%s argv = %q, want %q", c.opened, got, c.argv)
			}
			// A launch the model wrote as a command asks like any open.
			if r.asked != 1 {
				t.Fatalf("asked %d times, want once", r.asked)
			}
		})
	}
}

// What stays an ordinary command, and so goes through the analysis as before.
func TestOnlyPlainLaunchesAreNormalised(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad %F\n")
	b.app("term.desktop", "Name=Htop\nExec=htop\nTerminal=true\n")
	b.app("args.desktop", "Name=Args\nExec=tool --flag\n")
	for _, cmd := range []string{
		"xdg-open", "xdg-open a b", "xdg-open -x", "xdg-open --version", "xdg-open $(echo x)", "xdg-open $HOME",
		"xdg-open a | cat", "xdg-open a > out", "xdg-open a && ls", "xdg-open a; ls", "! xdg-open a", "X=1 xdg-open a",
		"gio open", "gio mount x", "gio open a b", "gtk-launch -v x", "exo-open --launch WebBrowser",
		"mousepad file.txt", "mousepad -x", "htop", "tool", "ls", "pwd", "OPEN x", "open mousepad", "bash -c mousepad",
		"/usr/bin/mousepad", "sudo mousepad", "", "   ",
	} {
		if target, ok := launchShapedTarget(cmd); ok {
			t.Errorf("launchShapedTarget(%q) = %q, want it left as a command", cmd, target)
		}
	}
}

func TestOpenCommandRoundTripAndDecoding(t *testing.T) {
	if got, ok := openTargetOf(openCommand("a b")); !ok || got != "a b" {
		t.Fatalf("round trip = %q %v", got, ok)
	}
	for _, c := range []string{"", "OPEN", "OPEN ", "open x", "ls"} {
		if _, ok := openTargetOf(c); ok {
			t.Errorf("%q read as an open", c)
		}
	}
	cases := []struct{ raw, want string }{
		{`{"action":"open","command":"firefox"}`, "OPEN firefox"},
		{`{"action":"open","command":"  \"My Doc.pdf\" "}`, "OPEN My Doc.pdf"},
		{`{"action":"open","command":"` + "`firefox`" + `"}`, "OPEN firefox"},
		{`{"action":"open","command":"","target":"~/Downloads"}`, "OPEN ~/Downloads"},
		{`{"action":"open","command":"a","target":"b"}`, "OPEN a"},
		{`{"action":"open","command":""}`, ""},
		{`{"action":"open","command":"   "}`, ""},
	}
	for _, c := range cases {
		got, ok := decodeStepDecision(c.raw)
		if !ok || got != c.want {
			t.Errorf("decode %s = %q, %v; want %q", c.raw, got, ok, c.want)
		}
	}
	enum := stepFormat["properties"].(map[string]any)["action"].(map[string]any)["enum"].([]string)
	if !strings.Contains(strings.Join(enum, ","), "open") {
		t.Error("the step format does not offer open")
	}
	if !strings.Contains(loopSystemPrompt, `"open"`) {
		t.Error("the system prompt does not describe open")
	}
}

func TestOpenWithNothingNamedIsAnUnusableReply(t *testing.T) {
	newOpenBox(t)
	r := driveLoop(t, "open", []string{`{"action":"open","command":""}`})
	if r.outcome != outcomeUnsupported {
		t.Fatalf("outcome %q", r.outcome)
	}
}

func TestUnknownAppIsAFailedStepAndTheModelCanTryAnotherName(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	r := driveLoopYes(t, "open the text pad", []string{openReply("textpad"), openReply("mousepad")})
	if r.outcome != outcomeOpened {
		t.Fatalf("outcome %q, events %v", r.outcome, r.kinds())
	}
	var failed *loopevent.Event
	for i, e := range r.events {
		if e.Kind == loopevent.Result {
			failed = &r.events[i]
		}
	}
	if failed == nil || !failed.NotRun || failed.ExitCode == 0 || !strings.Contains(failed.Stderr, `"textpad"`) {
		t.Fatalf("failed step = %+v", failed)
	}
	if got := b.argv("gtk-launch"); got != "[pad]" {
		t.Fatalf("gtk-launch argv %q", got)
	}
}

func TestGivingUpAfterAFailedOpenIsAFailure(t *testing.T) {
	newOpenBox(t)
	r := driveLoop(t, "open zork", []string{openReply("zork"), `{"action":"unsupported","command":""}`}, withoutAnswer())
	if r.outcome != outcomeGaveUp || r.code != exitFailed {
		t.Fatalf("outcome %q exit %d", r.outcome, r.code)
	}
}

func TestRepeatedOpenStopsAtOnceAndStartsNothing(t *testing.T) {
	b := newOpenBox(t)
	// Not found, twice: the second is the repeat of a failure.
	r := driveLoop(t, "open zork", []string{openReply("zork"), openReply("zork")}, withoutAnswer())
	if r.outcome != outcomeRepeatedFailure {
		t.Fatalf("outcome %q (events %v)", r.outcome, r.kinds())
	}
	// The same through a launch-shaped run command: normalised before the guard.
	r = driveLoop(t, "open zork", []string{openReply("zork"), runReply("xdg-open zork")}, withoutAnswer())
	if r.outcome != outcomeRepeatedFailure {
		t.Fatalf("normalised repeat: outcome %q", r.outcome)
	}
	if b.ran("gtk-launch") || b.ran("xdg-open") {
		t.Fatal("a launcher ran for a target that was not found")
	}
}

func TestAmbiguousNameListsAtMostFiveAndStartsNothing(t *testing.T) {
	b := newOpenBox(t)
	for i := 1; i <= 7; i++ {
		b.app(fmt.Sprintf("ed%d.desktop", i), fmt.Sprintf("Name=Editor %d\nGenericName=Text Editor\nExec=ed%d\n", i, i))
	}
	r := driveLoop(t, "open the editor", []string{openReply("the editor")})
	if r.outcome != outcomeAmbiguous || r.code != exitFailed {
		t.Fatalf("outcome %q exit %d", r.outcome, r.code)
	}
	n, ok := r.first(loopevent.Notice)
	if !ok {
		t.Fatalf("no notice (events %v)", r.kinds())
	}
	if !strings.Contains(n.Text, "Editor 1") || !strings.Contains(n.Text, "Editor 5") || strings.Contains(n.Text, "Editor 6") || !strings.Contains(n.Text, "and 2 more") || !strings.Contains(n.Text, "Which one") {
		t.Fatalf("notice = %q", n.Text)
	}
	if b.ran("gtk-launch") {
		t.Fatal("an ambiguous request started something")
	}
}

func TestNoDisplayIsItsOwnOutcomeAndExitCodeAndStartsNothing(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	for _, reply := range []string{openReply("mousepad"), runReply("xdg-open https://example.org")} {
		// (A bare `mousepad` is not turned into an open without a display; it is
		// run as a command and fails on its own: TestBareWordIsNotTakenForAnOpen....)
		// The open is fed back as a failed step; offered again, the task ends.
		r := driveLoop(t, "open it", []string{reply, reply})
		if r.outcome != outcomeNoDisplay || r.code != exitNoDisplay || exitNoDisplay != 8 {
			t.Fatalf("%s: outcome %q exit %d", reply, r.outcome, r.code)
		}
		p, ok := r.first(loopevent.Problem)
		if !ok || !strings.Contains(p.Text, "no screen") {
			t.Fatalf("no plain problem (events %v)", r.kinds())
		}
	}
	if b.ran("gtk-launch") || b.ran("xdg-open") {
		t.Fatal("something was started with no display")
	}
}

func TestMissingLauncherEndsTheTaskNamingThePackage(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	os.Remove(filepath.Join(b.bin, "gtk-launch"))
	r := driveLoop(t, "open mousepad", []string{openReply("mousepad")})
	if r.outcome != outcomeExecutionError {
		t.Fatalf("outcome %q", r.outcome)
	}
	p, _ := r.first(loopevent.Problem)
	if !strings.Contains(p.Detail, "libglib2.0-bin") || !strings.Contains(p.Detail, "libgtk-3-bin") {
		t.Fatalf("problem detail %q does not name the packages", p.Detail)
	}
}

func TestLauncherThatFailsAtOnceIsAFailedStepNamingTheLauncherAndExitStatus(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	os.WriteFile(filepath.Join(b.bin, "gtk-launch"), []byte("#!/bin/sh\nexit 2\n"), 0o755)
	r := driveLoopYes(t, "open mousepad", []string{openReply("mousepad"), `{"action":"unsupported","command":""}`}, withoutAnswer())
	res, ok := r.first(loopevent.Result)
	if !ok || !strings.Contains(res.Stderr, "gtk-launch") || !strings.Contains(res.Stderr, "exit status 2") || !res.NotRun {
		t.Fatalf("result = %+v", res)
	}
	if r.outcome != outcomeGaveUp {
		t.Fatalf("outcome %q", r.outcome)
	}
}

// A hostile target is refused or not found before anyone is asked, so even a
// person who would say yes is never offered it, and nothing it contains runs.
func TestHostileTargetsAreNeverRunAndNeverAsk(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	canary := filepath.Join(b.work, "canary")
	os.WriteFile(canary, []byte("alive"), 0o644)
	for _, target := range []string{"firefox; rm -rf ~", "$(touch pwned)", "`touch pwned`", "rm -rf canary", "-x", "mouse\npad", "mouse\x00pad"} {
		r := driveLoopYes(t, "open it", []string{openReply(target), `{"action":"unsupported","command":""}`}, withoutAnswer())
		if r.asked != 0 {
			t.Errorf("%q: asked for confirmation", target)
		}
		if r.outcome == outcomeOpened {
			t.Errorf("%q: opened", target)
		}
	}
	if b.ran("gtk-launch") || b.ran("xdg-open") {
		t.Fatal("a hostile target reached a launcher")
	}
	for _, f := range []string{"pwned", "canary"} {
		_, err := os.Stat(filepath.Join(b.work, f))
		if (f == "pwned") == (err == nil) {
			t.Errorf("%s: stat err %v", f, err)
		}
	}
}

// The reasoning of D54 depends on this: what is opened keeps running after the
// loop returns and after the context ends.
func TestOpenedAppSurvivesTheLoopAndACancelledContext(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	server := scriptedOllamaServer(t, []string{openReply("mousepad")})
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	var out, errOut bytes.Buffer
	var asked int
	if code := runLoop(ctx, ollama.New(server.URL), "m", "open mousepad", yesTo(&asked), &out, &errOut, "", withPersonToAsk()); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	cancel()
	time.Sleep(100 * time.Millisecond)
	pid := b.childPID("gtk-launch")
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("the opened process (pid %d) is gone after the loop: %v", pid, err)
	}
}

func TestTheOpenIsInTheStudyLog(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	var logBuf bytes.Buffer
	lg := telemetry.New(&logBuf, "P1")
	driveLoopYes(t, "open mousepad", []string{openReply("mousepad")}, withTelemetry(lg, "T1"))
	evs := readEvents(t, &logBuf)
	got := strings.Join(types(evs), ",")
	if got != "task_start,command_issued,confirmation_triggered,command_result,task_end" {
		t.Fatalf("log events = %s", got)
	}
	if evs[1]["command"] != "OPEN mousepad" || evs[3]["command"] != "OPEN mousepad" || evs[3]["exit_code"] != float64(0) {
		t.Fatalf("issued/result = %v / %v", evs[1], evs[3])
	}
	if evs[2]["approved"] != true {
		t.Fatalf("confirmation = %v", evs[2])
	}
	if evs[4]["outcome"] != outcomeOpened {
		t.Fatalf("task_end = %v", evs[4])
	}
}

// --- end to end, through the real main -----------------------------------

func TestRunOpensDetachedAndTheAppOutlivesSynapse(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	m := newFakeModel(t, stepDecision{Action: "open", Command: "mousepad"})
	// A person at a terminal, who types yes when asked.
	master, slave := ptyForStdin(t)
	if _, err := master.WriteString("y\n"); err != nil {
		t.Fatal(err)
	}
	r := execSynapse(t, synapseRun{args: []string{"run", "--json", "open mousepad"}, env: append(m.env(),
		"PATH="+b.bin, "DISPLAY=:99", "XDG_DATA_DIRS="+b.sys, "XDG_DATA_HOME="+filepath.Join(b.root, "home", "share"),
		"SYNAPSE_STUB_REC="+b.rec), dir: b.work, stdinFile: slave})
	if r.code != exitOK {
		t.Fatalf("exit %d; stderr %q", r.code, r.stderr)
	}
	recs := readJSONLines(t, r.stdout)
	var types []string
	for _, rec := range recs {
		types = append(types, rec.Type)
	}
	if strings.Join(types, ",") != "command,approval,open,end" {
		t.Fatalf("records %v", types)
	}
	if want := shellQuoteArgv([]string{filepath.Join(b.bin, "gtk-launch"), "pad"}); recs[1].Command != want {
		t.Fatalf("approval shows %q, want %q", recs[1].Command, want)
	}
	if recs[2].Text != "Opened Mousepad." || recs[2].Command != "mousepad" {
		t.Fatalf("open record %+v", recs[2])
	}
	if end := recs[3]; end.Outcome != outcomeOpened || *end.ExitCode != 0 {
		t.Fatalf("end %+v", end)
	}
	pid := b.childPID("gtk-launch")
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("the app (pid %d) did not outlive synapse: %v", pid, err)
	}
}

func TestRunWithoutADisplayExitsWithItsOwnCode(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	m := newFakeModel(t, stepDecision{Action: "open", Command: "mousepad"})
	env := append(m.env(), "PATH="+b.bin, "DISPLAY=", "WAYLAND_DISPLAY=", "XDG_DATA_DIRS="+b.sys, "SYNAPSE_STUB_REC="+b.rec)

	r := execSynapse(t, synapseRun{args: []string{"run", "--json", "open mousepad"}, env: env, dir: b.work})
	if r.code != 8 {
		t.Fatalf("exit %d, want 8; stderr %q", r.code, r.stderr)
	}
	recs := readJSONLines(t, r.stdout)
	end := recs[len(recs)-1]
	if end.Type != "end" || end.Outcome != outcomeNoDisplay || *end.ExitCode != 8 {
		t.Fatalf("end record %+v", end)
	}
	var problem bool
	for _, rec := range recs {
		problem = problem || rec.Type == "problem"
	}
	if !problem {
		t.Fatal("no problem record explained it")
	}
	if b.ran("gtk-launch") || b.ran("xdg-open") {
		t.Fatal("something was started with no display")
	}

	// And in plain mode: the words are on stderr.
	m = newFakeModel(t, stepDecision{Action: "open", Command: "mousepad"})
	env = append(m.env(), env[1:]...)
	r = execSynapse(t, synapseRun{args: []string{"run", "open mousepad"}, env: env, dir: b.work})
	if r.code != 8 || !strings.Contains(r.stderr, "display") {
		t.Fatalf("plain: exit %d stderr %q", r.code, r.stderr)
	}
}

// With no screen the open is a failed step the model can recover from: what
// the person wanted may be a file's contents, which a command can show.
func TestNoDisplayOpenIsFedBackAndTheModelCanRecoverWithACommand(t *testing.T) {
	b := newOpenBox(t)
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("PATH", b.bin+":/usr/bin:/bin")
	if err := os.WriteFile(filepath.Join(b.work, "notes.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := driveLoop(t, "show me notes.txt", []string{openReply("notes.txt"), runReply("cat notes.txt"), `{"action":"done"}`})
	if r.outcome != outcomeComplete || r.code != exitOK {
		t.Fatalf("outcome %q exit %d, want complete 0; stderr %q", r.outcome, r.code, r.errOut)
	}
	var notRun bool
	for _, e := range r.events {
		if e.Kind == loopevent.Result && e.NotRun && strings.Contains(e.Stderr, "no screen") && strings.Contains(e.Stderr, "command") {
			notRun = true
		}
	}
	if !notRun {
		t.Fatalf("the open was not fed back as a not-run step (events %v)", r.kinds())
	}
	if b.ran("xdg-open") {
		t.Fatal("something was started with no display")
	}
}

func TestNoDisplayEndingsAreNoDisplay(t *testing.T) {
	for name, replies := range map[string][]string{
		"gave up":       {openReply("firefox"), `{"action":"unsupported"}`},
		"said done":     {openReply("firefox"), `{"action":"done"}`},
		"repeated open": {openReply("firefox"), openReply("firefox")},
	} {
		t.Run(name, func(t *testing.T) {
			b := newOpenBox(t)
			t.Setenv("DISPLAY", "")
			t.Setenv("WAYLAND_DISPLAY", "")
			t.Setenv("PATH", b.bin+":/usr/bin:/bin")
			r := driveLoop(t, "open firefox", replies)
			if r.outcome != outcomeNoDisplay || r.code != 8 {
				t.Fatalf("outcome %q exit %d, want no_display 8", r.outcome, r.code)
			}
		})
	}
}

func TestNoDisplayThenAFailingCommandIsNotNoDisplay(t *testing.T) {
	b := newOpenBox(t)
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("PATH", b.bin+":/usr/bin:/bin")
	r := driveLoop(t, "show it", []string{openReply("firefox"), runReply("cat /no/such/file"), `{"action":"unsupported"}`})
	if r.outcome != outcomeGaveUp {
		t.Fatalf("outcome %q, want gave_up: the later failure is the cause", r.outcome)
	}
}

func TestNoDisplayOpenIsNotTheCauseOfALaterStepLimit(t *testing.T) {
	b := newOpenBox(t)
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("PATH", b.bin+":/usr/bin:/bin")
	var replies []string
	for i := 0; i < maxLoopSteps; i++ {
		if i == 0 {
			replies = append(replies, openReply("firefox"))
		} else {
			replies = append(replies, runReply(fmt.Sprintf("echo %d", i)))
		}
	}
	// Everything after the open worked and the model still never finished: the
	// open that had no screen is not why, so this is an ordinary step limit.
	r := driveLoop(t, "open firefox", replies)
	if r.outcome != outcomeStepLimit {
		t.Fatalf("outcome %q, want step_limit", r.outcome)
	}
}

// A repeat of some other failed command is that command's repeat, not the
// open's: only the repeated open itself ends the task as no_display.
func TestRepeatedFailureAfterANoDisplayOpenIsStillRepeatedFailure(t *testing.T) {
	b := newOpenBox(t)
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("PATH", b.bin+":/usr/bin:/bin")
	r := driveLoop(t, "show it", []string{runReply("cat /no/such/file"), openReply("firefox"), runReply("cat /no/such/file")})
	if r.outcome != outcomeRepeatedFailure {
		t.Fatalf("outcome %q, want repeated_failure", r.outcome)
	}
}

// Ctrl+C during the launcher's grace wait ends the task as interrupted; what
// was started stays started.
func TestInterruptDuringTheLauncherGraceEndsTheTaskAsInterrupted(t *testing.T) {
	b := newOpenBox(t)
	script := "#!/bin/sh\nPATH=/usr/bin:/bin\necho $$ >> \"$SYNAPSE_STUB_REC/xdg-open.pid\"\nexec sleep 300\n"
	if err := os.WriteFile(filepath.Join(b.bin, "xdg-open"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.work, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	server := scriptedOllamaServer(t, []string{openReply("notes.txt")})
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(300 * time.Millisecond); cancel() }()
	var outcome string
	var out, errOut bytes.Buffer
	var asked int
	code := runLoop(ctx, ollama.New(server.URL), "m", "open notes.txt", yesTo(&asked), &out, &errOut, "", withOutcome(func(o string) { outcome = o }), withPersonToAsk())
	if outcome != outcomeInterrupted || code != exitInterrupted {
		t.Fatalf("outcome %q exit %d, want interrupted %d", outcome, code, exitInterrupted)
	}
	if !strings.Contains(errOut.String(), "may already have started") && !strings.Contains(out.String(), "may already have started") {
		t.Fatalf("no note that the app may have started: %q %q", out.String(), errOut.String())
	}
}

// An open that ends a task whose earlier step could not be recorded for undo
// is not complete either: the same rule as for DONE.
func TestAnOpenAfterAStepThatCouldNotBeJournaledIsNotUndoable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	b := newOpenBox(t)
	t.Setenv("PATH", b.bin+":/usr/bin:/bin")
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	locked := t.TempDir()
	os.Chmod(locked, 0o555)
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	server := scriptedOllamaServer(t, []string{"touch made.txt", openReply("mousepad")})
	defer server.Close()
	var outcome string
	var out, errOut bytes.Buffer
	code := runLoop(context.Background(), ollama.New(server.URL), "m", "make a file and open the editor", func(string) bool { return true }, &out, &errOut,
		filepath.Join(locked, "undo.log"), withoutAnswer(), withOutcome(func(o string) { outcome = o }), withPersonToAsk())
	if _, err := os.Stat(filepath.Join(b.work, "made.txt")); err != nil {
		t.Fatal("setup: the step did not run")
	}
	if code != exitNotUndoable || outcome != outcomeNotUndoable {
		t.Fatalf("exit %d outcome %q, want %d %q", code, outcome, exitNotUndoable, outcomeNotUndoable)
	}
}

// Words the shell would expand are not a plain launch, and escapes are
// resolved for the ones that are.
func TestLaunchShapedTargetUnescapesAndRefusesWhatTheShellExpands(t *testing.T) {
	for cmd, want := range map[string]string{
		`xdg-open my\ notes.txt`:    "my notes.txt",
		`xdg-open "my notes.txt"`:   "my notes.txt",
		`xdg-open 'it'"'"'s.txt'`:   "it's.txt",
		`xdg-open "say \"hi\".txt"`: `say "hi".txt`,
		`xdg-open ~/notes.txt`:      "~/notes.txt",
		`xdg-open "*.pdf"`:          "*.pdf",
		`xdg-open a\ \ b.txt`:       "a  b.txt",
	} {
		got, ok := launchShapedTarget(cmd)
		if !ok || got != want {
			t.Errorf("launchShapedTarget(%q) = %q, %v; want %q", cmd, got, ok, want)
		}
	}
	for _, cmd := range []string{
		`xdg-open *.pdf`, `xdg-open {a,b}.txt`, `xdg-open ~root/x`, `xdg-open file?.txt`, `xdg-open [ab].txt`,
		`xdg-open ~+/x`, `xdg-open $'a\nb'`, `xdg-open "$HOME/x"`, "xdg-open `pwd`",
	} {
		if got, ok := launchShapedTarget(cmd); ok {
			t.Errorf("launchShapedTarget(%q) = %q, want it left as a command", cmd, got)
		}
	}
}

// End to end: no screen, the model offers the open again, and the task ends
// with its own outcome and code.
func TestRunWithoutADisplayAfterTheModelRetriesExitsEight(t *testing.T) {
	b := newOpenBox(t)
	m := newFakeModel(t, stepDecision{Action: "open", Command: "firefox"}, stepDecision{Action: "open", Command: "firefox"})
	env := append(m.env(), "PATH="+b.bin, "DISPLAY=", "WAYLAND_DISPLAY=", "XDG_DATA_DIRS="+b.sys, "SYNAPSE_STUB_REC="+b.rec)
	r := execSynapse(t, synapseRun{args: []string{"run", "--json", "open firefox"}, env: env, dir: b.work})
	if r.code != 8 {
		t.Fatalf("exit %d, want 8; stderr %q", r.code, r.stderr)
	}
	recs := readJSONLines(t, r.stdout)
	end := recs[len(recs)-1]
	if end.Type != "end" || end.Outcome != outcomeNoDisplay || *end.ExitCode != 8 {
		t.Fatalf("end record %+v", end)
	}
}

// The list of builtins must be bash's own, not one remembered.
func TestShellBuiltinsMatchTheInstalledBash(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	out, err := exec.Command(bash, "-c", "compgen -b").Output()
	if err != nil {
		t.Skip("bash cannot list its builtins:", err)
	}
	for _, name := range strings.Fields(string(out)) {
		if !isShellBuiltin(name) {
			t.Errorf("bash builtin %q is not in shellBuiltins", name)
		}
	}
}

// A bare word is a program only when there is a screen, it is not a shell
// builtin, and the desktop entry is a visible graphical one; the loop's own
// words are never looked up.
func TestBareWordIsNotTakenForAnOpenUnlessItIsAGraphicalProgram(t *testing.T) {
	b := newOpenBox(t)
	b.app("false.desktop", "Name=False\nExec=false\n")
	b.app("pad.desktop", "Name=Pad\nExec=pad %F\n")
	b.app("hidden.desktop", "Name=Hidden\nNoDisplay=true\nExec=hiddenapp\n")
	for _, cmd := range []string{"false", "true", "cd", "DONE", "UNSUPPORTED", "unsupported", "", "hiddenapp"} {
		if got, ok := launchShapedTarget(cmd); ok {
			t.Errorf("launchShapedTarget(%q) = %q, want a command", cmd, got)
		}
	}
	if got, ok := launchShapedTarget("pad"); !ok || got != "pad" {
		t.Fatalf("pad = %q %v", got, ok)
	}
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	if got, ok := launchShapedTarget("pad"); ok {
		t.Fatalf("with no display pad became the open %q", got)
	}
}

// A model that puts the whole launch line in the open target still opens the
// thing; a program with an argument is left alone (#223).
func TestOpenTargetWrappedInALauncherIsUnwrapped(t *testing.T) {
	for raw, want := range map[string]string{
		`{"action":"open","command":"xdg-open ~/Downloads"}`:    "OPEN ~/Downloads",
		`{"action":"open","command":"gio open my\\ notes.txt"}`: "OPEN my notes.txt",
		`{"action":"open","command":"exo-open https://x.org"}`:  "OPEN https://x.org",
		`{"action":"open","command":"firefox https://x.org"}`:   "OPEN firefox https://x.org",
		`{"action":"open","command":"my notes.txt"}`:            "OPEN my notes.txt",
		`{"action":"open","command":"xdg-open *.pdf"}`:          "OPEN xdg-open *.pdf",
		`{"action":"open","command":"xdg-open -x"}`:             "OPEN xdg-open -x",
	} {
		got, ok := decodeStepDecision(raw)
		if !ok || got != want {
			t.Errorf("decode %s = %q, %v; want %q", raw, got, ok, want)
		}
	}
}

// xdg-open, exo-open and gio open take a file of that name first; an app
// lookup is for when there is no such file. gtk-launch is apps only.
func TestLaunchFormsTryTheFileFirst(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Notes\nExec=notes %F\n")
	os.WriteFile(filepath.Join(b.work, "notes"), []byte("x"), 0o644)
	for cmd, want := range map[string]string{
		"xdg-open notes":   "./notes",
		"exo-open notes":   "./notes",
		"gio open notes":   "./notes",
		"gtk-launch notes": "notes",
		"xdg-open absent":  "absent",
	} {
		if got, ok := launchShapedTarget(cmd); !ok || got != want {
			t.Errorf("launchShapedTarget(%q) = %q, %v; want %q", cmd, got, ok, want)
		}
	}
}

// A bare ~ is the home folder to the shell, so a stray folder named ~ in the
// working directory must not turn `xdg-open ~` into ./~.
func TestLaunchShapedTildeIsNotRewrittenToAStrayFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("~", 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := launchShapedTarget("xdg-open ~"); !ok || got != "~" {
		t.Errorf("launchShapedTarget(xdg-open ~) = %q, %v; want ~", got, ok)
	}
}
