package agy

import (
	"fmt"
	"os"
	"path/filepath"

	"synapseos/internal/probe/claudecode"
)

// A command the agent runs is a child of the CLI, as the same user, so a
// sign-in copy left on disk is one `cat` away for the whole turn. The CLI
// reads it once, as it starts, before any request and any command (version
// 1.4.0; TestRealCLISignInHandedOver). HandOver uses that: the copy is never
// a file, only a named pipe that is gone once it has been read.
//
// This holds only while the CLI reads the file once per process: one that
// opened it again would find no file there.
//
// The pipe goes to the first process that opens it, so nothing an earlier
// turn left behind may start before the CLI's read. In the same version an
// MCP server named in the CLI's config folder does (NOTES.md): HandOver
// removes that folder.

// configDir is the CLI's config folder, under its folder in the state folder.
const configDir = "config"

// HandOver puts, where PrepareHome writes the sign-in copy, a named pipe that
// gives s's copy to the first process to open it and is then removed. It is
// for one invocation of the CLI: call it before each, and call done after,
// with the sandbox gone. done removes a pipe nobody opened and reports
// whether the copy was read.
//
// The state folder is the agent's to change after a turn, so the driver, which
// writes here on the host, follows no link on the way.
func HandOver(w claudecode.Workdir, s *SignIn) (done func() (bool, error), err error) {
	cli, err := realDir(w.State(), filepath.Base(geminiDir))
	if err != nil {
		return nil, err
	}
	// RemoveAll takes a link itself, never what it points to.
	if err := os.RemoveAll(filepath.Join(cli, configDir)); err != nil {
		return nil, fmt.Errorf("removing the CLI's config folder: %w", err)
	}
	dir, err := realDir(cli, filepath.Dir(tokenFile))
	if err != nil {
		return nil, err
	}
	return claudecode.PipeOnce(filepath.Join(dir, filepath.Base(tokenFile)), s.copy)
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
