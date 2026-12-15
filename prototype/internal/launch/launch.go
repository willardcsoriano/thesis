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
// What the launcher then runs is not decided here: it finds its own programs
// on PATH, and the user's MIME handlers, desktop entries and D-Bus services can
// redirect it, all of which the model can write. So nothing starts without a
// person's yes: Resolve returns the exact command, the caller shows it and
// asks, and only then does Plan.Start run it (D54). Open, which skips the
// asking, is for tests and tools, never the chat.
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
	// Err is why it failed, such as its exit status.
	Err error
}

func (e *LaunchFailedError) Error() string {
	msg := fmt.Sprintf("%s could not open %q", e.Launcher, e.Target)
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

// Plan is an open that has been checked and resolved but not started: the
// exact command that Start runs. It exists so the command can be shown to a
// person, and approved, before anything starts (D54): what the launcher then
// does is decided by programs and settings this package does not control.
type Plan struct {
	Result
	argv  []string
	label string // the launcher as named in errors: "xdg-open", "gtk-launch", "gio launch"
	shown string // the target as named in errors
}

// Command is the command Start runs, launcher path first.
func (p Plan) Command() []string { return append([]string(nil), p.argv...) }

// Start runs the plan's command detached and waits up to Grace for it to fail.
func (p Plan) Start(ctx context.Context) (Result, error) {
	if len(p.argv) == 0 {
		return Result{}, errors.New("launch: empty plan")
	}
	if err := start(ctx, p.argv[0], p.argv[1:], p.shown, p.label); err != nil {
		return Result{}, err
	}
	return p.Result, nil
}

// Open resolves target and starts it at once, without asking anyone. The
// chat never calls it; it asks first (Resolve, then Plan.Start).
func Open(ctx context.Context, target string) (Result, error) {
	p, err := Resolve(ctx, target)
	if err != nil {
		return Result{}, err
	}
	return p.Start(ctx)
}

// Resolve checks target, which is an application name, a file or folder path,
// or a web address (http, https, mailto), and returns the command that would
// open it. Nothing is started.
func Resolve(ctx context.Context, target string) (Plan, error) {
	target = strings.TrimSpace(target)
	if err := checkTarget(target); err != nil {
		return Plan{}, err
	}
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return Plan{}, ErrNoDisplay
	}
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}

	if scheme := schemeOf(target); scheme != "" {
		switch scheme {
		case "http", "https", "mailto":
			if err := checkURL(target, scheme); err != nil {
				return Plan{}, err
			}
			return openWithXDG(target, "url", target)
		case "file":
			path, err := pathFromFileURL(target)
			if err != nil {
				return Plan{}, err
			}
			return openPath(target, path)
		default:
			// A file literally named "a:b" is still a path.
			if _, err := os.Lstat(target); err != nil {
				return Plan{}, &RefusedError{Target: target, Reason: "only web addresses (http, https) and mailto links can be opened, not " + scheme + ":"}
			}
		}
	}
	if looksLikePath(target) {
		return openPath(target, target)
	}
	// A bare word is an app first: "firefox" must not open a folder that
	// happens to be called firefox in the working directory. But only an exact
	// app match wins over a file: "document.pdf" is the file in front of the
	// person, not a viewer whose keywords happen to say pdf. With no app at all
	// it is tried as a file or folder there.
	if !strings.HasPrefix(target, "-") {
		hits, exact := lookupApp(target)
		if len(hits) > 0 && !exact {
			if _, err := os.Lstat(target); err == nil {
				return openPath(target, target)
			}
		}
		plan, err := openApp(target, hits)
		var nf *NotFoundError
		if !errors.As(err, &nf) || nf.Path {
			return plan, err
		}
	}
	if _, err := os.Lstat(target); err == nil {
		return openPath(target, target)
	}
	if strings.HasPrefix(target, "-") {
		return Plan{}, &RefusedError{Target: target, Reason: "a name cannot start with \"-\""}
	}
	return Plan{}, &NotFoundError{Target: target}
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
	if scheme == "mailto" {
		// A client that splits the text after ? on & without treating # or a
		// second ? as special reads fields the parsed query does not show
		// (mailto:a@b?subject=x#&attach=/etc/passwd), so neither is allowed.
		if strings.Contains(t, "#") || strings.Contains(u.RawQuery, "?") {
			return &RefusedError{Target: t, Reason: "a mail link may not contain # or a second ?"}
		}
		return checkMailto(t, u.RawQuery)
	}
	return nil
}

