package launch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// box is a throwaway desktop: its own XDG directories, a PATH holding only
// stub launchers, and a directory where the stubs record what they were run
// with. Nothing here touches the machine's real applications or launchers.
type box struct {
	t      *testing.T
	root   string
	rec    string // stubs write <name>.argv and <name>.pid here
	home   string // XDG_DATA_HOME
	system string // the one XDG_DATA_DIRS entry
	bin    string
	work   string // the working directory of the test
}

func newBox(t *testing.T) *box {
	t.Helper()
	root := t.TempDir()
	b := &box{t: t, root: root,
		rec:    filepath.Join(root, "rec"),
		home:   filepath.Join(root, "home", "share"),
		system: filepath.Join(root, "sys", "share"),
		bin:    filepath.Join(root, "bin"),
		work:   filepath.Join(root, "work"),
	}
	for _, d := range []string{b.rec, b.bin, b.work, filepath.Join(b.home, "applications"), filepath.Join(b.system, "applications")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DISPLAY", ":99")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("XDG_DATA_HOME", b.home)
	t.Setenv("XDG_DATA_DIRS", b.system)
	t.Setenv("PATH", b.bin)
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("SYNAPSE_STUB_REC", b.rec)
	t.Chdir(b.work)
	// A test cannot make root-owned folders: root/sys stands for the system,
	// and the rest of root, made by this test, is the user's for real.
	t.Cleanup(SystemFoldersForTesting(filepath.Join(root, "sys")))
	old := Grace
	Grace = 400 * time.Millisecond
	t.Cleanup(func() { Grace = old })
	t.Cleanup(b.killLaunched)
	return b
}

// stub installs a launcher script. body runs after the argv is recorded.
func (b *box) stub(name, body string) {
	b.t.Helper()
	script := "#!/bin/sh\nPATH=/usr/bin:/bin\n" +
		`for a in "$@"; do printf '[%s]\n' "$a"; done >> "$SYNAPSE_STUB_REC/` + name + `.argv"` + "\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(b.bin, name), []byte(script), 0o755); err != nil {
		b.t.Fatal(err)
	}
}

// runner is a launcher that starts a long-lived child, as a real launcher
// does for the app, and exits 0.
func (b *box) runner(name string) {
	b.stub(name, `sleep 300 & echo $! >> "$SYNAPSE_STUB_REC/`+name+`.pid"`)
}

func (b *box) argv(name string) []string {
	data, err := os.ReadFile(filepath.Join(b.rec, name+".argv"))
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		out = append(out, strings.TrimSuffix(strings.TrimPrefix(l, "["), "]"))
	}
	return out
}

func (b *box) pid(name string) int {
	b.t.Helper()
	data, err := os.ReadFile(filepath.Join(b.rec, name+".pid"))
	if err != nil {
		b.t.Fatalf("stub %s recorded no pid: %v", name, err)
	}
	lines := strings.Fields(string(data))
	n, err := strconv.Atoi(lines[len(lines)-1]) // the latest start
	if err != nil {
		b.t.Fatal(err)
	}
	return n
}

// killLaunched ends every long-lived child a stub recorded, by its PID.
func (b *box) killLaunched() {
	files, _ := filepath.Glob(filepath.Join(b.rec, "*.pid"))
	for _, f := range files {
		data, _ := os.ReadFile(f)
		for _, line := range strings.Fields(string(data)) {
			if n, err := strconv.Atoi(line); err == nil && n > 1 {
				syscall.Kill(n, syscall.SIGKILL)
			}
		}
	}
}

// app writes a desktop entry into dir (relative to applications/).
func (b *box) app(dir, file, body string) string {
	b.t.Helper()
	p := filepath.Join(dir, "applications", file)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if !strings.HasPrefix(body, "[") {
		body = "[Desktop Entry]\nType=Application\n" + body
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		b.t.Fatal(err)
	}
	return p
}

func (b *box) sys(file, body string) string { return b.app(b.system, file, body) }

