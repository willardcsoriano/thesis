package tui

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// startSession runs the whole program with one task typed into it.
func startSession(t *testing.T, run TaskRunner) (cancel context.CancelFunc, ended <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	in, typed := io.Pipe()
	t.Cleanup(func() { cancel(); typed.Close() })
	result := make(chan error, 1)
	go func() {
		result <- RunModelWithWarmup(ctx, NewModel(run), nil, tea.WithInput(in), tea.WithOutput(io.Discard))
	}()
	go io.WriteString(typed, "go\r")
	return cancel, result
}

func within(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for " + what)
	}
}

// Ending the session's context cancels the running task, and the program does
// not return until that task has (#319).
func TestEndingTheSessionWaitsForTheRunningTask(t *testing.T) {
	started := make(chan struct{})
	var finished atomic.Bool
	cancel, ended := startSession(t, func(ctx context.Context, _ string, _ func(string) bool, out, _ io.Writer) int {
		close(started)
		<-ctx.Done()
		// Output written while stopping must neither block nor be lost track of.
		for range 1000 {
			io.WriteString(out, "stopping\n")
		}
		time.Sleep(200 * time.Millisecond)
		finished.Store(true)
		return 0
	})
	within(t, started, "the task to start")
	cancel()
	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("RunModelWithWarmup: %v", err)
		}
		if !finished.Load() {
			t.Fatal("the program returned while its task was still running")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the program did not stop")
	}
}

// A confirmation waiting when the session ends is answered no.
func TestEndingTheSessionDeclinesAPendingConfirmation(t *testing.T) {
	asking := make(chan struct{})
	answer := make(chan bool, 1)
	cancel, ended := startSession(t, func(_ context.Context, _ string, confirm func(string) bool, _, _ io.Writer) int {
		close(asking)
		answer <- confirm("rm everything")
		return 0
	})
	within(t, asking, "the confirmation")
	cancel()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the program did not stop")
	}
	if <-answer {
		t.Fatal("a pending confirmation was answered yes")
	}
}

// feed hands the model the task's events until done holds.
func feed(t *testing.T, m Model, done func(Model) bool) Model {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for !done(m) {
		select {
		case msg := <-m.events:
			m = step(t, m, msg)
		case <-deadline:
			t.Fatal("timed out waiting for the task")
		}
	}
	return m
}

func asked(m Model) bool { return m.pendingConfirm != "" }

// A "y" pressed after Ctrl+C, while the cancelled task is still finishing,
// approves neither it nor the next task.
func TestAYesAfterCtrlCApprovesNothing(t *testing.T) {
	release := make(chan struct{})
	second := make(chan bool, 1)
	m := NewModel(func(ctx context.Context, task string, confirm func(string) bool, _, _ io.Writer) int {
		if task == "two" {
			second <- confirm("second question")
			return 0
		}
		confirm("first question")
		<-release
		return 1
	})
	m.input.SetValue("one")
	m = feed(t, step(t, m, enterKey()), asked)
	m = step(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if asked(m) {
		t.Fatal("the prompt is still showing after Ctrl+C")
	}
	m = step(t, m, typeKey('y'))
	if len(m.answers) != 0 {
		t.Fatal("a 'y' after Ctrl+C was delivered as an answer")
	}
	close(release)
	m = feed(t, m, func(m Model) bool { return !m.running })

	m.input.SetValue("two")
	m = feed(t, step(t, m, enterKey()), asked)
	select {
	case ok := <-second:
		t.Fatalf("the second question was answered (%v) with no key pressed", ok)
	case <-time.After(200 * time.Millisecond):
	}
	step(t, m, typeKey('n'))
	if <-second {
		t.Fatal("the second question was answered yes")
	}
}

// An answer a task never read is not read by the next one.
func TestAnUnreadAnswerDoesNotReachTheNextTask(t *testing.T) {
	answer := make(chan bool, 1)
	m := NewModel(func(_ context.Context, _ string, confirm func(string) bool, _, _ io.Writer) int {
		answer <- confirm("question")
		return 0
	})
	m.answers <- true
	m.input.SetValue("go")
	m = feed(t, step(t, m, enterKey()), asked)
	select {
	case ok := <-answer:
		t.Fatalf("the question was answered (%v) with no key pressed", ok)
	case <-time.After(200 * time.Millisecond):
	}
	step(t, m, typeKey('n'))
	if <-answer {
		t.Fatal("the question was answered yes")
	}
}

// A question that arrives after Ctrl+C is not shown.
func TestAConfirmationAfterCtrlCIsIgnored(t *testing.T) {
	m := NewModel(noopRunner)
	m.running, m.cancelTask = true, func() {}
	m = step(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = step(t, m, confirmRequestMsg("run it anyway?"))
	if asked(m) {
		t.Fatal("a cancelled task's question is showing")
	}
}
