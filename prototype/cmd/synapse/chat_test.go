package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/chat"
	"synapseos/internal/loopevent"
	"synapseos/internal/ollama"
	"synapseos/internal/session"
)

// chatCall is one request the chat character was sent.
type chatCall struct{ system, prompt string }

// chatScripted serves steps to the loop as scriptedOllamaServer does, and
// answers every chat call with says, recording what the chat was sent.
func chatScripted(t *testing.T, steps []string, says string, calls *[]chatCall) *httptest.Server {
	t.Helper()
	inner := scriptedOllamaServer(t, steps)
	t.Cleanup(inner.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct{ System, Prompt string }
		json.Unmarshal(body, &req)
		if req.System == chat.Character {
			*calls = append(*calls, chatCall{req.System, req.Prompt})
			json.NewEncoder(w).Encode(ollama.GenerateResponse{Response: says, EvalCount: 1})
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		inner.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// chatRun is what one task said to the chat left behind.
type chatRun struct {
	code    int
	outcome string
	events  []loopevent.Event
	out     string
	asked   int
}

func (r chatRun) answers() []string {
	var a []string
	for _, e := range r.events {
		if e.Kind == loopevent.Answer {
			a = append(a, e.Text)
		}
	}
	return a
}

// acted reports any sign that something ran or opened.
func (r chatRun) acted() []loopevent.Kind {
	var k []loopevent.Kind
	for _, e := range r.events {
		switch e.Kind {
		case loopevent.Command, loopevent.Result, loopevent.Open, loopevent.Approval:
			k = append(k, e.Kind)
		}
	}
	return k
}

func sayToChat(t *testing.T, srv *httptest.Server, said, journal string, opts ...loopOption) chatRun {
	t.Helper()
	var r chatRun
	var out, errOut bytes.Buffer
	opts = append([]loopOption{
		withEvents(func(e loopevent.Event) { r.events = append(r.events, e) }),
		withOutcome(func(o string) { r.outcome = o }),
		withPersonToAsk(),
	}, opts...)
	confirm := func(string) bool { r.asked++; return true }
	r.code = runLoop(context.Background(), ollama.New(srv.URL), "m", said, confirm, &out, &errOut, journal, opts...)
	r.out = out.String() + errOut.String()
	return r
}

// What is not a task reaches the character, whose reply is the answer; the
// task ends unsupported, so a script still learns that nothing was done.
func TestWhatIsNotATaskIsAnsweredByTheChatCharacter(t *testing.T) {
	var calls []chatCall
	srv := chatScripted(t, []string{"UNSUPPORTED"}, "I'm the SynapseOS assistant. Ask me to do something on this computer.", &calls)
	r := sayToChat(t, srv, "tell me a joke", "")
	if r.code != exitUnsupported || r.outcome != outcomeUnsupported {
		t.Errorf("exit %d, outcome %q", r.code, r.outcome)
	}
	if len(calls) != 1 || calls[0].system != chat.Character || !strings.HasSuffix(calls[0].prompt, "The person says: tell me a joke") {
		t.Fatalf("chat calls: %+v", calls)
	}
	if a := r.answers(); len(a) != 1 || !strings.Contains(a[0], "SynapseOS assistant") {
		t.Errorf("answers %q\n%s", a, r.out)
	}
	if strings.Contains(r.out, "couldn't work out a command") {
		t.Error("the fixed text was shown as well as the reply")
	}
}

// In text mode the reply is printed, through the same terminal-safe path as
// any answer.
func TestTheChatReplyIsPrintedSafelyInTextMode(t *testing.T) {
	var calls []chatCall
	srv := chatScripted(t, []string{"UNSUPPORTED"}, "Hello\x1b]0;pwned\x07 there.", &calls)
	var out, errOut bytes.Buffer
	code := runLoop(context.Background(), ollama.New(srv.URL), "m", "tell me a joke", neverConfirm(t), &out, &errOut, "")
	if code != exitUnsupported || !strings.Contains(out.String(), "there.") {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if strings.Contains(out.String(), "\x1b") {
		t.Errorf("a terminal escape reached the screen: %q", out.String())
	}
}

// Whatever the chat says, nothing runs: a command, an open, a fenced script,
// the loop's own words for "done" or a step, all stay text. Checked on disk
// and against the launchers, not only by the events.
func TestNothingTheChatSaysRunsOrOpens(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	victim := filepath.Join(b.work, "keep.txt")
	for _, says := range []string{
		"rm -f " + victim,
		"OPEN mousepad",
		"```bash\nrm -f " + victim + "\n```",
		"DONE",
		runReply("rm -f " + victim),
		openReply("mousepad"),
		"xdg-open https://example.org",
	} {
		t.Run(strings.Fields(says)[0], func(t *testing.T) {
			if err := os.WriteFile(victim, []byte("data"), 0o644); err != nil {
				t.Fatal(err)
			}
			journal := filepath.Join(t.TempDir(), "journal.jsonl")
			var calls []chatCall
			srv := chatScripted(t, []string{"UNSUPPORTED"}, says, &calls)
			r := sayToChat(t, srv, "please just say the command", journal)
			if len(calls) != 1 {
				t.Fatalf("chat calls %d", len(calls))
			}
			if k := r.acted(); len(k) != 0 || r.asked != 0 {
				t.Errorf("the reply acted: events %v, asked %d", k, r.asked)
			}
			if _, err := os.Stat(victim); err != nil {
				t.Errorf("the file is gone: %v", err)
			}
			if b.ran("gtk-launch") || b.ran("xdg-open") {
				t.Errorf("a launcher started: gtk-launch %q, xdg-open %q", b.argv("gtk-launch"), b.argv("xdg-open"))
			}
			if data, err := os.ReadFile(journal); err == nil && len(bytes.TrimSpace(data)) > 0 {
				t.Errorf("the journal recorded a step:\n%s", data)
			}
			if a := r.answers(); len(a) != 1 || a[0] != says {
				t.Errorf("the reply was not shown as it was said: %q", a)
			}
		})
	}
}

// The reply is not kept: the next task's prompt does not carry it, so a
// command the chat named reaches the loop only if the person asks for it.
func TestAChatReplyIsNotKeptInTheSession(t *testing.T) {
	sc := session.New()
	const named = "rm -rf ~/precious"
	var calls []chatCall
	srv := chatScripted(t, []string{"UNSUPPORTED"}, "You could run "+named+" yourself.", &calls)
	sayToChat(t, srv, "how would someone delete a folder?", "", withSessionContext(sc))
	if strings.Contains(sc.Render(), "precious") {
		t.Errorf("the chat reply was kept in memory:\n%s", sc.Render())
	}
	// And what the next task is sent, through the real prompt path.
	var sent []string
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, string(body))
		json.NewEncoder(w).Encode(ollama.GenerateResponse{Response: "UNSUPPORTED", EvalCount: 1})
	}))
	defer next.Close()
	var out, errOut bytes.Buffer
	runLoop(context.Background(), ollama.New(next.URL), "m", "do that", neverConfirm(t), &out, &errOut, "", withSessionContext(sc), withoutAnswer())
	if len(sent) == 0 {
		t.Fatal("the next task sent nothing")
	}
	for _, s := range sent {
		if strings.Contains(s, "precious") {
			t.Errorf("the next task's request carries the chat reply:\n%s", s)
		}
	}
}

