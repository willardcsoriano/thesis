package executor

import (
	"os"

	"golang.org/x/sys/unix"
)

// terminalState is the settings of the controlling terminal as they were
// before a command ran. A command that turns echo off (`read -s`, `stty
// -echo`) restores it itself when it ends, but not when it is killed, so a
// command synapse stopped could leave the person's terminal typing nothing
// back (#362).
type terminalState struct {
	tty   *os.File
	saved *unix.Termios
}

// saveTerminal reads the controlling terminal's settings. With none (a run
// from a service, a pipe or a test) it returns a state that does nothing.
func saveTerminal() terminalState {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return terminalState{}
	}
	t, err := unix.IoctlGetTermios(int(tty.Fd()), unix.TCGETS)
	if err != nil {
		tty.Close()
		return terminalState{}
	}
	return terminalState{tty: tty, saved: t}
}

// restore puts the saved settings back if the command changed them, and
// closes the terminal.
func (s terminalState) restore() {
	if s.tty == nil {
		return
	}
	defer s.tty.Close()
	// Only the terminal's foreground group may change its settings. From a
	// background group the kernel sends SIGTTOU, which stops this process, and
	// the settings then belong to whoever is in the foreground, not to us.
	if fg, err := unix.IoctlGetInt(int(s.tty.Fd()), unix.TIOCGPGRP); err != nil || fg != unix.Getpgrp() {
		return
	}
	if now, err := unix.IoctlGetTermios(int(s.tty.Fd()), unix.TCGETS); err == nil && *now != *s.saved {
		unix.IoctlSetTermios(int(s.tty.Fd()), unix.TCSETS, s.saved)
	}
}
