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
		// #550: the ask rule for what the reader takes differently from bash.
		"rm f\r\necho done":     false,
		"rm f\necho done":       true,
		"cd sub && cp ../k a:~": false,
		"cd y=~; rm a":          false,
		"echo a=~ > /dev/null":  true,
		"cd sub; rm ~a":         true,
		// #568: files the reading cannot name, or cannot save through a link.
		"cd sub && truncate -s0 a": false,
		"cd sub && cp ../k a":      false,
		"cp -t sub k":              false,
		"ln -sf k a":               true, // nothing there to replace in the test's folder
		"ls -l":                    true,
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

// #462: what a substitution runs is read as a line of its own, so the backup
// finds the file it overwrites or removes and the question is honest.
func TestSubstitutionCommandsAreBackedUpAndCovered(t *testing.T) {
	for _, c := range []struct {
		line    string
		covered bool
		saved   []string // files held by content backup or trash
	}{
		{"x=$(cp a important); rm u", true, []string{"important", "u"}},
		{"x=$(echo new | tee important); rm u", true, []string{"important", "u"}},
		{"x=$(sed -i s/k/l/ important); rm u", true, []string{"important", "u"}},
		{"v=$(cp a important)", true, []string{"important"}},
		{"rm u > >(rm a); sleep 1", true, []string{"a", "u"}},
		{"x=`cp a important`; rm u", true, []string{"important", "u"}},
		{"cat <(cp a important) > /dev/null; rm u", true, []string{"important", "u"}},
		{"echo $(date); rm u", true, []string{"u"}},
		// Not readable, or a name only known at run time: not promised.
		{"echo `rm \\\"a\\\"`", false, nil},
		{"x=$(echo new > $f); rm u", false, nil},
		{"x=$(cd sub; echo new > important)", false, nil},
	} {
		t.Run(c.line, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			wd := t.TempDir()
			for _, name := range []string{"important", "a", "u"} {
				if err := os.WriteFile(filepath.Join(wd, name), []byte(name), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(filepath.Join(wd, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			if got := Covered(c.line, wd); got != c.covered {
				t.Errorf("Covered = %v, want %v", got, c.covered)
			}
			if c.saved == nil {
				return
			}
			backups, trashed, _, _ := Backup(context.Background(), c.line, wd, io.Discard, func(context.Context, string, string) executor.Result {
				t.Error("a dry run was started")
				return executor.Result{}
			})
			var got []string
			for _, b := range backups {
				got = append(got, filepath.Base(b.Path))
			}
			for _, tr := range trashed {
				got = append(got, filepath.Base(tr.OriginalPath))
			}
			slices.Sort(got)
			if !slices.Equal(got, c.saved) {
				t.Errorf("saved %v, want %v", got, c.saved)
			}
		})
	}
}

// #589: Backup saves the first command of each overwriting shape, so a line
// with two overwrites is not covered and the question says undo will not bring
// the files back. A line with one overwrite stays covered.
func TestCoveredSeveralOverwrites(t *testing.T) {
	wd := t.TempDir()
	for _, name := range []string{"a", "important", "sub/a", "dev.img"} {
		p := filepath.Join(wd, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for cmd, want := range map[string]bool{
		"truncate -s0 a": true,
		"sed -i d a":     true,
		"cp important a": true,
		"echo x | tee a": true,
		"truncate -s0 a && truncate -s0 important":       false,
		"sed -i d a; sed -i d important":                 false,
		"cp important a; cp a sub/a":                     false,
		"truncate -s0 sub/a && x=$(sed -i d a)":          false,
		"sed -i d a && truncate -s0 important":           false,
		"truncate -s0 a\ntruncate -s0 important":         false, // a newline separates them
		"dd if=/dev/zero of=dev.img; dd if=a of=dev.img": false,
		// One of each kind: each reader saves its own file.
		"cp important a && echo x | tee sub/a":                    true,
		"dd if=/dev/zero of=dev.img; truncate -s0 a":              true,
		"cp important new1; cp a new2":                            true,  // neither replaces a file
		"sed -n p a; sed -i d a":                                  true,  // one in-place edit
		"sed -i s/a/z/ \\\n a":                                    true,  // a continuation line is one command
		"sed -i s/a/\\\"/ a ; sed -i s/important/\\\"/ important": false, // an escaped quote opens no string
		"echo $(truncate -s0 a) $(truncate -s0 sub/a)":            true,  // Backup reads each substitution
	} {
		if got := Covered(cmd, wd); got != want {
			t.Errorf("Covered(%q) = %v, want %v", cmd, got, want)
		}
	}
}
