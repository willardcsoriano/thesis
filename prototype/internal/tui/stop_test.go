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
