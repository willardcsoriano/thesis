package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"synapseos/internal/loopevent"
)

// openPty opens a pseudo-terminal of the given size. The renderer takes a
// different path when its input is not a terminal, so a pipe would test a
// program nobody runs.
func openPty(t *testing.T, w, h int) (master, slave *os.File) {
	t.Helper()
	ioctl := func(f *os.File, req uintptr, arg unsafe.Pointer) {
		t.Helper()
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, uintptr(arg)); errno != 0 {
			t.Fatalf("ioctl %#x on %s: %v", req, f.Name(), errno)
		}
	}
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	var unlock int32
	ioctl(master, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock))
	var n uint32
	ioctl(master, syscall.TIOCGPTN, unsafe.Pointer(&n))
	slave, err = os.OpenFile("/dev/pts/"+strconv.Itoa(int(n)), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	size := struct{ row, col, x, y uint16 }{row: uint16(h), col: uint16(w)}
	ioctl(slave, syscall.TIOCSWINSZ, unsafe.Pointer(&size))
	return master, slave
}

// Neat mode shows the current turn once. An older renderer left a second copy
// of the echo on the first task after the toggle, and the previous turn's echo
// on the next one (#209), with the model's own state correct throughout.
//
// The fault was in a frame that is one line shorter than the frame before it:
// a command adds its "$ ..." line under the spinner and its result takes the
// line away. Drawn straight after the taller frame, with no spinner frame in
// between, the shorter one moved up a row too few and left the echo above the
// live region. So here a result follows its command by two screen frames, and
// the commands start a third of a spinner frame apart, so that whatever the
// phase at least one result arrives before the spinner next moves.
func TestNeatModeShowsEachEchoOnce(t *testing.T) {
	const untilResult = 35 * time.Millisecond
	spin := spinner.MiniDot.FPS
	run := func(_ context.Context, task string, _ func(string) bool, out, _ io.Writer) int {
		sink := out.(loopevent.Emitter)
		for i, cmd := range []string{"ls", "pwd", "date"} {
			time.Sleep(spin + spin/3 - untilResult)
			sink.Emit(loopevent.Event{Kind: loopevent.Command, Step: i + 1, Command: cmd})
			time.Sleep(untilResult)
			sink.Emit(loopevent.Event{Kind: loopevent.Result, Stdout: "out of " + cmd + "\n"})
		}
		time.Sleep(spin)
		sink.Emit(loopevent.Event{Kind: loopevent.Answer, Text: "Answered: " + task})
		return 0
	}
	const first, second = "list the files here", "show them again"

	for _, size := range [][2]int{{100, 30}, {100, 12}, {72, 20}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			master, slave := openPty(t, size[0], size[1])
			out := &syncBuf{}
			read := make(chan struct{})
			go func() { defer close(read); io.Copy(out, master) }()
			// A terminal a person is using already has lines on it, so the
			// program starts at the bottom of the screen.
			if _, err := io.WriteString(slave, strings.Repeat("earlier shell output\n", size[1])); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			p := tea.NewProgram(NewModel(run),
				tea.WithContext(ctx), tea.WithInput(slave), tea.WithOutput(slave),
				tea.WithEnvironment([]string{"TERM=xterm-256color"}), tea.WithoutSignalHandler())
			done := make(chan error, 1)
			go func() { _, err := p.Run(); done <- err }()
			defer func() { p.Kill(); <-done; slave.Close(); <-read; master.Close() }()

			// settled waits until want is on the screen, the task is over and
			// nothing more has been written for a while, then returns the screen.
			// It is read while the program runs: quitting erases the live region.
			s, seen, pending := newScreen(size[0], size[1]), 0, ""
			settled := func(want string) string {
				t.Helper()
				deadline, quiet := time.Now().Add(8*time.Second), time.Now()
				for time.Now().Before(deadline) {
					if all := out.String(); len(all) > seen {
						rest, err := s.write(pending + all[seen:])
						if err != nil {
							t.Fatal(err)
						}
						pending, seen, quiet = rest, len(all), time.Now()
					}
					now := s.text()
					if strings.Contains(now, want) && !strings.Contains(now, "working") && time.Since(quiet) > 250*time.Millisecond {
						return now
					}
					time.Sleep(10 * time.Millisecond)
				}
				t.Fatalf("never settled on %q. Screen:\n%s", want, s.text())
				return ""
			}
			send := func(keys string) {
				t.Helper()
				if _, err := io.WriteString(master, keys); err != nil {
					t.Fatal(err)
				}
			}

			settled("SynapseOS")
			send("neat\r")
			settled("Neat mode on")

			send(first + "\r")
			got := settled("Answered: " + first)
			if n := strings.Count(got, "> "+first); n != 1 {
				t.Errorf("after the first task its echo is shown %d times, want once:\n%s", n, got)
			}

			send(second + "\r")
			got = settled("Answered: " + second)
			if n := strings.Count(got, "> "+second); n != 1 {
				t.Errorf("after the second task its echo is shown %d times, want once:\n%s", n, got)
			}
			if strings.Contains(got, first) {
				t.Errorf("the previous turn is still shown after the next one:\n%s", got)
			}
		})
	}
}
