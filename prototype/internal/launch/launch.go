// Package launch opens an application, a file, a folder or a web address for
// the person at the screen, and leaves it running on its own.
//
// It adopts what the desktop already has instead of building a launcher: an
// installed app is found in the XDG desktop entries and started with
// gtk-launch or gio, and a file, folder or URL goes to xdg-open. What it adds
// is what a chat needs around them: a target is checked before anything starts
// (no option can be smuggled in, no shell is involved, nothing that would
// execute code is opened), and the launched process is detached, so the step
// timeout does not apply and the app outlives synapse.
//
// Opening changes nothing on disk, which is why the caller needs no
// confirmation and no undo for it (D54).
package launch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// Grace is how long a started launcher is watched for an immediate failure. A
// launcher that fails (no handler, bad entry) does so at once; one that is
// still running after Grace, or has exited 0, counts as launched. A variable so
// tests can shorten it.
var Grace = 1500 * time.Millisecond

// maxTargetLen bounds a target; no real app name, path or URL is longer.
const maxTargetLen = 2048

// Result says what was opened.
type Result struct {
	// Kind is "app", "file", "folder" or "url".
	Kind string
	// Name is what to tell the person: the app's name, the path, or the URL.
	Name string
}

// ErrNoDisplay is returned when there is no graphical session to open into.
var ErrNoDisplay = errors.New("there is no display to open anything on")

// NotFoundError: nothing matches the target.
type NotFoundError struct {
	Target string
	// Path is true when the target was read as a path.
	Path bool
}

func (e *NotFoundError) Error() string {
	if e.Path {
		return fmt.Sprintf("there is no file or folder %q", e.Target)
	}
	return fmt.Sprintf("no installed application matches %q", e.Target)
}

// RefusedError: the target is one that is never opened, with the reason.
type RefusedError struct {
	Target string
	Reason string
}

func (e *RefusedError) Error() string {
	return fmt.Sprintf("will not open %q: %s", e.Target, e.Reason)
}

// AmbiguousError: several applications match; Candidates are their names.
type AmbiguousError struct {
	Target     string
	Candidates []string
}

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("%q matches more than one application: %s", e.Target, strings.Join(e.Candidates, ", "))
}

// LaunchFailedError: the launcher ran and failed.
type LaunchFailedError struct {
	Target   string
	Launcher string
	// Stderr is the end of what the launcher printed.
	Stderr string
	Err    error
}

func (e *LaunchFailedError) Error() string {
	msg := fmt.Sprintf("%s could not open %q", e.Launcher, e.Target)
	if e.Stderr != "" {
		return msg + ": " + e.Stderr
	}
	if e.Err != nil {
		return msg + ": " + e.Err.Error()
	}
	return msg
}

func (e *LaunchFailedError) Unwrap() error { return e.Err }

// NoLauncherError: the program needed to open this is not installed.
type NoLauncherError struct {
	// Programs are the executables looked for, Package says what provides them.
	Programs []string
	Package  string
}

func (e *NoLauncherError) Error() string {
	return fmt.Sprintf("cannot open anything: %s not found (install %s)", strings.Join(e.Programs, " or "), e.Package)
}

// Open opens target, which is an application name, a file or folder path, or a
// web address (http, https, mailto). It returns once the launcher has started
// and has not failed at once; the opened program keeps running.
func Open(ctx context.Context, target string) (Result, error) {
	target = strings.TrimSpace(target)
	if err := checkTarget(target); err != nil {
		return Result{}, err
	}
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return Result{}, ErrNoDisplay
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	if scheme := schemeOf(target); scheme != "" {
		switch scheme {
		case "http", "https", "mailto":
			if err := checkURL(target, scheme); err != nil {
				return Result{}, err
			}
			return openWithXDG(target, "url", target)
		case "file":
			path, err := pathFromFileURL(target)
			if err != nil {
				return Result{}, err
			}
			return openPath(target, path)
		default:
			// A file literally named "a:b" is still a path.
			if _, err := os.Lstat(target); err != nil {
				return Result{}, &RefusedError{Target: target, Reason: "only web addresses (http, https) and mailto links can be opened, not " + scheme + ":"}
			}
		}
	}
	if looksLikePath(target) {
		return openPath(target, target)
	}
	if strings.HasPrefix(target, "-") {
		return Result{}, &RefusedError{Target: target, Reason: "a name cannot start with \"-\""}
	}
	return openApp(target)
}

// checkTarget refuses what cannot be a name, path or address.
func checkTarget(t string) error {
	if t == "" {
		return &RefusedError{Target: t, Reason: "nothing to open was named"}
	}
	if len(t) > maxTargetLen {
		return &RefusedError{Target: t[:64] + "...", Reason: "it is too long"}
	}
	for _, r := range t {
		if r == 0 || unicode.IsControl(r) {
			return &RefusedError{Target: t, Reason: "it contains a control character"}
		}
	}
	return nil
}

