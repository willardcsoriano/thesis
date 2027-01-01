package agy

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"synapseos/internal/probe/claudecode"
)

// A command the agent runs is a child of the CLI, as the same user, so a
// sign-in copy left on disk is one `cat` away for the whole turn. The CLI
// reads it once, as it starts, before any request and any command (version
// 1.6.7; TestRealCLISignInHandedOver). HandOver uses that: the copy is never
// a file, only a named pipe that is gone once it has been read.
//
// This holds only while the CLI reads the file once per process: one that
// opened it again would find no file there.
//
// The pipe goes to the first process that opens it, so nothing an earlier
// turn left behind may start before the CLI's read. In the same version an
// MCP server named in the CLI's config folder does (NOTES.md): HandOver
// removes that folder with the rest.

// The agent owns the whole state folder between turns, and the CLI reads more
// of it as it starts than the driver can list: settings it keeps unknown keys
// of, a program it writes there, skills and caches. So a follow-up is left
// the conversation it resumes and nothing else of what the CLI or a command
// wrote.
const (
	cliDir    = "antigravity-cli" // under the --gemini_dir folder
	configDir = "config"          // beside it; an MCP server named there starts before the CLI's read
)

// keptState is what of cliDir a follow-up resumes its conversation from
// (TestRealCLISignInHandedOver, 1.6.7).
var keptState = []string{"brain", "conversations"}

// HandOver puts, where PrepareHome writes the sign-in copy, a named pipe that
// gives s's copy to the first process to open it and is then removed. It is
// for one invocation of the CLI: call it before each, and call done after,
// with the sandbox gone. done removes a pipe nobody opened and reports
// whether the copy was read. It first removes what the turn before left in
// the CLI's folder, keeping only the conversation.
//
// The state folder is the agent's to change after a turn, so the driver, which
// writes here on the host, follows no link on the way.
func HandOver(w claudecode.Workdir, s *SignIn) (done func() (bool, error), err error) {
	gemini, err := realDir(w.State(), filepath.Base(geminiDir))
	if err != nil {
		return nil, err
	}
	if err := keepOnly(gemini, cliDir); err != nil {
		return nil, err
	}
	dir, err := realDir(gemini, cliDir)
	if err != nil {
		return nil, err
	}
	if err := keepOnly(dir, keptState...); err != nil {
		return nil, err
	}
	return claudecode.PipeOnce(filepath.Join(dir, filepath.Base(tokenFile)), s.copy)
}

// keepOnly removes every entry of dir but the folders named. A link or a file
// under one of those names goes too: it is not what the CLI left.
func keepOnly(dir string, names ...string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("sign-in folder: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() && slices.Contains(names, e.Name()) {
			continue
		}
		// RemoveAll takes a link itself, never what it points to.
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return fmt.Errorf("clearing the CLI's folder: %w", err)
		}
	}
	return nil
}

// realDir is the folder name in parent, refused when it is anything else.
func realDir(parent, name string) (string, error) {
	dir := filepath.Join(parent, name)
	info, err := os.Lstat(dir)
	if err != nil {
		return "", fmt.Errorf("sign-in folder: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder: a command replaced it", name)
	}
	return dir, nil
}
