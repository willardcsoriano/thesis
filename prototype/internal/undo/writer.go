package undo

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// WriterID names a running process so that a later one given the same PID is
// not taken for it: the PID and the time it started. It is empty when there is
// no such process.
func WriterID(pid int) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return ""
	}
	// The name, in parentheses, may hold spaces; the state and the rest follow
	// the last ")", with the start time twentieth among them.
	fields := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
	if len(fields) < 20 || fields[0] == "Z" || fields[0] == "X" {
		return ""
	}
	return strconv.Itoa(pid) + ":" + fields[19]
}

// Running reports whether the command of a pending entry may still be running:
// the synapse that wrote it is alive and is not this one, which records a step
// as finished before it takes the next request.
func (e Entry) Running() bool {
	if !e.Pending {
		return false
	}
	head, _, ok := strings.Cut(e.Writer, ":")
	pid, err := strconv.Atoi(head)
	return ok && err == nil && pid != os.Getpid() && WriterID(pid) == e.Writer
}