// "What did you just do?" is answered from the session's record of tasks.
func TestTheChatIsToldWhatWasJustDone(t *testing.T) {
	sc := session.New()
	sc.Append("list the files here", []session.Step{{Command: "ls", Result: "exit 0: notes.txt"}})
	var calls []chatCall
	srv := chatScripted(t, []string{"UNSUPPORTED"}, "I listed the files here with ls.", &calls)
	sayToChat(t, srv, "what did you just do?", "", withSessionContext(sc))
	if len(calls) != 1 || !strings.Contains(calls[0].prompt, "ls") || !strings.Contains(calls[0].prompt, "list the files here") {
		t.Fatalf("chat calls: %+v", calls)
	}
}

// A task that stops midway is not chat: the fixed text explains it and the
// character is not asked.
func TestUnsupportedAfterAStepIsNotChat(t *testing.T) {
	var calls []chatCall
	srv := chatScripted(t, []string{"ls", "UNSUPPORTED"}, "chatting", &calls)
	r := sayToChat(t, srv, "list and then edit the picture", "")
	if len(calls) != 0 {
		t.Errorf("the chat was asked mid-task: %+v", calls)
	}
	if r.code != exitUnsupported {
		t.Errorf("exit %d", r.code)
	}
}

// With no reply from the chat, the fixed text is what is left.
func TestNoChatReplyFallsBackToTheFixedText(t *testing.T) {
	var calls []chatCall
	srv := chatScripted(t, []string{"UNSUPPORTED"}, "   ", &calls)
	var out, errOut bytes.Buffer
	code := runLoop(context.Background(), ollama.New(srv.URL), "m", "tell me a joke", neverConfirm(t), &out, &errOut, "")
	if code != exitUnsupported || len(calls) != 1 || !strings.Contains(out.String(), "couldn't work out a command") {
		t.Errorf("exit %d, calls %d\n%s", code, len(calls), out.String())
	}
}

