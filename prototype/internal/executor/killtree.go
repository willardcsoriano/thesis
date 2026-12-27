package executor

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// treeScanLimit bounds how long killTree keeps looking for more of the tree.
// A process that cannot be stopped (one that runs as root, from sudo) goes on
// forking while the scan is under way, so an unbounded scan never ends (#362).
// It is a variable so that a test can shorten it.
var treeScanLimit = time.Second

// The two things killTree does to the system, replaceable by a test that
// cannot make a real process that refuses to be stopped.
var (
	procParents = parents
	sendSignal  = syscall.Kill
)

// killTree kills the process pid and everything descended from it. Killing
// bash alone would leave a subshell, a pipeline stage or a nested shell
// running the rest of its script after synapse has stopped (#319).
//
// The command stays in synapse's process group on purpose: in a group of its
// own, a command that prompts on the terminal (sudo, ssh) would be stopped by
// the terminal and hang. So the tree is read from /proc instead, each process
// stopped before its children are listed so that none can start more.
//
// A process that has already detached from the tree (a daemon, or a
// background job whose parent exited) is not found.
func killTree(pid int) error {
	if err := sendSignal(pid, syscall.SIGSTOP); err != nil {
		return os.ErrProcessDone
	}
	tree := []int{pid}
	seen := map[int]bool{pid: true}
	// Past the limit what has been found is killed anyway. A process that
	// went on forking until then is not stopped, and what it started since
	// the last scan is missed; that is a process synapse could not signal in
	// the first place, so this is the most that can be done for it.
	end := time.Now().Add(treeScanLimit)
	for found := true; found && time.Now().Before(end); {
		found = false
		for child, parent := range procParents() {
			if seen[parent] && !seen[child] {
				sendSignal(child, syscall.SIGSTOP)
				seen[child], found = true, true
				tree = append(tree, child)
			}
		}
	}
	for _, p := range tree {
		sendSignal(p, syscall.SIGKILL)
	}
	return nil
}

// parents maps each process to its parent, as /proc lists them now.
func parents() map[int]int {
	m := map[int]int{}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return m
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue // it exited since the listing
		}
		// "pid (name) state ppid ...": the name may itself hold ") ".
		_, rest, ok := cutLast(string(stat), ") ")
		if f := strings.Fields(rest); ok && len(f) > 1 {
			if ppid, err := strconv.Atoi(f[1]); err == nil {
				m[pid] = ppid
			}
		}
	}
	return m
}

func cutLast(s, sep string) (before, after string, found bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}
