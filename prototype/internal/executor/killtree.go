package executor

import (
	"os"
	"strconv"
	"strings"
	"syscall"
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
	err := syscall.Kill(pid, syscall.SIGSTOP)
	if err != nil {
		return os.ErrProcessDone
	}
	tree := []int{pid}
	seen := map[int]bool{pid: true}
	for found := true; found; {
		found = false
		for child, parent := range parents() {
			if seen[parent] && !seen[child] {
				syscall.Kill(child, syscall.SIGSTOP)
				seen[child], found = true, true
				tree = append(tree, child)
			}
		}
	}
	for _, p := range tree {
		syscall.Kill(p, syscall.SIGKILL)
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