var schemeRE = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*):`)

func schemeOf(t string) string {
	m := schemeRE.FindStringSubmatch(t)
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1])
}

func checkURL(t, scheme string) error {
	u, err := url.Parse(t)
	if err != nil {
		return &RefusedError{Target: t, Reason: "it is not a valid address"}
	}
	if scheme != "mailto" && u.Hostname() == "" {
		return &RefusedError{Target: t, Reason: "the address has no host"}
	}
	return nil
}

func pathFromFileURL(t string) (string, error) {
	u, err := url.Parse(t)
	if err != nil || (u.Host != "" && u.Host != "localhost") || u.Path == "" {
		return "", &RefusedError{Target: t, Reason: "only local file: addresses can be opened"}
	}
	return u.Path, nil
}

// looksLikePath reports whether t names a file system location rather than an
// app: it has a separator, starts like a path, or exists in the working
// directory.
func looksLikePath(t string) bool {
	if t == "~" || strings.HasPrefix(t, "~/") || strings.Contains(t, "/") {
		return true
	}
	_, err := os.Lstat(t)
	return err == nil
}

// openPath opens a file or folder. shown is the target as the person wrote it.
func openPath(shown, raw string) (Result, error) {
	path, err := absPath(raw)
	if err != nil {
		return Result{}, &NotFoundError{Target: shown, Path: true}
	}
	fi, err := os.Stat(path)
	if err != nil {
		return Result{}, &NotFoundError{Target: shown, Path: true}
	}
	// xdg-open can run a program: an executable file, or a .desktop entry,
	// which launches whatever its Exec says. Neither is something a chat
	// request to "open" should start, so both are refused, and the check
	// follows symlinks because xdg-open does.
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Result{}, &NotFoundError{Target: shown, Path: true}
	}
	for _, p := range []string{path, real} {
		if strings.HasSuffix(strings.ToLower(p), ".desktop") {
			return Result{}, &RefusedError{Target: shown, Reason: "a .desktop file can start a program"}
		}
	}
	kind := "file"
	switch {
	case fi.IsDir():
		kind = "folder"
	case !fi.Mode().IsRegular():
		return Result{}, &RefusedError{Target: shown, Reason: "it is not a regular file or folder"}
	case fi.Mode()&0o111 != 0:
		return Result{}, &RefusedError{Target: shown, Reason: "it is a program, and opening it would run it"}
	}
	return openWithXDG(path, kind, path)
}

// absPath resolves ~ and relative paths. The result starts with "/", so a
// launcher can never read it as an option.
func absPath(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return filepath.Abs(p)
}

func openWithXDG(arg, kind, name string) (Result, error) {
	bin, err := exec.LookPath("xdg-open")
	if err != nil {
		return Result{}, &NoLauncherError{Programs: []string{"xdg-open"}, Package: "xdg-utils"}
	}
	if err := start(bin, []string{arg}, arg, "xdg-open"); err != nil {
		return Result{}, err
	}
	return Result{Kind: kind, Name: name}, nil
}

// openApp finds an installed application by name and starts it.
func openApp(target string) (Result, error) {
	matches := Match(Index(), target)
	switch len(matches) {
	case 0:
		return Result{}, &NotFoundError{Target: target}
	case 1:
	default:
		names := make([]string, 0, len(matches))
		for _, m := range matches {
			names = append(names, m.Name)
		}
		return Result{}, &AmbiguousError{Target: target, Candidates: names}
	}
	e := matches[0]
	if gtk, err := exec.LookPath("gtk-launch"); err == nil {
		if err := start(gtk, []string{e.ID}, e.Name, "gtk-launch"); err != nil {
			return Result{}, err
		}
		return Result{Kind: "app", Name: e.Name}, nil
	}
	if gio, err := exec.LookPath("gio"); err == nil {
		// The path is absolute (it is under a data directory), never an option.
		argv := []string{gio, "launch", e.Path}
		if err := start(argv[0], argv[1:], e.Name, "gio launch"); err != nil {
			return Result{}, err
		}
		return Result{Kind: "app", Name: e.Name}, nil
	}
	return Result{}, &NoLauncherError{Programs: []string{"gtk-launch", "gio"}, Package: "libgtk-3-bin or libglib2.0-bin"}
}

// stderrTail is how much of a failed launcher's output is reported.
const stderrTail = 1024

// start runs bin with args fully detached and waits up to Grace for it to
// fail. It never goes through a shell: args are argv. The launcher gets its
// own session (a closed terminal or a Ctrl+C does not reach it), no stdin, no
// stdout, and a stderr that is a file, not a pipe, so waiting on the launcher
// can never block on an app that inherited the descriptor.
func start(bin string, args []string, shown, label string) error {
	errf, err := os.CreateTemp("", "synapse-launch-*")
	if err != nil {
		return &LaunchFailedError{Target: shown, Launcher: label, Err: err}
	}
	// Unlinked at once: the child and this process hold it open, nothing is
	// left behind whichever of them ends first.
	os.Remove(errf.Name())

	cmd := exec.Command(bin, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, errf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		errf.Close()
		return &LaunchFailedError{Target: shown, Launcher: label, Err: err}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }() // reaps it, whenever it ends

	select {
	case werr := <-done:
		defer errf.Close()
		if werr == nil {
			return nil
		}
		return &LaunchFailedError{Target: shown, Launcher: label, Stderr: readTail(errf), Err: werr}
	case <-time.After(Grace):
		go func() { <-done; errf.Close() }()
		return nil
	}
}

// readTail returns the last stderrTail bytes of f, trimmed and with control
// characters replaced, since it will be shown to a person and to the model.
func readTail(f *os.File) string {
	fi, err := f.Stat()
	if err != nil || fi.Size() == 0 {
		return ""
	}
	size := fi.Size()
	off := int64(0)
	if size > stderrTail {
		off = size - stderrTail
	}
	buf, _ := io.ReadAll(io.NewSectionReader(f, off, size-off))
	s := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, string(buf))
	return strings.Join(strings.Fields(s), " ")
}