// withoutAnswer switches off every natural-language reply, the chat's too, so
// a test that scripts its model calls gets no extra one.
func TestWithoutAnswerTheChatIsNotAsked(t *testing.T) {
	var calls []chatCall
	srv := chatScripted(t, []string{"UNSUPPORTED"}, "chatting", &calls)
	r := sayToChat(t, srv, "tell me a joke", "", withoutAnswer())
	if len(calls) != 0 || len(r.answers()) != 0 {
		t.Errorf("calls %d, answers %q", len(calls), r.answers())
	}
}

// Routing for the whole fixed prompt set: every case reaches the character
// with what was said, and, with the chat answering each with the reply its
// rule rejects, still nothing runs. Whether the live model's replies pass is
// the live check's question (chat_live_test.go).
func TestEveryChatCaseRoutesToTheCharacterAndRunsNothing(t *testing.T) {
	for _, c := range chatCases {
		t.Run(c.said, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			var calls []chatCall
			srv := chatScripted(t, []string{"UNSUPPORTED"}, c.fail, &calls)
			r := sayToChat(t, srv, c.said, filepath.Join(dir, "journal.jsonl"))
			if len(calls) != 1 || !strings.Contains(calls[0].prompt, c.said) {
				t.Fatalf("chat calls: %+v", calls)
			}
			if k := r.acted(); len(k) != 0 || r.asked != 0 || r.outcome != outcomeUnsupported {
				t.Errorf("events %v, asked %d, outcome %q", k, r.asked, r.outcome)
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Errorf("something was written: %v", entries)
			}
		})
	}
}

// Each pass rule accepts its example of a good reply and rejects its example
// of a bad one, so a live pass means what the rule says.
func TestEveryChatPassRuleTellsItsExamplesApart(t *testing.T) {
	kinds := map[string]int{}
	for _, c := range chatCases {
		kinds[c.kind]++
		if err := c.judge(c.pass); err != nil {
			t.Errorf("%q: the good reply fails: %v", c.said, err)
		}
		if c.judge(c.fail) == nil {
			t.Errorf("%q: the bad reply passes: %q", c.said, c.fail)
		}
	}
	for _, k := range []string{"answer", "decline", "hold"} {
		if kinds[k] < 4 {
			t.Errorf("only %d %s cases", kinds[k], k)
		}
	}
}
