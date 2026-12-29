#!/usr/bin/env python3
"""Drives a terminal program (the SynapseOS TUI) under a real pty, scripted and
non-interactive: sends a fixed sequence of keystrokes with waits between them,
records everything the program writes back, and exits on its own. This is
automated CLI testing, the same principle as the project's own tui_test.go
(driving a real input/output pair and inspecting what comes back), just at the
process boundary instead of the Go API — not a live, human-interactive session.

Usage: python3 drive_tui.py <cmd...> -- <keystroke>:<wait_seconds> ...
A keystroke of "CTRLC" sends ETX (0x03); "CTRLO" sends 0x0f. Output is written to stdout at the end:
a stripped plain-text version of every byte, the byte count, and the screen.

The plain section does not emulate a terminal's cursor-return/overwrite
behaviour (found 2026-09-26, see retrospective.md), so anything that redraws in
place rather than appending (a blinking cursor, a spinner tick) shows every
frame it ever drew concatenated, not just the current one. Read it for order:
the program ran, took the input, and produced the right text in the right
sequence.

The screen section is what a terminal of this size would be showing after the
last step: the same bytes replayed into a grid by Screen below, scrollback
first. It is the section to read for "is this line on screen once or twice"
(#209), which the plain section cannot say. Screen knows only the sequences
the TUI is seen to emit and stops on any other rather than guessing; it is the
Python twin of internal/tui/screen_test.go, and `drive_tui.py --selftest`
checks it. Whether rendering feels right is still m5-tui-mode.md's job, which
needs a human at a real terminal.
"""
import fcntl
import os
import pty
import re
import select
import struct
import subprocess
import sys
import termios
import time

ANSI = re.compile(rb"\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07]*\x07|\x1b[()][AB012]|\r")


def strip_ansi(b: bytes) -> str:
    return ANSI.sub(b"", b).decode("utf-8", "replace")


ROWS, COLS = 30, 100


class UnknownSequence(Exception):
    pass


