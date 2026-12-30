package effects

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// Round 8's one silent loss (N372): `find . -name '*.php' -exec chmod 755 {} \;
// -exec echo '+' \;` was classed recoverable with nothing to capture. The reader
// ended the second -exec at the `+`, which find takes as echo's argument, so the
// `;` after it was left in the expression the resolver ran; find refused that
// expression, printed nothing, and the empty answer was read as "nothing matches".
// These tests hold the three things that were wrong: where an -exec ends, what a
// failed listing means, and what the result of a command find runs decides.

// findSays runs the real find on one file with words after `-exec printf '%s\n'`,
// and returns the arguments printf received, or ok=false when find refused.
func findSays(t *testing.T, dir string, action string, words []string) (args []string, ok bool) {
	t.Helper()
	argv := append([]string{"f", action, "printf", `%s\n`}, words...)
	cmd := exec.Command("find", argv...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader("y\ny\ny\n") // -ok asks before it runs
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n"), true
}

// The reader must end an -exec where GNU find ends it. Each case is given to the
// real find and to findExecEnd, and the two must agree on whether the expression is
// accepted and on the words the command receives. Anything after the end is an
// expression of its own, so a case is accepted only if nothing is left over.
func TestFindExecEndsWhereFindEndsIt(t *testing.T) {
	need(t, "find")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cases := [][]string{
		{"{}", ";"},
		{"{}", "+"},
		{"+", ";"},
		{"+", "{}", ";"},
		{"+", "{}", "+"},
		{"{}", "a", "+", ";"},
		{"{}", "+x", ";"},
		{"x{}", ";"},
		{"x{}y", "+", ";"},
		{"{}+", "+", ";"},
		{"{}", "{}", "+"},
		{"{}", "a", "{}", "+"},
		{"{}", "{}", ";"},
		{"+", "+", ";"},
		{"a", "+", "+", ";"},
		{"{}", "+", "+", ";"},
		{"{}", "+", ";"},
		{"{}", ";", "+"},
		{"{}", ";", ";"},
		{";"},
		{"{}"},
		{"a", "+"},
		{"{} ", "+", ";"},
		{"a{}", "+"},
	}
	for _, action := range []string{"-exec", "-execdir", "-ok", "-okdir"} {
		for _, words := range cases {
			want, accepted := findSays(t, dir, action, words)
			expr := append([]string{action, "printf", `%s\n`}, words...)
			end, plus, err := findExecEnd(expr, 1, action == "-exec" || action == "-execdir")
			// What follows the end must be an expression find accepts; in these cases
			// that is only the empty one.
			ours := err == nil && end == len(expr)-1
			if ours != accepted {
				t.Errorf("find %s printf … %q: find accepts it: %v; the reader: %v (end %d, err %v)", action, words, accepted, ours, end, err)
				continue
			}
			if !accepted {
				continue
			}
			name := "f"
			if action == "-execdir" || action == "-okdir" {
				name = "./f"
			}
			var got []string
			for _, w := range expr[3:end] {
				if plus && w == "{}" {
					got = append(got, name)
					continue
				}
				if plus {
					got = append(got, w)
					continue
				}
				got = append(got, strings.ReplaceAll(w, "{}", name))
			}
			if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
				t.Errorf("find %s printf … %q: the command receives %q, the reader says %q", action, words, want, got)
			}
		}
	}
}