// sessionOf reads a process's session ID from /proc/<id>/stat (field 6, after
// the parenthesised name, which may itself contain spaces).
func sessionOf(id string) (int, error) {
	data, err := os.ReadFile("/proc/" + id + "/stat")
	if err != nil {
		return 0, err
	}
	s := string(data)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	if len(f) < 4 {
		return 0, fmt.Errorf("short stat %q", s)
	}
	return strconv.Atoi(f[3]) // state, ppid, pgrp, session
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func mustOpen(t *testing.T, target string) Result {
	t.Helper()
	r, err := Open(context.Background(), target)
	if err != nil {
		t.Fatalf("Open(%q): %v", target, err)
	}
	return r
}

func TestAppIsFoundByIDNameExecAndKeyword(t *testing.T) {
	cases := []struct{ name, target string }{
		{"by ID", "org.xfce.mousepad"},
		{"by ID, case-insensitively", "ORG.XFCE.MOUSEPAD"},
		{"by the last part of a reverse-DNS ID", "mousepad"},
		{"by Name", "Text Pad"},
		{"by Name, any case", "text pad"},
		{"by Exec program", "mpad-bin"},
		{"by ID with .desktop, as gtk-launch is told it", "org.xfce.mousepad.desktop"},
		{"by a keyword", "scribble"},
		{"by a word of the generic name, with filler", "the notepad app"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := newBox(t)
			b.runner("gtk-launch")
			b.sys("org.xfce.mousepad.desktop", "Name=Text Pad\nGenericName=Notepad\nKeywords=scribble;jot;\nExec=/opt/x/mpad-bin %F\n")
			r := mustOpen(t, c.target)
			if r.Kind != "app" || r.Name != "Text Pad" {
				t.Fatalf("got %+v", r)
			}
			if got := b.argv("gtk-launch"); len(got) != 1 || got[0] != "org.xfce.mousepad" {
				t.Fatalf("gtk-launch argv = %q, want the desktop ID alone", got)
			}
		})
	}
}

func TestSubdirectoryIDsJoinWithDash(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.sys("kde/dolphin.desktop", "Name=Files\nExec=dolphin\n")
	mustOpen(t, "kde-dolphin")
	if got := b.argv("gtk-launch"); len(got) != 1 || got[0] != "kde-dolphin" {
		t.Fatalf("argv = %q", got)
	}
}

func TestUnknownAppIsNotFoundAndNothingStarts(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.sys("a.desktop", "Name=Alpha\nExec=alpha\n")
	_, err := Open(context.Background(), "nonexistent-app")
	var nf *NotFoundError
	if !errors.As(err, &nf) || nf.Path {
		t.Fatalf("err = %v, want a NotFoundError for an app", err)
	}
	if b.argv("gtk-launch") != nil {
		t.Fatal("a launcher ran for an app that does not exist")
	}
}

func TestAmbiguousNameListsCandidatesAndStartsNothing(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.sys("a.desktop", "Name=Mousepad\nGenericName=Text Editor\nExec=mousepad\n")
	b.sys("b.desktop", "Name=Vim\nGenericName=Text Editor\nExec=vim\nTerminal=true\n")
	b.sys("c.desktop", "Name=Kate\nKeywords=editor;\nExec=kate\n")
	b.sys("d.desktop", "Name=Calculator\nExec=calc\n")
	_, err := Open(context.Background(), "the editor")
	var amb *AmbiguousError
	if !errors.As(err, &amb) {
		t.Fatalf("err = %v, want AmbiguousError", err)
	}
	if len(amb.Candidates) != 3 {
		t.Fatalf("candidates = %q, want 3", amb.Candidates)
	}
	if b.argv("gtk-launch") != nil {
		t.Fatal("something was started for an ambiguous request")
	}
}

func TestTwoEntriesSharingAnExactNameAreAmbiguous(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.sys("one.desktop", "Name=Viewer\nExec=one\n")
	b.sys("two.desktop", "Name=Viewer\nExec=two\n")
	_, err := Open(context.Background(), "viewer")
	var amb *AmbiguousError
	if !errors.As(err, &amb) {
		t.Fatalf("err = %v, want AmbiguousError", err)
	}
}

func TestExactMatchBeatsWordMatch(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.sys("pad.desktop", "Name=Mousepad\nGenericName=Text Editor\nExec=mousepad\n")
	b.sys("kate.desktop", "Name=Kate\nGenericName=Text Editor\nExec=kate\n")
	if r := mustOpen(t, "kate"); r.Name != "Kate" {
		t.Fatalf("got %+v", r)
	}
}

func TestEntriesThatCannotBeLaunchedAreSkipped(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.sys("hidden.desktop", "Name=Hidden One\nHidden=true\nExec=h\n")
	b.sys("link.desktop", "[Desktop Entry]\nType=Link\nName=Link One\nURL=http://x\n")
	b.sys("gone.desktop", "Name=Gone One\nTryExec=/no/such/binary\nExec=g\n")
	b.sys("nodisp.desktop", "Name=Quiet One\nNoDisplay=true\nExec=q\nKeywords=whisper;\n")
	b.sys("-opt.desktop", "Name=Option One\nExec=o\n")
	b.sys("big.desktop", "Name=Big One\nExec=b\n#"+strings.Repeat("x", maxEntryBytes))
	b.sys("action.desktop", "Name=Actor\nExec=a\n\n[Desktop Action new]\nName=New Window\nExec=a --new\n")
	for _, target := range []string{"Hidden One", "Link One", "Gone One", "Option One", "-opt", "Big One", "New Window"} {
		if _, err := Open(context.Background(), target); err == nil {
			t.Errorf("Open(%q) succeeded, want a refusal or not found", target)
		}
	}
	if got := b.argv("gtk-launch"); got != nil {
		t.Fatalf("a launcher ran for a skipped entry: %q", got)
	}
	// NoDisplay is findable by its exact name, but not by a word.
	if _, err := Open(context.Background(), "whisper"); err == nil {
		t.Error("a NoDisplay entry was found by keyword")
	}
	mustOpen(t, "Quiet One")
	mustOpen(t, "Actor")
}

