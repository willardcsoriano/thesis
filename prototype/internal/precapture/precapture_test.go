package precapture

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"synapseos/internal/executor"
	"synapseos/internal/treesnap"
	"synapseos/internal/undo"
)

func TestCovered(t *testing.T) {
	wd := t.TempDir()
	if err := os.Mkdir(filepath.Join(wd, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for cmd, want := range map[string]bool{
		"git clean -f":                          true,
		"git clean -n":                          true,
		"git clean -f -e '*.log'":               true,
		"cd sub && git clean -fd -- .":          true,
		"rm *.tmp; git clean -fX":               true,
		"rm a; frobnicate":                      true, // no git clean: not this package's question
		"git clean -f $DIR":                     false,
		"git clean -f \"$(cat list)\"":          false,
		"git clean -f ~/x":                      false,
		"git clean -f {a,b}":                    false,
		"git clean -f a\\ b":                    false,
		"git clean -fi":                         false,
		"git clean -f --no-dry-run":             false,
		"git -C sub clean -f":                   false,
		"git -c a.b=c --no-pager clean -f":      false,
		"git -C sub status":                     true,
		"X=1 git clean -f":                      false,
		"cd nowhere; git clean -f":              false,
		"cd - && git clean -f":                  false,
		"(cd sub) && git clean -f":              false,
		"git clean -f | cat":                    false,
		"git clean -f > log":                    false,
		"git clean -f || rm a":                  false,
		"for d in sub; do git clean -f; done":   false,
		"git clean -f; rm ../outside":           false,
		"git clean -f; if x; then rm a; fi":     false,
		"git clean -f 'unclosed":                false,
		"rm .git/index && git clean -f":         false,
		"git clean -f && echo done > ../leaked": false,
		"git clean -fd -e keep\rzz":             false, // bash keeps the CR in one pattern (#485)
		"git clean -fd -e a=~":                  false, // bash expands the tilde after = (#485)
		"git clean -fd -e keep:~":               false,
		"git clean -fd -e 'a'":                  true,
	} {
		if got := Covered(cmd, wd); got != want {
			t.Errorf("Covered(%q) = %v, want %v", cmd, got, want)
		}
	}
}

// The executor starts bash in the folder under the name it was given, and bash
// takes "cd .." from that name: not the folder a dry run here would look in.
func TestCoveredFromASymlinkedFolder(t *testing.T) {
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "real", "work", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(filepath.Join(base, "real", "work"), link); err != nil {
		t.Fatal(err)
	}
	for cmd, want := range map[string]bool{
		"git clean -f":            true,
		"cd sub && git clean -fd": true,
		"cd ..; git clean -fd":    false,
	} {
		if got := Covered(cmd, link); got != want {
			t.Errorf("Covered(%q) from a symlink = %v, want %v", cmd, got, want)
		}
	}
}

// Whatever the line, the only thing handed to the runner is a dry run.
func TestBackupRunsOnlyDryRuns(t *testing.T) {
	wd := t.TempDir()
	for _, cmd := range []string{
		"touch x; git clean -f; touch y",
		"git clean -f $(touch x)",
		"git clean -f --no-dry-run",
		"git clean -f -- `touch x`",
		"if true; then git clean -f -e \"$(touch x)\"; fi",
		"git clean -f <(touch x)",
		"git clean -f; git clean -f -- --no-dry-run",
	} {
		Backup(context.Background(), cmd, wd, io.Discard, func(_ context.Context, _, line string) executor.Result {
			if !strings.Contains(line, " clean -n ") || strings.ContainsAny(line, "$`<();|&\n") ||
				slices.Contains(strings.Fields(strings.SplitN(line, " -- ", 2)[0]), "--no-dry-run") {
				t.Errorf("%q ran %q", cmd, line)
			}
			return executor.Result{}
		})
	}
}

// Names git quotes in its dry run are still saved and put back.
func TestBackupKeepsUnusualNames(t *testing.T) {
	// The trash is under HOME; restoring from it needs the same filesystem.
	t.Setenv("HOME", t.TempDir())
	wd := t.TempDir()
	run := func(ctx context.Context, dir, line string) executor.Result {
		return executor.RunIn(ctx, dir, line)
	}
	if res := run(context.Background(), wd, "git init -q"); res.ExitCode != 0 {
		t.Fatal(res.Stderr)
	}
	for _, name := range []string{
		`q"uote`, "new\nline", "tab\there", "ünï", `back\slash`, "-n", "--no-dry-run", "trailing ",
		`d"ir/f`, "plain dir/sub/f", "Would remove x",
	} {
		p := filepath.Join(wd, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before, err := treesnap.Take(wd)
	if err != nil {
		t.Fatal(err)
	}
	const cmd = "git clean -fd"
	var errOut strings.Builder
	_, trashed, _, _ := Backup(context.Background(), cmd, wd, &errOut, run)
	if errOut.Len() > 0 {
		t.Fatal(errOut.String())
	}
	if res := run(context.Background(), wd, cmd); res.ExitCode != 0 {
		t.Fatal(res.Stderr)
	}
	if errs := undo.Apply(undo.Entry{Command: cmd, Dir: wd, Trashed: trashed}); len(errs) > 0 {
		t.Fatal(errs)
	}
	after, err := treesnap.Take(wd)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range treesnap.Diff(before, after) {
		if !strings.Contains(c, ".git") {
			t.Errorf("not restored: %s", c)
		}
	}
}

// A warning names the file it could not back up, and a file name is text from
// outside synapse: nothing in it may reach the terminal as a control or start a
// line of its own.
func TestBackupWarningsShowControlsInFileNames(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode 000 file")
	}
	wd := t.TempDir()
	name := "a\u202eb\x1b[2Jc\nd"
	if err := os.WriteFile(filepath.Join(wd, name), []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}
	var errOut strings.Builder
	Backup(context.Background(), "truncate -s 0 '"+name+"'", wd, &errOut, executor.RunIn)
	got := errOut.String()
	if !strings.Contains(got, `a\u202eb^[[2Jc\nd`) {
		t.Errorf("warning does not name the file visibly: %q", got)
	}
	if strings.ContainsAny(got, "\u202e\x1b") || strings.Count(got, "\n") != 1 {
		t.Errorf("warning %q", got)
	}
}