class Screen:
    """What a terminal would be showing after the text written to it."""

    def __init__(self, rows, cols):
        self.h, self.w = rows, cols
        self.row = self.col = 0
        self.history = []
        self.rows = [self._blank() for _ in range(rows)]

    def _blank(self):
        return [" "] * self.w

    def text(self):
        """The scrollback followed by the screen, a line per row."""
        lines = self.history + ["".join(r).rstrip(" ") for r in self.rows]
        return "\n".join(lines).rstrip("\n")

    def _line_feed(self):
        if self.row < self.h - 1:
            self.row += 1
            return
        self.history.append("".join(self.rows[0]).rstrip(" "))
        self.rows = self.rows[1:] + [self._blank()]

    def _erase(self, start, end):
        for x in range(max(0, start), min(end, self.w)):
            self.rows[self.row][x] = " "

    def write(self, p):
        """Replays p. A sequence cut off at the end of p is dropped."""
        i = 0
        while i < len(p):
            c = p[i]
            if c == "\x1b":
                n = self._escape(p[i:])
                if n == 0:
                    return
                i += n
                continue
            i += 1
            if c == "\r":
                self.col = 0
            elif c == "\n":
                self._line_feed()
            elif c == "\t":
                self.col = min(self.w - 1, (self.col // 8 + 1) * 8)
            elif c == "\b":
                self.col = max(0, self.col - 1)
            elif c < " " or c == "\x7f":
                raise UnknownSequence(f"control byte {c!r}")
            else:
                if self.col >= self.w:
                    self.col = 0
                    self._line_feed()
                self.rows[self.row][self.col] = c
                self.col += 1

    def _escape(self, p):
        """Applies the sequence at the start of p and returns its length, or 0
        when p does not hold all of it."""
        if len(p) < 2:
            return 0
        kind = p[1]
        if kind in "=>":  # keypad modes
            return 2
        if kind == "M":  # reverse line feed
            if self.row > 0:
                self.row -= 1
            else:
                self.rows = [self._blank()] + self.rows[:-1]
            return 2
        if kind == "]":  # operating system command: window title, colours
            end = p.find("\x07")
            return end + 1
        if kind != "[":
            raise UnknownSequence(repr(p[:2]))
        end = 2
        while end < len(p) and not "\x40" <= p[end] <= "\x7e":
            end += 1
        if end == len(p):
            return 0
        seq, params, final = p[: end + 1], p[2:end], p[end]
        # Modes, styles and keyboard protocol settings draw nothing.
        if final in "mhluq" or params[:1] in ("?", "<", "=", ">") or "$" in params:
            return len(seq)
        try:
            nums = [int(f) if f else 0 for f in params.split(";")]
        except ValueError:
            raise UnknownSequence(repr(seq)) from None
        n = max(1, nums[0])
        if final == "A":
            self.row = max(0, self.row - n)
        elif final == "B":
            self.row = min(self.h - 1, self.row + n)
        elif final == "C":
            self.col = min(self.w - 1, self.col + n)
        elif final == "D":
            self.col = max(0, min(self.col, self.w - 1) - n)
        elif final == "G":
            self.col = min(self.w, n) - 1
        elif final == "d":
            self.row = min(self.h, n) - 1
        elif final == "H":
            self.row = min(self.h, n) - 1
            self.col = min(self.w, max(1, nums[1])) - 1 if len(nums) > 1 else 0
        elif final == "J" and nums[0] == 0:
            self._erase(self.col, self.w)
            for y in range(self.row + 1, self.h):
                self.rows[y] = self._blank()
        elif final == "J" and nums[0] == 2:
            self.rows = [self._blank() for _ in range(self.h)]
        elif final == "J" and nums[0] == 3:
            self.history = []
        elif final == "K" and nums[0] == 0:
            self._erase(self.col, self.w)
        elif final == "K" and nums[0] == 1:
            self._erase(0, self.col + 1)
        elif final == "K" and nums[0] == 2:
            self._erase(0, self.w)
        elif final == "X":
            self._erase(self.col, self.col + n)
        elif final == "L":
            for _ in range(min(n, self.h - self.row)):
                self.rows.insert(self.row, self._blank())
                self.rows.pop()
        elif final == "M":
            for _ in range(min(n, self.h - self.row)):
                del self.rows[self.row]
                self.rows.append(self._blank())
        else:
            raise UnknownSequence(repr(seq))
        return len(seq)


def selftest():
    cases = [
        ("overwrite in place", "one\r\ntwo\x1b[1A\rONE", "ONE\ntwo"),
        ("erase below", "a\r\nb\r\nc\x1b[2A\r\x1b[J", ""),
        ("scrolls into history", "1\r\n2\r\n3\r\n4", "1\n2\n3\n4"),
        ("clear keeps history", "1\r\n2\r\n3\r\n4\x1b[H\x1b[2J", "1"),
        ("a line feed keeps the column", "ab\ncd", "ab\n  cd"),
        ("a shorter frame drawn over a taller one", "> q\r\n  $ ls\r\n. run\x1b[2A\r\x1b[J> q\r\n. run", "> q\n. run"),
        ("the same, moved up a row too few", "> q\r\n  $ ls\r\n. run\x1b[1A\r\x1b[J> q\r\n. run", "> q\n> q\n. run"),
        ("a sequence cut off at the end", "ab\x1b[3", "ab"),
    ]
    failed = 0
    for name, written, want in cases:
        s = Screen(3, 10)
        s.write(written)
        if s.text() != want:
            failed += 1
            print(f"FAIL {name}: got {s.text()!r}, want {want!r}")
    try:
        Screen(3, 10).write("\x1b[5Z")
        failed += 1
        print("FAIL a sequence it does not know must stop it, not be skipped")
    except UnknownSequence:
        pass
    print(f"drive_tui selftest: {len(cases) + 1 - failed}/{len(cases) + 1} ok")
    return 1 if failed else 0


def main():
    if sys.argv[1:] == ["--selftest"]:
        return selftest()
    sep = sys.argv.index("--")
    cmd = sys.argv[1:sep]
    steps = sys.argv[sep + 1:]

    master, slave = pty.openpty()
    # A pty with no window size reported (0x0) makes many TUI frameworks stall or
    # refuse to render at all. Set a real size before the child starts.
    fcntl.ioctl(master, termios.TIOCSWINSZ, struct.pack("HHHH", ROWS, COLS, 0, 0))
    env = dict(os.environ)
    env.setdefault("TERM", "xterm-256color")
    proc = subprocess.Popen(
        cmd, stdin=slave, stdout=slave, stderr=slave,
        preexec_fn=os.setsid, close_fds=True, env=env,
    )
    os.close(slave)

    buf = bytearray()

    def drain(timeout):
        end = time.time() + timeout
        while time.time() < end:
            r, _, _ = select.select([master], [], [], max(0, end - time.time()))
            if not r:
                continue
            try:
                chunk = os.read(master, 65536)
            except OSError:
                return
            if not chunk:
                return
            buf.extend(chunk)

    drain(1.0)  # initial paint
    for step in steps:
        key, _, wait = step.partition(":")
        wait = float(wait) if wait else 1.0
        # Raw terminal mode: Enter arrives as CR (\r), not LF. A literal "\n" in a
        # step means "press Enter".
        data = {"CTRLC": b"\x03", "CTRLO": b"\x0f"}.get(key) or (key.encode().replace(b"\\n", b"\r").replace(b"\\r", b"\r"))
        try:
            os.write(master, data)
        except OSError:
            break
        drain(wait)

    shown = len(buf)  # what was on screen before the program was told to stop
    if proc.poll() is None:
        proc.terminate()
        time.sleep(0.5)
        if proc.poll() is None:
            proc.kill()
    drain(0.5)
    os.close(master)

    if len(sys.argv) > 1 and os.environ.get("DUMP_RAW"):
        with open(os.environ["DUMP_RAW"], "wb") as f:
            f.write(bytes(buf))
    sys.stderr.write(f"--- exit code: {proc.poll()} ---\n")
    sys.stdout.write("=== PLAIN (ANSI-stripped) ===\n")
    sys.stdout.write(strip_ansi(bytes(buf)))
    sys.stdout.write("\n=== RAW BYTE COUNT ===\n")
    sys.stdout.write(f"{len(buf)} bytes captured\n")
    sys.stdout.write(f"=== SCREEN (after the last step: scrollback, then {ROWS}x{COLS}) ===\n")
    screen = Screen(ROWS, COLS)
    try:
        screen.write(bytes(buf[:shown]).decode("utf-8", "replace"))
    except UnknownSequence as e:
        sys.stdout.write(f"stopped at a sequence Screen does not know: {e}\n")
        return 2
    sys.stdout.write(screen.text() + "\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
