package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/ollama"
)

// A redirect on the end of a command must not stop the file the command
// overwrites or removes from being captured (list path).
func TestApprovedCommandWithARedirectIsUndone(t *testing.T) {
	for _, c := range []struct{ line, file, was string }{
		{"cp a b 2>/dev/null", "b", "b"},
		{"sed -i s/a/z/ a 2>/dev/null", "a", "a"},
		{"rm a 2>/dev/null", "a", "a"},
		{"xargs -I{} rm {} <<< a", "a", "a"},
		{"bash -o pipefail -c 'date > a'", "a", "a"},
		{"bash <<< 'date > a'", "a", "a"},
		{`eval date \> a`, "a", "a"},
		{"flock l -c 'date > a'", "a", "a"},
		{"sed -i s/a/z/ b > a", "a", "a"},
	} {
		t.Run(c.line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := t.TempDir()
			for _, name := range []string{"a", "b"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(dir)

			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{c.line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			asked := false
			yes := func(string) bool { asked = true; return true }
			if code := runLoop(context.Background(), ollama.New(server.URL), "m", "task", yes, &out, &errOut, journal); code != 0 {
				t.Fatalf("exit %d; stderr:\n%s", code, errOut.String())
			}
			if got, err := os.ReadFile(c.file); !asked || (err == nil && string(got) == c.was) {
				t.Fatalf("asked=%v; %s is %q, so the command did not run", asked, c.file, got)
			}
			if code := runUndo(yes, true, &out, &errOut, journal, nil, ""); code != 0 {
				t.Fatalf("undo exit %d; stderr:\n%s", code, errOut.String())
			}
			if got, err := os.ReadFile(c.file); err != nil || string(got) != c.was {
				t.Errorf("after undo %s = %q (%v), want %q; stderr:\n%s", c.file, got, err, c.was, errOut.String())
			}
		})
	}
}

// Every file a line's redirects truncate is saved (list path).
func TestEveryRedirectedFileIsUndone(t *testing.T) {
	// warns: a line that is not a plain shape the off mode is known to save
	// asks with the warning (#612), though the files are still saved.
	for _, c := range []struct {
		line  string
		warns bool
	}{
		{`bash -c "date > a; echo $HOME"`, true},
		{`bash -c "date > a; date > b; echo $HOME"`, true},
		{"trap 'date > a' EXIT", true},
		{"trap -- 'date > a' EXIT", true},
		{"date > a; date > b", false},
		{"date > a 2>b", false},
		{"date | tee a > b", false},
		{"date > ~/a", true},
	} {
		line := c.line
		t.Run(line, func(t *testing.T) {
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			for _, name := range []string{"a", "b"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(dir)

			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			yes := func(string) bool { return true }
			if code := runLoop(context.Background(), ollama.New(server.URL), "m", "task", yes, &out, &errOut, journal); code != 0 {
				t.Fatalf("exit %d; stderr:\n%s", code, errOut.String())
			}
			changed := 0
			for _, name := range []string{"a", "b"} {
				if got, err := os.ReadFile(name); err == nil && string(got) != name {
					changed++
				}
			}
			if warned := strings.Contains(errOut.String(), "undo will NOT"); changed == 0 || warned != c.warns {
				t.Fatalf("changed=%d; stderr:\n%s", changed, errOut.String())
			}
			if code := runUndo(yes, true, &out, &errOut, journal, nil, ""); code != 0 {
				t.Fatalf("undo exit %d; stderr:\n%s", code, errOut.String())
			}
			for _, name := range []string{"a", "b"} {
				if got, err := os.ReadFile(name); err != nil || string(got) != name {
					t.Errorf("after undo %s = %q (%v); stderr:\n%s", name, got, err, errOut.String())
				}
			}
		})
	}
}

// Where the redirect's file cannot be told from the line, the prompt says so.
func TestUnknownRedirectTargetIsNotPromised(t *testing.T) {
	for _, line := range []string{
		"f=a; date > $f",
		`bash -c "date > $PWD/a"`,
		`bash -c "echo \$x; date > a $PWD"`,
		"cd . && date > a",
	} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			t.Setenv("HOME", t.TempDir())
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "a"), []byte("a"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Chdir(dir)

			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			no := func(string) bool { return false }
			runLoop(context.Background(), ollama.New(server.URL), "m", "task", no, &out, &errOut, filepath.Join(t.TempDir(), "undo.log"))
			if !strings.Contains(errOut.String(), "undo will NOT") {
				t.Errorf("the prompt does not say undo cannot restore it:\n%s", errOut.String())
			}
		})
	}
}

// A line that writes under another folder or HOME leaves the same names here
// alone, so undo must not put an old copy over an edit made after the run.
func TestUndoKeepsLaterEditsToFilesTheLineNeverWrote(t *testing.T) {
	for _, line := range []string{
		"cd sub && date > a && date > b",
		"builtin cd sub; date > a",
		"env -C sub bash -c 'date > a'",
		"HOME=$PWD/sub; date > ~/a",
	} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("SYNAPSE_ANALYSIS", "off")
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Chdir(dir)
			if err := os.Mkdir("sub", 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile("a", []byte("a"), 0o600); err != nil {
				t.Fatal(err)
			}

			journal := filepath.Join(t.TempDir(), "undo.log")
			server := scriptedOllamaServer(t, []string{line, "DONE"})
			defer server.Close()
			var out, errOut bytes.Buffer
			yes := func(string) bool { return true }
			runLoop(context.Background(), ollama.New(server.URL), "m", "task", yes, &out, &errOut, journal)
			if _, err := os.Stat("sub/a"); err != nil || !strings.Contains(errOut.String(), "undo will NOT") {
				t.Fatalf("sub/a: %v; stderr:\n%s", err, errOut.String())
			}
			if err := os.WriteFile("a", []byte("edited"), 0o600); err != nil {
				t.Fatal(err)
			}
			runUndo(yes, true, &out, &errOut, journal, nil, "")
			if got, err := os.ReadFile("a"); err != nil || string(got) != "edited" {
				t.Errorf("after undo a = %q (%v); stderr:\n%s", got, err, errOut.String())
			}
		})
	}
}
