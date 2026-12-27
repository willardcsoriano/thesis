package precapture

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"synapseos/internal/executor"
)

// The dry run is built from what the shell reads, not from the line's source
// text. Inside a backquoted substitution in double quotes the shell strips the
// \" escapes before it parses, so a slice of the source turned a quoted
// pathspec into a command (#460). Each line is run through the real dry run in
// a real repository; what must survive is a tracked-looking file that the
// injected command would delete, and no file the injected command would make.
func TestPreviewNeverRunsWhatTheLineOnlyQuotes(t *testing.T) {
	for _, cmd := range []string{
		"if false; then echo \"`git clean -fd -e \\\"p\\\" -- \\\"q;rm -f important;\\\"`\"; fi",
		"if false; then echo \"`git clean -fd -- \\\"q;touch pwned;\\\"`\"; fi",
		"if false; then echo \"`git clean -fd -e \\\"x;touch pwned;\\\"`\"; fi",
		"if false; then echo \"`git clean -fd -- \\\"it's;touch pwned;\\\"`\"; fi",
		"if false; then echo \"`git clean -fd --exclude=\\\"x;touch pwned;\\\"`\"; fi",
		// The same words written without the backquotes.
		"if false; then git clean -fd -e \"p\" -- \"q;touch pwned;\"; fi",
		"git clean -fd -- 'q;touch pwned;' \"r;touch pwned;\" s",
	} {
		t.Run(strings.ReplaceAll(cmd, "/", "_"), func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			wd := t.TempDir()
			run := func(ctx context.Context, dir, line string) executor.Result {
				return executor.RunIn(ctx, dir, line)
			}
			if res := run(context.Background(), wd, "git init -q"); res.ExitCode != 0 {
				t.Fatal(res.Stderr)
			}
			if err := os.WriteFile(filepath.Join(wd, "important"), []byte("keep"), 0o644); err != nil {
				t.Fatal(err)
			}
			var lines []string
			Backup(context.Background(), cmd, wd, io.Discard, func(ctx context.Context, dir, line string) executor.Result {
				lines = append(lines, line)
				return run(ctx, dir, line)
			})
			// A call inside a backquote gets no dry run at all (the line is asked
			// about unpreviewed); the other forms are run, so the check has teeth.
			if len(lines) == 0 && !strings.Contains(cmd, "`") {
				t.Fatal("no dry run was made: the test checks nothing")
			}
			if _, err := os.Stat(filepath.Join(wd, "important")); err != nil {
				t.Errorf("the dry run removed a file: %v\n%s", err, strings.Join(lines, "\n"))
			}
			if _, err := os.Stat(filepath.Join(wd, "pwned")); err == nil {
				t.Errorf("the dry run ran a command written inside a quoted word\n%s", strings.Join(lines, "\n"))
			}
		})
	}
}

// What the dry run is given, word for word: the value the shell reads, quoted.
func TestPreviewQuotesEachWordByItsValue(t *testing.T) {
	for cmd, want := range map[string]string{
		"git clean -fd -- \"it's\"":           "-- 'it'\\''s'",
		"git clean -fd -- a*b 'c d'":          "-- a*b 'c d'",
		"git clean -fd -e '*.log' -e \"x y\"": "-e '*.log' -e 'x y'",
		"git clean -fd -- \"\"":               "-- ''",
	} {
		var got string
		Backup(context.Background(), cmd, t.TempDir(), io.Discard, func(_ context.Context, _, line string) executor.Result {
			got = line
			return executor.Result{}
		})
		if !strings.Contains(got, want) {
			t.Errorf("%q: dry run %q lacks %q", cmd, got, want)
		}
	}
}

// A line the plan cannot read as git clean makes no dry run at all, and what it
// holds is never run by the check: the same line without the if, a call inside a
// backquote under an if (#460), and the $( ) spelling, whose escapes the parser
// keeps.
func TestPreviewIsSkippedWhereTheQuotesCannotBeRead(t *testing.T) {
	for _, cmd := range []string{
		"if false; then echo \"`git clean -fd -- \\\"q;x\\\"`\"; fi",
		"echo \"`git clean -fd -e \\\"p\\\" -- \\\"q;rm -f important;\\\"`\"",
		"if false; then echo \"$(git clean -fd -e \\\"p\\\" -- \\\"q;rm -f important;\\\")\"; fi",
	} {
		t.Setenv("HOME", t.TempDir())
		wd := t.TempDir()
		if res := executor.RunIn(context.Background(), wd, "git init -q && echo keep > important"); res.ExitCode != 0 {
			t.Fatal(res.Stderr)
		}
		Backup(context.Background(), cmd, wd, io.Discard, func(ctx context.Context, dir, line string) executor.Result {
			t.Errorf("%q made the dry run %q", cmd, line)
			return executor.RunIn(ctx, dir, line)
		})
		if _, err := os.Stat(filepath.Join(wd, "important")); err != nil {
			t.Errorf("%q: %v", cmd, err)
		}
	}
}
