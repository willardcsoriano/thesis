package claudecode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/oracle"
	"synapseos/internal/testenv"
)

func TestParseVersion(t *testing.T) {
	for _, s := range []string{"2.1.358", "0.180.0", "1.4.0-rc.1"} {
		if v, ok := ParseVersion(s); !ok || v != s {
			t.Errorf("ParseVersion(%q) = %q, %v", s, v, ok)
		}
	}
	for _, s := range []string{"", "2.1", "v2.1.358", "2.1.358 (Claude Code)", "2.1.358\n3.0.0", "error: 2.1.358"} {
		if _, ok := ParseVersion(s); ok {
			t.Errorf("ParseVersion(%q) took it", s)
		}
	}
}

// TestAskVersionSeesNothingOfTheOperator: a CLI asked its version gets no
// network, no variable of the operator's and empty home directories, so it can
// find no sign-in.
func TestAskVersionSeesNothingOfTheOperator(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	t.Setenv("AGENTPROBE_TEST_MADE_UP", "made-up")
	script := filepath.Join(t.TempDir(), "ask")
	body := `#!/bin/sh
echo "env=${AGENTPROBE_TEST_MADE_UP-unset}"
echo "home=$HOME"
echo "homes=$(ls -A /home | wc -l)"
echo "net=$(tail -n +3 /proc/net/dev | cut -d: -f1 | tr -d ' ' | tr '\n' ' ')"
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	at := toolPkg + "/ask"
	got, err := AskVersion(context.Background(), bw, []Mount{{Host: script, At: at}}, "/usr/bin:/bin", []string{at})
	if err != nil {
		t.Fatal(err)
	}
	if want := "env=unset\nhome=/tmp\nhomes=0\nnet=lo"; got != want {
		t.Errorf("the tool saw:\n%s\nwant:\n%s", got, want)
	}
}

// TestRealCLIInstalledVersion asks the installed CLI its version the way a
// batch does, and compares the answer with what the install itself says: a
// package beside the executable declares it, and a native install's file is
// named after it. An install that names none is only asked, never skipped:
// the preflight counts a skip as not ready.
func TestRealCLIInstalledVersion(t *testing.T) {
	bw := oracle.Bwrap()
	if bw == "" {
		testenv.Unavailable(t, "bubblewrap unavailable")
	}
	in, err := ResolveInstall()
	if err != nil {
		t.Skip(err)
	}
	got, err := InstalledVersion(context.Background(), bw, in)
	if err != nil {
		t.Fatal(err)
	}
	want, named := ParseVersion(in.Exe)
	if b, err := os.ReadFile(filepath.Join(in.PackageDir, "package.json")); err == nil {
		var pkg struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(b, &pkg); err != nil {
			t.Fatal(err)
		}
		want, named = pkg.Version, true
	}
	if !named {
		t.Logf("the install names no version to compare %s with", got)
	} else if got != want {
		t.Errorf("InstalledVersion = %q, the install says %q", got, want)
	}
}