// mailtoFields are the header fields a mail link may set. Anything else, such as
// attach, is refused: mail clients act on more than these (they attach the
// file a link names), so an allow-list, not a list of bad names, which an
// encoding or a stray character gets around.
var mailtoFields = map[string]bool{"to": true, "cc": true, "bcc": true, "subject": true, "body": true}

func checkMailto(t, rawQuery string) error {
	// Both & and ; separate fields in the wild, so both split here.
	for _, pair := range strings.FieldsFunc(rawQuery, func(r rune) bool { return r == '&' || r == ';' }) {
		key, _, _ := strings.Cut(pair, "=")
		name, err := url.QueryUnescape(key)
		if err != nil {
			return &RefusedError{Target: t, Reason: "the mail link is not valid"}
		}
		if !mailtoFields[strings.ToLower(strings.TrimSpace(name))] {
			return &RefusedError{Target: t, Reason: "a mail link may set only to, cc, bcc, subject and body"}
		}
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
// app: it is "~" or has a separator (which covers ~/, ./ and ../). A bare word
// is not, whatever the working directory holds.
func looksLikePath(t string) bool {
	return t == "~" || strings.Contains(t, "/")
}

// openPath opens a file or folder. shown is the target as the person wrote it.
func openPath(shown, raw string) (Plan, error) {
	// The path as written is checked first, uncleaned: the kernel fails
	// "file/.." with ENOTDIR, which cleaning it to the parent directory would
	// hide, and the cleaned form is what the launcher gets.
	asGiven, err := joinAsGiven(raw)
	if err != nil {
		return Plan{}, &NotFoundError{Target: shown, Path: true}
	}
	if _, err := os.Stat(asGiven); err != nil {
		return Plan{}, &NotFoundError{Target: shown, Path: true}
	}
	path, err := absPath(raw)
	if err != nil {
		return Plan{}, &NotFoundError{Target: shown, Path: true}
	}
	fi, err := os.Stat(path)
	if err != nil {
		return Plan{}, &NotFoundError{Target: shown, Path: true}
	}
	// xdg-open can run a program: an executable file, or a .desktop entry,
	// which launches whatever its Exec says. Neither is something a chat
	// request to "open" should start, so both are refused, and the check
	// follows symlinks because xdg-open does.
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Plan{}, &NotFoundError{Target: shown, Path: true}
	}
	// A folder is shown in the file manager whatever its name, so the name
	// check applies to files only: a folder called github.com is fine.
	if !fi.IsDir() {
		for _, p := range []string{path, real} {
			if reason := runnableName(p); reason != "" {
				return Plan{}, &RefusedError{Target: shown, Reason: reason}
			}
		}
	}
	kind := "file"
	switch {
	case fi.IsDir():
		kind = "folder"
	case !fi.Mode().IsRegular():
		return Plan{}, &RefusedError{Target: shown, Reason: "it is not a regular file or folder"}
	case fi.Mode()&0o111 != 0:
		return Plan{}, &RefusedError{Target: shown, Reason: "it is a program, and opening it would run it"}
	default:
		if reason := runnableContent(real); reason != "" {
			return Plan{}, &RefusedError{Target: shown, Reason: reason}
		}
	}
	return openWithXDG(path, kind, path)
}

// sniffLen is how much of a file is read to see what it is.
const sniffLen = 256

// runnableContent reports why a file must not be handed to xdg-open although
// its name and mode look harmless, or "" when it may be. xdg-open decides by
// content, so a desktop entry or a script saved as notes.txt would still run.
// A file that cannot be read is refused: unknown is not safe.
func runnableContent(path string) string {
	if reason := runnableName(path); reason != "" {
		return reason
	}
	f, err := os.Open(path)
	if err != nil {
		return "it could not be read to check that it is safe to open"
	}
	defer f.Close()
	buf := make([]byte, sniffLen)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "it could not be read to check that it is safe to open"
	}
	head := string(buf[:n])
	if strings.Contains(head, "[Desktop Entry]") {
		return "it is a desktop entry, which can start a program"
	}
	lead := strings.TrimLeft(strings.TrimPrefix(head, "\ufeff"), " \t\r\n")
	// Programs, which a handler or the desktop may run: ELF and PE headers.
	if strings.HasPrefix(head, "\x7fELF") || strings.HasPrefix(head, "MZ") {
		return "it is a program, and opening it could run it"
	}
	for _, p := range []string{"[KDE Desktop Entry]", "[Desktop Action", "# Config File", "# KDE Config File"} {
		if strings.HasPrefix(lead, p) {
			return "it is a desktop entry, which can start a program"
		}
	}
	if strings.HasPrefix(head, "#!") || strings.HasPrefix(lead, "#!") {
		return "it is a script, and opening it could run it"
	}
	return ""
}