func TestDefaultDataDirectories(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_DATA_DIRS", "")
	t.Setenv("HOME", "/h")
	got := strings.Join(dataDirs(), ":")
	if got != "/h/.local/share:/usr/local/share:/usr/share" {
		t.Fatalf("dataDirs = %s", got)
	}
}

func TestFallsBackToGioWithTheAbsoluteEntryPath(t *testing.T) {
	b := newBox(t)
	b.runner("gio")
	path := b.sys("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	mustOpen(t, "mousepad")
	got := b.argv("gio")
	if len(got) != 2 || got[0] != "launch" || got[1] != path {
		t.Fatalf("gio argv = %q, want launch %s", got, path)
	}
}

func TestNoLauncherNamesThePackages(t *testing.T) {
	b := newBox(t)
	b.sys("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	_, err := Open(context.Background(), "mousepad")
	var nl *NoLauncherError
	if !errors.As(err, &nl) {
		t.Fatalf("err = %v, want NoLauncherError", err)
	}
	if !strings.Contains(err.Error(), "libgtk-3-bin") || !strings.Contains(err.Error(), "libglib2.0-bin") {
		t.Fatalf("message %q does not name the packages", err)
	}
	_, err = Open(context.Background(), "https://example.org")
	if !errors.As(err, &nl) || !strings.Contains(err.Error(), "xdg-utils") {
		t.Fatalf("err = %v, want a NoLauncherError naming xdg-utils", err)
	}
}

// A launcher that fails is reported by name and exit status. Its stderr is not
// captured: the app inherits it, so it must be /dev/null (D54).
func TestLauncherThatFailsAtOnceIsReportedByNameAndExitStatus(t *testing.T) {
	b := newBox(t)
	b.stub("gtk-launch", `echo "gtk-launch: no such application" >&2; exit 3`)
	b.sys("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	start := time.Now()
	_, err := Open(context.Background(), "mousepad")
	var lf *LaunchFailedError
	if !errors.As(err, &lf) {
		t.Fatalf("err = %v, want LaunchFailedError", err)
	}
	if lf.Launcher != "gtk-launch" || !strings.Contains(lf.Error(), "exit status 3") {
		t.Fatalf("error = %q", lf.Error())
	}
	if strings.Contains(lf.Error(), "no such application") {
		t.Fatal("stderr text reached the error, so stderr was captured")
	}
	if time.Since(start) >= Grace {
		t.Fatal("a launcher that failed at once still cost the whole grace period")
	}
}

func TestLauncherThatCannotStartIsReported(t *testing.T) {
	b := newBox(t)
	if err := os.WriteFile(filepath.Join(b.bin, "xdg-open"), []byte("#!/no/such/interpreter\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Open(context.Background(), "https://example.org")
	var lf *LaunchFailedError
	if !errors.As(err, &lf) {
		t.Fatalf("err = %v, want LaunchFailedError", err)
	}
}

func TestSlowLauncherCountsAsLaunchedAfterTheGrace(t *testing.T) {
	b := newBox(t)
	b.stub("xdg-open", `echo $$ >> "$SYNAPSE_STUB_REC/xdg-open.pid"; exec sleep 300`)
	start := time.Now()
	mustOpen(t, "https://example.org")
	if d := time.Since(start); d < Grace/2 {
		t.Fatalf("returned after %v, before the grace period", d)
	}
	if !alive(b.pid("xdg-open")) {
		t.Fatal("the launcher was killed when Open returned")
	}
}

// What the person asked to open keeps running after the loop is done with it:
// in its own session, and through a cancelled context.
func TestOpenedProcessIsDetachedAndSurvivesCancel(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.sys("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := Open(ctx, "mousepad"); err != nil {
		t.Fatal(err)
	}
	pid := b.pid("gtk-launch")
	cancel()
	time.Sleep(100 * time.Millisecond)
	if !alive(pid) {
		t.Fatal("the opened process ended with the context")
	}
	mine, _ := sessionOf("self")
	theirs, err := sessionOf(strconv.Itoa(pid))
	if err != nil || theirs == mine {
		t.Fatalf("opened process session = %d (err %v), ours = %d: not detached", theirs, err, mine)
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil || !strings.Contains(string(data), "sleep") {
		t.Fatalf("pid %d is not the stub's child: %q %v", pid, data, err)
	}
	if fds, _ := os.ReadDir(fmt.Sprintf("/proc/%d/fd", pid)); len(fds) > 0 {
		if l, _ := os.Readlink(fmt.Sprintf("/proc/%d/fd/0", pid)); l != "/dev/null" {
			t.Fatalf("stdin of the opened process is %q, want /dev/null", l)
		}
	}
}

func TestNoDisplayStartsNothing(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.runner("xdg-open")
	b.sys("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	for _, target := range []string{"mousepad", "https://example.org", "/tmp"} {
		if _, err := Open(context.Background(), target); !errors.Is(err, ErrNoDisplay) {
			t.Errorf("Open(%q) = %v, want ErrNoDisplay", target, err)
		}
	}
	if b.argv("gtk-launch") != nil || b.argv("xdg-open") != nil {
		t.Fatal("a launcher ran without a display")
	}
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	mustOpen(t, "mousepad")
}

func TestPaths(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	file := filepath.Join(b.work, "notes.txt")
	os.WriteFile(file, []byte("hi"), 0o644)
	os.MkdirAll(filepath.Join(b.work, "Downloads"), 0o755)
	os.WriteFile(filepath.Join(b.home, "..", "thesis.pdf"), []byte("%PDF"), 0o644)

	cases := []struct {
		name, target, want, kind string
	}{
		{"absolute file", file, file, "file"},
		{"relative file in the working directory", "notes.txt", file, "file"},
		{"relative with ./", "./notes.txt", file, "file"},
		{"folder", "Downloads", filepath.Join(b.work, "Downloads"), "folder"},
		{"folder with a trailing slash", "Downloads/", filepath.Join(b.work, "Downloads"), "folder"},
		{"home-relative", "~/thesis.pdf", filepath.Join(b.root, "home", "thesis.pdf"), "file"},
		{"file: address", "file://" + file, file, "file"},
		{"parent-relative", "../work/notes.txt", file, "file"},
	}
	for _, c := range cases {
		os.Remove(filepath.Join(b.rec, "xdg-open.argv"))
		r := mustOpen(t, c.target)
		if r.Kind != c.kind {
			t.Errorf("%s: kind %q, want %q", c.name, r.Kind, c.kind)
		}
		want := filepath.Clean(c.want)
		if got := b.argv("xdg-open"); len(got) != 1 || got[0] != want {
			t.Errorf("%s: xdg-open argv = %q, want %q", c.name, got, want)
		}
	}
}

func TestMissingPathIsNotFoundAndNamesTheTarget(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	for _, target := range []string{"/no/such/file.pdf", "docs/missing.txt", "~/nothing-here", "file:///no/such"} {
		_, err := Open(context.Background(), target)
		var nf *NotFoundError
		if !errors.As(err, &nf) || !nf.Path || !strings.Contains(err.Error(), target) {
			t.Errorf("Open(%q) = %v, want a path NotFoundError naming it", target, err)
		}
	}
	if b.argv("xdg-open") != nil {
		t.Fatal("xdg-open ran for a path that does not exist")
	}
}

// xdg-open may run what it is given, so a request to open a program or a
// .desktop file is refused instead of trusted.
func TestFilesThatCouldRunAreRefused(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	prog := filepath.Join(b.work, "tool")
	os.WriteFile(prog, []byte("#!/bin/sh\ntouch "+filepath.Join(b.work, "ran")+"\n"), 0o755)
	entry := filepath.Join(b.work, "evil.desktop")
	os.WriteFile(entry, []byte("[Desktop Entry]\nType=Application\nName=x\nExec=touch "+filepath.Join(b.work, "ran")+"\n"), 0o644)
	os.Symlink(prog, filepath.Join(b.work, "innocent.txt"))
	os.Symlink(entry, filepath.Join(b.work, "innocent2.txt"))
	os.WriteFile(filepath.Join(b.work, "UPPER.DESKTOP"), []byte("[Desktop Entry]\n"), 0o644)
	os.WriteFile(filepath.Join(b.work, "group-exec"), []byte("x"), 0o010)
	for _, target := range []string{"tool", "./tool", prog, "evil.desktop", entry, "innocent.txt", "innocent2.txt", "UPPER.DESKTOP", "group-exec"} {
		_, err := Open(context.Background(), target)
		var ref *RefusedError
		if !errors.As(err, &ref) {
			t.Errorf("Open(%q) = %v, want RefusedError", target, err)
		}
	}
	if b.argv("xdg-open") != nil {
		t.Fatalf("xdg-open ran for a refused file: %q", b.argv("xdg-open"))
	}
	if _, err := os.Stat(filepath.Join(b.work, "ran")); err == nil {
		t.Fatal("a refused file was executed")
	}
}

func TestSpecialFilesAreRefused(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	fifo := filepath.Join(b.work, "pipe")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Skip("no fifo:", err)
	}
	var ref *RefusedError
	if _, err := Open(context.Background(), fifo); !errors.As(err, &ref) {
		t.Fatalf("err = %v, want RefusedError", err)
	}
}

func TestURLs(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	for _, ok := range []string{"https://example.org/a?b=c&d=e", "http://localhost:8080", "HTTPS://EXAMPLE.ORG", "mailto:someone@example.org"} {
		os.Remove(filepath.Join(b.rec, "xdg-open.argv"))
		r := mustOpen(t, ok)
		if r.Kind != "url" {
			t.Errorf("%s: kind %q", ok, r.Kind)
		}
		if got := b.argv("xdg-open"); len(got) != 1 || got[0] != ok {
			t.Errorf("%s: argv %q", ok, got)
		}
	}
	os.Remove(filepath.Join(b.rec, "xdg-open.argv"))
	for _, bad := range []string{
		"javascript:alert(1)", "ftp://example.org/x", "data:text/html,<script>", "vnc://host", "ssh://host",
		"x-scheme-handler/https:", "https://", "http:///nohost", "file://otherhost/etc/passwd", "tel:+123",
	} {
		_, err := Open(context.Background(), bad)
		var ref *RefusedError
		var nf *NotFoundError
		if !errors.As(err, &ref) && !errors.As(err, &nf) {
			t.Errorf("Open(%q) = %v, want a refusal", bad, err)
		}
	}
	if b.argv("xdg-open") != nil {
		t.Fatalf("xdg-open ran for a refused address: %q", b.argv("xdg-open"))
	}
}

func TestAFileNamedLikeASchemeIsStillAPath(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	f := filepath.Join(b.work, "notes:v2.txt")
	os.WriteFile(f, []byte("x"), 0o644)
	mustOpen(t, "notes:v2.txt")
	if got := b.argv("xdg-open"); len(got) != 1 || got[0] != f {
		t.Fatalf("argv = %q", got)
	}
}

// The targets below are what a hostile or confused request looks like. None of
// them may reach a shell or a launcher as anything but one literal argument,
// and the canary file must survive.
func TestHostileTargetsNeverRunAnything(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.runner("xdg-open")
	b.sys("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	canary := filepath.Join(b.work, "canary")
	os.WriteFile(canary, []byte("alive"), 0o644)
	pwned := filepath.Join(b.work, "pwned")

	hostile := []string{
		"firefox; rm -rf ~",
		"firefox && touch pwned",
		"$(touch pwned)",
		"`touch pwned`",
		"mousepad | touch pwned",
		"mousepad > pwned",
		"-x", "--help", "--new-window", "-", "--",
		"mousepad --new-window",
		"../../../../etc/passwd/..",
	}
	for _, target := range hostile {
		Open(context.Background(), target)
	}
	if got := b.argv("gtk-launch"); got != nil {
		t.Fatalf("a hostile name reached gtk-launch: %q", got)
	}
	if got := b.argv("xdg-open"); got != nil {
		t.Fatalf("a hostile name reached xdg-open: %q", got)
	}
	if _, err := os.Stat(pwned); err == nil {
		t.Fatal("a shell command embedded in a target ran")
	}
	if _, err := os.Stat(canary); err != nil {
		t.Fatal("the canary file is gone")
	}

	// A URL may legitimately hold such characters; it must arrive intact as one argument.
	u := "https://example.org/?q=$(touch pwned);rm%20-rf&x=`id`"
	mustOpen(t, u)
	if got := b.argv("xdg-open"); len(got) != 1 || got[0] != u {
		t.Fatalf("argv = %q, want the URL as one literal argument", got)
	}
	if _, err := os.Stat(pwned); err == nil {
		t.Fatal("a shell command embedded in a URL ran")
	}
}

func TestOptionLikeNameIsRefusedAndOptionLikeFileIsMadeAbsolute(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	var ref *RefusedError
	if _, err := Open(context.Background(), "-x"); !errors.As(err, &ref) {
		t.Fatalf("err = %v, want RefusedError", err)
	}
	f := filepath.Join(b.work, "-rf")
	os.WriteFile(f, []byte("x"), 0o644)
	mustOpen(t, "-rf")
	if got := b.argv("xdg-open"); len(got) != 1 || got[0] != f {
		t.Fatalf("xdg-open argv = %q, want the absolute path %q", got, f)
	}
}

func TestControlCharactersAndOddSizesAreRefused(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.runner("xdg-open")
	b.sys("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	for _, target := range []string{
		"", "   ", "mouse\npad", "mouse\rpad", "mouse\x00pad", "\x1b[2Jmousepad", "https://example.org/\nHost: x",
		"/tmp/a\tb", "mousepad\x7f", strings.Repeat("a", maxTargetLen+1),
	} {
		_, err := Open(context.Background(), target)
		var ref *RefusedError
		if !errors.As(err, &ref) {
			t.Errorf("Open(%q) = %v, want RefusedError", target, err)
		}
	}
	if b.argv("gtk-launch") != nil || b.argv("xdg-open") != nil {
		t.Fatal("a launcher ran for a refused target")
	}
	// Surrounding whitespace is not part of the name.
	mustOpen(t, "  mousepad \n")
}

func TestOpenRespectsACancelledContextBeforeStarting(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Open(ctx, "https://example.org"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if b.argv("xdg-open") != nil {
		t.Fatal("started after cancel")
	}
}

// The chat resolves, asks, then starts: a Ctrl+C after the yes and before the
// start must still start nothing.
func TestStartRespectsACancelAfterResolving(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	ctx, cancel := context.WithCancel(context.Background())
	plan, err := Resolve(ctx, "https://example.org")
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := plan.Start(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	// Start returns on the cancel without waiting for the launcher, so one
	// that did start needs a moment to record itself.
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if b.argv("xdg-open") != nil {
			t.Fatal("started after cancel")
		}
	}
}

// xdg-open decides by content, so a desktop entry, a KDE link or a script
// saved under a harmless name is as dangerous as one named for what it is.
func TestFilesThatLookHarmlessButRunAreRefusedByContent(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	files := map[string]string{
		"entry.txt":   "[Desktop Entry]\nType=Application\nExec=touch ran\n",
		"padded.txt":  "# comment\n# more\n[Desktop Entry]\nExec=x\n",
		"kde.txt":     "[KDE Desktop Entry]\nExec=x\n",
		"action.txt":  "  \n[Desktop Action x]\nExec=x\n",
		"config.txt":  "# Config File\nExec=x\n",
		"link.kdelnk": "anything",
		"script.txt":  "#!/bin/sh\ntouch ran\n",
		"bom.txt":     "\ufeff[KDE Desktop Entry]\n",
		"spaced.txt":  "\n\n#!/bin/sh\n",
		"entry.TXT":   "[Desktop Entry]\n",
		"onebyte.dat": "#!",
		"late-in-256": strings.Repeat("a", 200) + "[Desktop Entry]",
	}
	for name, body := range files {
		os.WriteFile(filepath.Join(b.work, name), []byte(body), 0o644)
	}
	os.Symlink(filepath.Join(b.work, "entry.txt"), filepath.Join(b.work, "via-link.txt"))
	files["via-link.txt"] = ""
	for name := range files {
		_, err := Open(context.Background(), "./"+name)
		var ref *RefusedError
		if !errors.As(err, &ref) {
			t.Errorf("Open(%q) = %v, want RefusedError", name, err)
		}
	}
	// Ordinary text, including one that mentions the words after the part that
	// is read, is opened.
	os.WriteFile(filepath.Join(b.work, "plain.txt"), []byte("shopping\n"+strings.Repeat("x", 400)+"\nthe [Desktop Entry] is in the next chapter\n"), 0o644)
	os.WriteFile(filepath.Join(b.work, "empty.txt"), nil, 0o644)
	mustOpen(t, "./plain.txt")
	mustOpen(t, "./empty.txt")
}

func TestAnUnreadableFileIsRefused(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	b := newBox(t)
	b.runner("xdg-open")
	os.WriteFile(filepath.Join(b.work, "locked.txt"), []byte("hello"), 0o000)
	_, err := Open(context.Background(), "./locked.txt")
	var ref *RefusedError
	if !errors.As(err, &ref) || b.argv("xdg-open") != nil {
		t.Fatalf("err = %v, argv = %q", err, b.argv("xdg-open"))
	}
}

func TestMailtoThatAttachesAFileIsRefused(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	for _, bad := range []string{
		"mailto:a@example.org?attach=/etc/passwd",
		"mailto:a@example.org?subject=hi&ATTACH=/home/x/key",
		"mailto:a@example.org?Attachment=/etc/passwd",
		"mailto:?attach=%2Fetc%2Fpasswd",
		"mailto:a@example.org?subject=x;attach=/etc/passwd",
	} {
		_, err := Open(context.Background(), bad)
		var ref *RefusedError
		if !errors.As(err, &ref) {
			t.Errorf("Open(%q) = %v, want RefusedError", bad, err)
		}
	}
	if b.argv("xdg-open") != nil {
		t.Fatal("a mail link with an attachment reached xdg-open")
	}
	mustOpen(t, "mailto:a@example.org?subject=hello&body=hi")
}

func TestLauncherStdioIsDevNull(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	mustOpen(t, "https://example.org")
	pid := strconv.Itoa(b.pid("xdg-open"))
	for fd := 0; fd <= 2; fd++ {
		var link string
		var err error
		// The stub's child may still be between fork and exec on a loaded
		// machine; its descriptors are the launcher's from the first instant.
		for try := 0; try < 40; try++ {
			if link, err = os.Readlink("/proc/" + pid + "/fd/" + strconv.Itoa(fd)); err == nil && link == "/dev/null" {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if err != nil || link != "/dev/null" {
			t.Errorf("fd %d of the opened process %s = %q, %v; want /dev/null", fd, pid, link, err)
		}
	}
}

// The app inherits the launcher's stderr and writes to it after synapse is
// gone: with a pipe that is SIGPIPE and the app dies. Open runs in another
// process that exits at once; the child must still write and finish.
func TestAppSurvivesWritingToStderrAfterTheOpeningProcessExited(t *testing.T) {
	b := newBox(t)
	marker := filepath.Join(b.rec, "finished")
	b.stub("xdg-open", `(sleep 2; echo boom >&2; head -c 200000 /dev/zero >&2; echo ok > "`+marker+`") >/dev/null &`)
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperOpenAndExit$")
	cmd.Env = append(os.Environ(), "LAUNCH_HELPER_TARGET=https://example.org")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("helper: %v\n%s", err, out)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the app died or blocked on stderr after the opening process exited")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestHelperOpenAndExit is the other process of the test above: it opens its
// target and returns, ending the process. It does nothing in a normal run.
func TestHelperOpenAndExit(t *testing.T) {
	target := os.Getenv("LAUNCH_HELPER_TARGET")
	if target == "" {
		t.Skip("only run as a helper process")
	}
	Grace = 300 * time.Millisecond
	if _, err := Open(context.Background(), target); err != nil {
		t.Fatal(err)
	}
}

func TestCancelDuringTheGraceEndsTheWaitButNotTheLauncher(t *testing.T) {
	b := newBox(t)
	b.stub("xdg-open", `echo $$ >> "$SYNAPSE_STUB_REC/xdg-open.pid"; exec sleep 300`)
	old := Grace
	Grace = 10 * time.Second
	t.Cleanup(func() { Grace = old })
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(150 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := Open(ctx, "https://example.org")
	if !errors.Is(err, context.Canceled) || time.Since(start) > 3*time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(start))
	}
	if !alive(b.pid("xdg-open")) {
		t.Fatal("the launcher was killed by the cancel")
	}
}

// A bare word is an app before it is a file, so a folder in the working
// directory cannot hijack "open firefox"; with no such app it is a file.
func TestBareWordIsAnAppBeforeAFile(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.runner("xdg-open")
	b.sys("ff.desktop", "Name=Firefox\nExec=firefox %u\n")
	os.Mkdir(filepath.Join(b.work, "firefox"), 0o755)
	os.WriteFile(filepath.Join(b.work, "report"), []byte("x"), 0o644)
	if r := mustOpen(t, "firefox"); r.Kind != "app" {
		t.Fatalf("got %+v, want the app", r)
	}
	if r := mustOpen(t, "./firefox"); r.Kind != "folder" {
		t.Fatalf("got %+v, want the folder for ./firefox", r)
	}
	if r := mustOpen(t, "report"); r.Kind != "file" {
		t.Fatalf("got %+v, want the file when no app is named report", r)
	}
}

// "passwd/.." is an error to the kernel (a file has no parent entry), and
// cleaning it to "/etc" before looking would hide that and open the directory.
func TestPathThroughAFileIsNotCleanedIntoItsParent(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	os.WriteFile(filepath.Join(b.work, "plain.txt"), []byte("x"), 0o644)
	for _, target := range []string{"plain.txt/..", "./plain.txt/../plain.txt", filepath.Join(b.work, "plain.txt") + "/.."} {
		_, err := Open(context.Background(), target)
		var nf *NotFoundError
		if !errors.As(err, &nf) {
			t.Errorf("Open(%q) = %v, want NotFoundError", target, err)
		}
	}
	if b.argv("xdg-open") != nil {
		t.Fatalf("xdg-open ran: %q", b.argv("xdg-open"))
	}
}

func TestProgramsAndScriptsAreRefusedByContentAndExtension(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	files := map[string]string{
		"a.txt":      "\x7fELF\x02\x01\x01",
		"b.txt":      "MZ\x90\x00",
		"c.txt":      "# KDE Config File\n[Desktop Entry]\n",
		"prog.jar":   "x",
		"PROG.EXE":   "x",
		"setup.msi":  "x",
		"go.bat":     "x",
		"go.cmd":     "x",
		"go.com":     "x",
		"X.AppImage": "x",
		"inst.run":   "x",
		"s.sh":       "echo",
		"s.py":       "print()",
		"s.pl":       "1;",
	}
	for name, body := range files {
		os.WriteFile(filepath.Join(b.work, name), []byte(body), 0o644)
		_, err := Open(context.Background(), "./"+name)
		var ref *RefusedError
		if !errors.As(err, &ref) {
			t.Errorf("Open(%q) = %v, want RefusedError", name, err)
		}
	}
	os.WriteFile(filepath.Join(b.work, "MZ-notes.txt"), []byte("hello MZ"), 0o644)
	mustOpen(t, "./MZ-notes.txt")
}

// Only an exact app match beats a file of the same name; a viewer whose
// keywords say "pdf" must not take over the pdf in front of the person.
func TestWordMatchDoesNotBeatAnExistingFile(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.runner("xdg-open")
	b.sys("viewer.desktop", "Name=Viewer\nKeywords=pdf;document;\nExec=viewer %f\n")
	os.WriteFile(filepath.Join(b.work, "document.pdf"), []byte("%PDF"), 0o644)
	r := mustOpen(t, "document.pdf")
	want := filepath.Join(b.work, "document.pdf")
	if r.Kind != "file" || b.argv("xdg-open")[0] != want || b.argv("gtk-launch") != nil {
		t.Fatalf("got %+v, xdg-open %q, gtk-launch %q; want the file", r, b.argv("xdg-open"), b.argv("gtk-launch"))
	}
	// With no such file, the same words do find the viewer.
	os.Remove(want)
	if r := mustOpen(t, "pdf document"); r.Kind != "app" {
		t.Fatalf("got %+v, want the app", r)
	}
}

func TestMailtoAllowsOnlyTheMessageFields(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	for _, ok := range []string{
		"mailto:a@example.org", "mailto:a@example.org?subject=hi&body=x%20y", "mailto:?to=a@example.org&CC=b@example.org&Bcc=c",
		"mailto:a@example.org?subject=a;body=b", "mailto:a@example.org?%53ubject=x",
	} {
		if _, err := Open(context.Background(), ok); err != nil {
			t.Errorf("Open(%q) = %v, want it opened", ok, err)
		}
	}
	os.Remove(filepath.Join(b.rec, "xdg-open.argv"))
	for _, bad := range []string{
		"mailto:a@example.org?subject=x;att%61ch=/etc/passwd",
		"mailto:a@example.org?%20attach=/etc/passwd",
		"mailto:a@example.org?attach=/etc/passwd",
		"mailto:a@example.org?x-attach=/etc/passwd",
		"mailto:a@example.org?in-reply-to=x",
		"mailto:a@example.org?subject=ok&%41TTACH=/x",
		"mailto:a@example.org?attach",
		"mailto:a@example.org?%zz=1",
		"mailto:a@example.org?subject=hi#&attach=/etc/passwd",
		"mailto:a@example.org?subject=hi#attach=/etc/passwd",
		"mailto:a@example.org#?attach=/etc/passwd",
		"mailto:a@example.org?subject=x?attach=/etc/passwd",
	} {
		_, err := Open(context.Background(), bad)
		var ref *RefusedError
		if !errors.As(err, &ref) {
			t.Errorf("Open(%q) = %v, want RefusedError", bad, err)
		}
	}
	if b.argv("xdg-open") != nil {
		t.Fatalf("a refused mail link reached xdg-open: %q", b.argv("xdg-open"))
	}
}

// The chat is long-lived: an app installed after the index was first read is
// found without a restart, both by the directory change and by the re-read
// when a lookup finds nothing.
func TestAppInstalledAfterTheFirstLookupIsFound(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.sys("one.desktop", "Name=One\nExec=one\n")
	mustOpen(t, "one")
	if _, err := Open(context.Background(), "gimp"); err == nil {
		t.Fatal("gimp is not installed yet")
	}
	b.sys("gimp.desktop", "Name=GIMP\nExec=gimp %U\n")
	if r := mustOpen(t, "gimp"); r.Name != "GIMP" {
		t.Fatalf("got %+v", r)
	}
}

func TestIndexNoticesAChangedDirectory(t *testing.T) {
	b := newBox(t)
	p := b.sys("one.desktop", "Name=One\nExec=one\n")
	if len(Index()) != 1 {
		t.Fatal("setup")
	}
	b.sys("two.desktop", "Name=Two\nExec=two\n")
	// Put the directory's mtime clearly in the future so the test does not
	// depend on the file system's timestamp granularity.
	future := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Dir(p), future, future)
	if got := Index(); len(got) != 2 {
		t.Fatalf("index has %d entries after the directory changed, want 2", len(got))
	}
}

// A folder is shown in the file manager, so a name that would be refused on a
// file (github.com, tools.sh) does not stop it opening; a file so named still is.
func TestFolderNamedLikeARunnableFileOpens(t *testing.T) {
	b := newBox(t)
	b.runner("xdg-open")
	dir := filepath.Join(b.work, "github.com")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := mustOpen(t, "./github.com")
	if r.Kind != "folder" {
		t.Errorf("Open(./github.com) kind = %q, want folder", r.Kind)
	}
	if got := b.argv("xdg-open"); len(got) != 1 || got[0] != dir {
		t.Errorf("xdg-open argv = %q, want [%s]", got, dir)
	}
	os.Remove(filepath.Join(b.rec, "xdg-open.argv"))
	os.WriteFile(filepath.Join(b.work, "run.com"), []byte("x"), 0o644)
	var ref *RefusedError
	if _, err := Open(context.Background(), "./run.com"); !errors.As(err, &ref) {
		t.Errorf("Open(./run.com) = %v, want RefusedError", err)
	}
	if b.argv("xdg-open") != nil {
		t.Errorf("a .com file reached xdg-open")
	}
}
