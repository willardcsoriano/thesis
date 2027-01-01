package codex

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
// there holds one of the values.
func assertNoWorkdir(t *testing.T, tmp string, values []string) {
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
			for _, v := range values {
				if bytes.Contains(b, []byte(v)) {
					t.Errorf("the sign-in is left in %s", p)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The auth.json a task was given is gone when the task ends, however it ends.
// A driver that is killed outright is the exception (NOTES.md).
func TestTheSignInCopyIsGoneAfterTheTask(t *testing.T) {
	const copied = "\"$CODEX_HOME/" + authFile + "\""
	// Every script proves the copy was there.
	const begun = fakeStart + "[ -s " + copied + " ] && echo copy-present >&2\n"
	for name, c := range map[string]struct {
		script             string
		timeout, interrupt time.Duration
	}{
		"the turn finishes":      {script: fakeEnd},
		"the tool fails":         {script: "exit 3\n"},
		"the tool is killed":     {script: "kill -9 $$\n"},
		"the turn times out":     {script: "sleep 30\n", timeout: 3 * time.Second},
		"the run is interrupted": {script: "sleep 30\n", interrupt: 2 * time.Second},
		"the agent copies it about and locks the folders": {script: "cp " + copied + " \"$HOME/took\"\n" +
			"mkdir \"$CODEX_HOME/deep\" && cp " + copied + " \"$CODEX_HOME/deep/took\"\n" +
			"ln " + copied + " \"$CODEX_HOME/deep/link\"\n" +
			"chmod 000 \"$CODEX_HOME/deep\" \"$HOME\"\n" + fakeEnd},
	} {
		t.Run(name, func(t *testing.T) {
			r := testRunner(t, realSandbox(t, begun+c.script))
			signIn := testSignIn(t)
			r.Auth, r.Provider = Auth{SignIn: signIn}, Provider{Model: "fake-model"}
			withStrace(t, &r)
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
			assertNoWorkdir(t, tmp, r.Auth.Secrets())
			assertNoSecret(t, r.Out, r.Auth.Secrets()...)
		})
	}
}