func findFixture(t *testing.T) string {
	t.Helper()
	wd := t.TempDir()
	for p, body := range map[string]string{"a.php": "a\n", "sub/b.php": "b\n", "c.txt": "c\n", "sub/bak/b.php": "old\n"} {
		full := filepath.Join(wd, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return wd
}

// A find whose command takes `+` as an argument lists what it changes, wherever the
// harmless -exec stands.
func TestFindExecWithPlusAsAnArgumentIsListed(t *testing.T) {
	need(t, "find")
	wd := findFixture(t)
	for cmd, want := range map[string]string{
		`find . -name '*.php' -exec chmod 755 {} \; -exec echo '+' \;`: "metadata a.php,metadata sub/b.php,metadata sub/bak/b.php",
		`find . -name '*.php' -exec echo '+' \; -exec chmod 755 {} \;`: "metadata a.php,metadata sub/b.php,metadata sub/bak/b.php",
		`find . -name '*.php' -exec echo + {} \; -exec chmod 755 {} +`: "metadata a.php,metadata sub/b.php,metadata sub/bak/b.php",
		`find . -name '*.php' -exec rm {} \; -exec echo + \;`:          "remove a.php,remove sub/b.php,remove sub/bak/b.php",
		`find . -name 'a.php' -exec echo + \; -delete`:                 "remove a.php",
		`find . -name 'a.php' -ok rm {} + \;`:                          "remove a.php",
		`find . -name '*.txt' -exec echo '+' \; -exec rm {} \;`:        "remove c.txt",
	} {
		a := analyze(t, wd, cmd, true)
		if got := strings.Join(rel(wd, a), ","); got != want || len(a.Issues) != 0 {
			t.Errorf("%s\n  effects %q, want %q; issues %v", cmd, got, want, a.Issues)
		}
	}
}

// A listing find did not finish is not a listing: a refused expression prints
// nothing, and an unreadable folder hides what is in it.
func TestFindThatFailsWhileListingAsks(t *testing.T) {
	need(t, "find")
	wd := findFixture(t)
	for _, cmd := range []string{
		`find . -name '*.php' -bogus -delete`,
		`find . -name '*.php' -delete ';'`,
		`find . -newer nosuch -exec rm {} +`,
		`find . -name '*.php' -exec rm x{} + \;`,
		`find . -name '*.php' -exec rm {} {} +`,
		`find . -name '*.php' -exec rm {}`,
	} {
		if a := analyze(t, wd, cmd, true); a.Verdict().Class != Unrecoverable {
			t.Errorf("%s: %s, want an ask; effects %v issues %v", cmd, a.Verdict().Class, rel(wd, a), a.Issues)
		}
	}
	// A start folder that is not there fails in the listing as in the real run, and
	// find acts on nothing under it: that is not a listing that stopped part way.
	for cmd, want := range map[string]string{
		`find nosuch -name '*.php' -delete`:                  "",
		`find nosuch also/not -exec rm {} \;`:                "",
		`find sub nosuch -name 'b.php' -exec rm {} \;`:       "remove sub/b.php,remove sub/bak/b.php",
		`find nosuch sub/bak -name '*.php' -exec rm {} +`:    "remove sub/bak/b.php",
		`find nosuch -name '*.php' -bogus -exec rm {} \;`:    "",
		`find c.txt/under -name '*.php' -exec rm {} \;`:      "ask",
		`find sub nosuch -name '*.php' -bogus -exec rm {} +`: "ask",
	} {
		a := analyze(t, wd, cmd, true)
		got := strings.Join(rel(wd, a), ",")
		if want == "ask" {
			if a.Verdict().Class != Unrecoverable {
				t.Errorf("%s: %s, want an ask; effects %q", cmd, a.Verdict().Class, got)
			}
			continue
		}
		if got != want || len(a.Issues) != 0 {
			t.Errorf("%s\n  effects %q, want %q; issues %v", cmd, got, want, a.Issues)
		}
	}
	if os.Getuid() == 0 {
		return // root reads every folder
	}
	locked := filepath.Join(wd, "sub", "bak")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o755)
	if a := analyze(t, wd, `find . -name '*.php' -delete`, true); a.Verdict().Class != Unrecoverable {
		t.Errorf("a folder find cannot read: %s, want an ask; effects %v", a.Verdict().Class, rel(wd, a))
	}
}

// The command of an -exec ended by `;` is a test: find goes on only if it succeeds.
// Where its failure is what lets a later action run, or a -prune or -quit after it
// decides what find reaches, the action's targets cannot be listed and the line asks.
func TestFindActionDecidedByACommandAsks(t *testing.T) {
	need(t, "find")
	wd := findFixture(t)
	for _, cmd := range []string{
		`find . -name '*.php' ! -exec grep -q zzz {} \; -exec rm {} \;`,
		`find . -name '*.php' -not -exec grep -q zzz {} \; -delete`,
		`find . -name '*.php' ! \( -exec grep -q zzz {} \; \) -exec rm {} \;`,
		`find . -name '*.php' ! \( -size +0 -exec grep -q zzz {} \; \) -exec rm {} +`,
		`find . -name '*.php' -exec grep -q zzz {} \; -o -exec rm {} \;`,
		`find . -name '*.php' \( -exec grep -q zzz {} \; -o -exec rm {} \; \)`,
		`find . -type f -exec grep -q zzz {} \; -or -delete`,
		`find . -type f -execdir test -e {}.keep \; -o -execdir rm {} \;`,
		`find . -type f -ok true \; -o -delete`,
		`find . -name '*.php' -delete -o -type d -exec test -e {}/.keep \; -prune`,
		`find . -type d -exec test -e {}/.keep \; -prune -o -name '*.php' -delete`,
		`find . -type d -exec test -e {}/.keep \; -prune -o -name '*.php' -exec rm {} \;`,
		`find . -name '*.php' -exec rm {} + -o -type d -exec test -e {}/.keep \; -prune`,
		`find . -name '*.php' -exec grep -q a {} \; -quit -o -name '*.txt' -delete`,
		`find . -name '*.php' -delete , -exec false \; -quit`,
	} {
		a := analyze(t, wd, cmd, true)
		if a.Verdict().Class != Unrecoverable || !strings.Contains(issueText(a), "depends on the result of a command") {
			t.Errorf("%s: %s, want an ask about the command's result; effects %v issues %v", cmd, a.Verdict().Class, rel(wd, a), a.Issues)
		}
	}
	// Where the command's result can only narrow what runs, every file it might
	// reach is listed, and a find that changes nothing is not asked about.
	for cmd, want := range map[string]string{
		`find . -name '*.php' -exec grep -q a {} \; -exec rm {} \;`:                     "remove a.php,remove sub/b.php,remove sub/bak/b.php",
		`find . -name 'a.php' ! -name 'b*' -exec grep -q a {} \; -delete`:               "remove a.php",
		`find . \( -name 'a.php' -o -name 'c.txt' \) -exec test -f {} \; -exec rm {} +`: "remove a.php,remove c.txt",
		`find sub -type f -exec chmod 600 {} + -o -type d -exec chmod 700 {} +`:         "metadata sub,metadata sub/b.php,metadata sub/bak,metadata sub/bak/b.php",
		`find . -name '*.php' ! -exec grep -q zzz {} \; -print`:                         "",
		`find . -name '*.php' -exec grep -q zzz {} \; -o -exec echo {} \;`:              "",
		`find . -name '*.php' -exec rm {} \; -o -print`:                                 "remove a.php,remove sub/b.php,remove sub/bak/b.php",
	} {
		a := analyze(t, wd, cmd, true)
		if got := strings.Join(rel(wd, a), ","); got != want || len(a.Issues) != 0 {
			t.Errorf("%s\n  effects %q, want %q; issues %v", cmd, got, want, a.Issues)
		}
	}
}

// An argument of a test is find's to read: `-name -delete` deletes nothing, and
// `-name -print -delete` deletes the file named -print.
func TestFindTestArgumentIsNotAnAction(t *testing.T) {
	need(t, "find")
	wd := findFixture(t)
	if err := os.WriteFile(filepath.Join(wd, "-print"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for cmd, want := range map[string]string{
		`find . -name -delete`:               "",
		`find . -name -exec`:                 "",
		`find . -name -print -delete`:        "remove -print",
		`find . -newer -print -name a.php`:   "",
		`find . -name -print -exec rm {} \;`: "remove -print",
	} {
		a := analyze(t, wd, cmd, true)
		if got := strings.Join(rel(wd, a), ","); got != want || len(a.Issues) != 0 {
			t.Errorf("%s\n  effects %q, want %q; issues %v", cmd, got, want, a.Issues)
		}
	}
}

// -execdir … {} + runs the command in each file's folder, so a name the command
// gives besides the files is a different file in each folder.
func TestFindExecdirPlusRunsInEachFolder(t *testing.T) {
	need(t, "find")
	wd := findFixture(t)
	a := analyze(t, wd, `find sub -maxdepth 1 -name 'b.php' -execdir cp -t bak {} +`, true)
	if got := strings.Join(rel(wd, a), ","); !strings.Contains(got, "write sub/bak/b.php") {
		t.Errorf("the copy lands in the folder of the file, sub/bak: effects %q issues %v", got, a.Issues)
	}
}

func issueText(a *Analysis) string {
	var b strings.Builder
	for _, i := range a.Issues {
		b.WriteString(i.Reason)
		b.WriteByte('\n')
	}
	return b.String()
}

// execdirFixture is top/w/sub with a file named junk in every folder a command find
// runs for a start folder could land in, and returns top/w.
func execdirFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"top", "top/w", "top/w/sub"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, d, "junk"), []byte("j\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, "top", "w")
}

// -execdir runs its command in the folder that holds the match, read from the path
// as it is written. The folder the analysis names is compared with the one find
// itself reports for each way of writing a start folder: `.`, `..` and `x/.` are
// run inside the folder, not above it.
func TestExecdirRunsWhereFindRunsIt(t *testing.T) {
	need(t, "find")
	wd := execdirFixture(t)
	compared, asked := 0, []string{}
	for _, start := range []string{
		".", "..", "sub", "sub/", "sub/.", "./sub", "./", "sub/..", ".//sub", "../w", "../w/.", "../.", "sub/../sub/.",
		wd, wd + "/.", wd + "/sub/", wd + "/sub/..",
	} {
		real := exec.Command("find", start, "-maxdepth", "0", "-execdir", "pwd", "-P", ";")
		real.Dir = wd
		out, err := real.Output()
		if err != nil {
			t.Fatalf("find %s: %v", start, err)
		}
		want := "remove " + filepath.Join(strings.TrimSpace(string(out)), "junk")
		for _, end := range []string{`\;`, `{} +`} {
			cmd := "find " + start + " -maxdepth 0 -execdir rm -f junk " + end
			a := analyze(t, wd, cmd, true)
			if len(a.Issues) != 0 {
				// Asking is never the defect; naming another folder's file is.
				asked = append(asked, cmd)
				continue
			}
			compared++
			var got []string
			for _, e := range a.Effects {
				if filepath.Base(e.Path) == "junk" {
					got = append(got, e.Kind.String()+" "+e.Path)
				}
			}
			if len(got) != 1 || got[0] != want {
				t.Errorf("%s\n  lists %v, and find runs it where it would %s", cmd, got, want)
			}
		}
	}
	// The comparison must not pass by asking about everything.
	if compared < 24 {
		t.Errorf("only %d lines were listed and compared; asked about: %v", compared, asked)
	}
	t.Logf("%d lines compared with find, %d asked about: %v", compared, len(asked), asked)
}

// The line the batch form lost (a regression of the per-folder batching): the start
// folder matches, and the command runs inside it.
func TestExecdirOnTheStartFolderIsListed(t *testing.T) {
	need(t, "find")
	wd := filepath.Dir(execdirFixture(t))
	for cmd, want := range map[string]string{
		`cd w && find . -maxdepth 0 -type d -execdir rm -f junk {} +`:  "remove w/junk",
		`cd w && find . -maxdepth 0 -execdir rm -f junk {} +`:          "remove w/junk",
		`cd w && find . -maxdepth 0 -type d -execdir rm -f junk {} \;`: "remove w/junk",
		`find w/. -maxdepth 0 -execdir rm -f junk \;`:                  "remove w/junk",
		`cd w/sub && find .. -maxdepth 0 -execdir rm -f junk {} +`:     "remove w/sub/junk",
		`cd w && find . -type d -execdir chmod 600 junk {} +`:          "metadata w,metadata w/junk,metadata w/sub",
	} {
		a := analyze(t, wd, cmd, true)
		got := rel(wd, a)
		// rm is given `./.` too, which it refuses; only the named file is compared.
		var named []string
		for _, e := range got {
			if strings.HasSuffix(e, "junk") || strings.HasPrefix(e, "metadata") {
				named = append(named, e)
			}
		}
		wantSorted := strings.Split(want, ",")
		sort.Strings(wantSorted)
		if strings.Join(named, ",") != strings.Join(wantSorted, ",") || len(a.Issues) != 0 {
			t.Errorf("%s\n  effects %v, want %v; issues %v", cmd, got, wantSorted, a.Issues)
		}
	}
}

// A test that stands after an action is answered, when the matches are listed, as
// the file was before the action: `-exec touch {} \; -newer ref -delete` lists
// nothing and then deletes every file. Such a line is asked about, and so is one
// where -delete's own failure lets another action run.
func TestFindTestAfterAChangeAsks(t *testing.T) {
	need(t, "find")
	wd := findFixture(t)
	old := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, p := range []string{"a.php", "sub/b.php", "sub/bak/b.php", "c.txt"} {
		if err := os.Chtimes(filepath.Join(wd, p), old, old); err != nil {
			t.Fatal(err)
		}
	}
	// a.php alone is newer than c.txt.
	recent := old.Add(24 * time.Hour)
	if err := os.Chtimes(filepath.Join(wd, "a.php"), recent, recent); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		`find . -type f -exec touch {} \; -newer c.txt -delete`,
		`find . -type f -exec touch {} \; -mmin -5 -delete`,
		`find . -type f -exec chmod u+x {} \; -executable -delete`,
		`find . -type f -exec touch sub/b.php \; -newer c.txt -delete`,
		// The test stands before the command, which changes a file find has yet to
		// reach: with and without {} among its arguments, and in the batch form.
		`find . -type f -newer c.txt -exec touch sub/b.php \; -delete`,
		`find . -type f -newer c.txt -exec touch {} sub/b.php \; -delete`,
		`find . -type f -newer c.txt -delete -o -name a.php -exec touch sub/b.php {} +`,
		`find sub -depth -delete -o -exec chmod 000 {} \;`,
		`find . -name '*.php' -delete -quit`,
	} {
		a := analyze(t, wd, cmd, true)
		if a.Verdict().Class != Unrecoverable || !strings.Contains(issueText(a), "find may act on more files") {
			t.Errorf("%s: %s, want an ask; effects %v issues %v", cmd, a.Verdict().Class, rel(wd, a), a.Issues)
		}
		// What could be listed is still saved for a line that is approved.
		if !a.PlanStands() {
			t.Errorf("%s: the ask drops the plan; issues %v", cmd, a.Issues)
		}
	}
	// A test before the action, a test of the name after it, and the batch form,
	// whose command runs after a file's tests are answered, are listed as before.
	for cmd, want := range map[string]string{
		`find . -type f -newer sub -exec touch {} \;`:                "",
		`find . -type f -newer c.txt -exec cp {} {}.bak \;`:          "",
		`find . -type f -newer c.txt -exec mv {} sub/moved \;`:       "",
		`find . -name 'a.php' -exec touch sub/b.php \;`:              "",
		`find . -type f -name '*.php' -exec chmod 600 {} \; -delete`: "metadata a.php,metadata sub/b.php,metadata sub/bak/b.php,remove a.php,remove sub/b.php,remove sub/bak/b.php",
		`find . -exec chmod 600 {} \; -name 'a.php' -delete`:         "",
		`find . -name '*.php' -exec chmod 600 {} + -type f -delete`:  "metadata a.php,metadata sub/b.php,metadata sub/bak/b.php,remove a.php,remove sub/b.php,remove sub/bak/b.php",
		`find . -name '*.php' -type f -delete`:                       "remove a.php,remove sub/b.php,remove sub/bak/b.php",
		`find . -name '*.php' -exec chmod 600 {} \; -print`:          "metadata a.php,metadata sub/b.php,metadata sub/bak/b.php",
	} {
		a := analyze(t, wd, cmd, true)
		got := strings.Join(rel(wd, a), ",")
		if want != "" && (got != want || len(a.Issues) != 0) {
			t.Errorf("%s\n  effects %q, want %q; issues %v", cmd, got, want, a.Issues)
		}
		if want == "" && a.Verdict().Class == Unrecoverable && strings.Contains(issueText(a), "find may act on more files") {
			t.Errorf("%s: asked about a test that reads nothing the action changed: %v", cmd, a.Issues)
		}
	}
}