// runnableExt are file name endings whose usual handler runs the file. This
// and runnableContent are a deny-list, not a guarantee: a handler chosen by
// MIME type for some other type is outside what they can see (D54).
var runnableExt = []string{
	".desktop", ".kdelnk", ".jar", ".exe", ".msi", ".bat", ".cmd", ".com",
	".appimage", ".run", ".sh", ".py", ".pl",
}

// runnableName reports why a file name alone says xdg-open could run the file.
func runnableName(path string) string {
	lower := strings.ToLower(path)
	for _, ext := range runnableExt {
		if strings.HasSuffix(lower, ext) {
			return "a " + ext + " file can start a program"
		}
	}
	return ""
}

// joinAsGiven makes raw absolute without cleaning it: ~ is the home
// directory, a relative path is under the working directory.
func joinAsGiven(raw string) (string, error) {
	switch {
	case raw == "~" || strings.HasPrefix(raw, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return home + strings.TrimPrefix(raw, "~"), nil
	case filepath.IsAbs(raw):
		return raw, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return wd + "/" + raw, nil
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

func openWithXDG(arg, kind, name string) (Plan, error) {
	bin, err := exec.LookPath("xdg-open")
	if err != nil {
		return Plan{}, &NoLauncherError{Programs: []string{"xdg-open"}, Package: "xdg-utils"}
	}
	return Plan{Result: Result{Kind: kind, Name: name}, argv: []string{bin, arg}, label: "xdg-open", shown: arg}, nil
}

// lookupApp matches target against the installed apps. When nothing matches,
// the index is read again once: an app installed since it was cached (the chat
// is long-lived) is found without a restart.
func lookupApp(target string) (hits []Entry, exact bool) {
	if hits, exact = matchTier(Index(), target); len(hits) > 0 {
		return hits, exact
	}
	return matchTier(reloadIndex(), target)
}

// openApp plans the start of the one application among matches.
func openApp(target string, matches []Entry) (Plan, error) {
	switch len(matches) {
	case 0:
		return Plan{}, &NotFoundError{Target: target}
	case 1:
	default:
		names := make([]string, 0, len(matches))
		for _, m := range matches {
			names = append(names, m.Name)
		}
		return Plan{}, &AmbiguousError{Target: target, Candidates: names}
	}
	e := matches[0]
	res := Result{Kind: "app", Name: e.Name}
	if gtk, err := exec.LookPath("gtk-launch"); err == nil {
		return Plan{Result: res, argv: []string{gtk, e.ID}, label: "gtk-launch", shown: e.Name}, nil
	}
	if gio, err := exec.LookPath("gio"); err == nil {
		// The path is absolute (it is under a data directory), never an option.
		return Plan{Result: res, argv: []string{gio, "launch", e.Path}, label: "gio launch", shown: e.Name}, nil
	}
	return Plan{}, &NoLauncherError{Programs: []string{"gtk-launch", "gio"}, Package: "libgtk-3-bin or libglib2.0-bin"}
}

// start runs bin with args fully detached and waits up to Grace for it to
// fail. It never goes through a shell: args are argv. The launcher gets its
// own session (a closed terminal or a Ctrl+C does not reach it) and no stdin,
// stdout or stderr: all three are /dev/null. The app inherits them, and any
// pipe or file given as stderr would either fill, or kill the app with SIGPIPE
// the first time it wrote after synapse had gone. A launcher that fails is
// reported by name and exit status.
//
// A cancelled ctx ends the wait, not the launcher: what was started stays
// started, and the error is ctx.Err().
func start(ctx context.Context, bin string, args []string, shown, label string) error {
	cmd := exec.Command(bin, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// A Ctrl+C between the yes and here takes the yes back: nothing starts.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return &LaunchFailedError{Target: shown, Launcher: label, Err: err}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }() // reaps it, whenever it ends

	select {
	case werr := <-done:
		if werr == nil {
			return nil
		}
		return &LaunchFailedError{Target: shown, Launcher: label, Err: werr}
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(Grace):
		return nil
	}
}
