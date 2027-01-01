package agy

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"synapseos/internal/probe"
	"synapseos/internal/probe/claudecode"
)

// assertNoWorkdir fails if a task's folder is left under tmp, or any file
// there holds the value.
func assertNoWorkdir(t *testing.T, tmp, value string) {
	t.Helper()
	err := filepath.WalkDir(tmp, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && strings.HasPrefix(d.Name(), "agentprobe-"):
			t.Errorf("a task's folder is left behind: %s", p)
		case d.Type().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if bytes.Contains(b, []byte(value)) {
				t.Errorf("the token is left in %s", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The copy a task was given is gone when the task ends, however it ends. A
// driver that is killed outright is the exception (NOTES.md).
func TestTheSignInCopyIsGoneAfterTheTask(t *testing.T) {
	const copied = claudecode.SandboxState + "/gemini/" + tokenFile
	// Every script is the tool: it reads the copy itself, once, as the CLI
	// does, and that it got it shows in what it prints.
	const begun = "#!/bin/sh\nk=; IFS= read -r k < " + copied + "\n[ -n \"$k\" ] && echo copy-present >&2\n" +
		`echo '{"event":"init","conversation_id":"c"}'` + "\n"
	const done = `echo '{"event":"result","result":{"status":"SUCCESS"}}'` + "\n"
	for name, c := range map[string]struct {
		script             string
		timeout, interrupt time.Duration
	}{
		"the tool exits well":    {script: done},
		"the tool fails":         {script: "exit 3\n"},
		"the tool is killed":     {script: "kill -9 $$\n"},
		"the turn times out":     {script: "sleep 30\n", timeout: 3 * time.Second},
		"the run is interrupted": {script: "sleep 30\n", interrupt: 2 * time.Second},
		// What the tool itself, or a command that got it from the tool, could
		// write.
		"what was read is written about and the folders locked": {script: "echo \"$k\" > " + SandboxHome + "/took\n" +
			"mkdir " + claudecode.SandboxState + "/deep && echo \"$k\" > " + claudecode.SandboxState + "/deep/took\n" +
			"ln " + claudecode.SandboxState + "/deep/took " + claudecode.SandboxState + "/deep/link\n" +
			"chmod 000 " + claudecode.SandboxState + "/deep " + SandboxHome + "\n" + done},
	} {
		t.Run(name, func(t *testing.T) {
			r := testRunner(t, tracedSandbox(t, begun+c.script))
			r.Auth, r.Provider = Auth{SignIn: testSignIn(t)}, Provider{Model: "fake-model"}
			if c.timeout > 0 {
				r.TurnTimeout = c.timeout
			}
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			w, err := claudecode.NewWorkdir()
			if err != nil || filepath.Dir(w.Root) != tmp {
				t.Fatalf("a task's folder is not made under TMPDIR, so this test would see nothing: %q %v", w.Root, err)
			}
			if err := w.Remove(); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if c.interrupt > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, c.interrupt)
				defer cancel()
			}
			// What the task reports is other tests' business.
			_, err = r.RunTask(ctx, oneTurnTask, probe.TierTechnical)
			t.Log(err)
			var printed []byte
			files, _ := filepath.Glob(filepath.Join(r.Out, "raw", "*"))
			for _, p := range files {
				b, _ := os.ReadFile(p)
				printed = append(printed, b...)
			}
			if !bytes.Contains(printed, []byte("copy-present")) {
				t.Fatalf("the tool was not given the copy: %v %s", err, printed)
			}
			assertNoWorkdir(t, tmp, fakeAccess)
			assertNoSecret(t, r.Out, fakeAccess)
		})
	}
}
