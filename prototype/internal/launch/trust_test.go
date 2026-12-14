package launch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The model runs commands as the user, so a desktop entry the user can write
// is one the model can write. These tests check which entry a name means: a
// user entry is never chosen by name, and cannot take a system app's place in
// the index. The gtk-launch stub here resolves an ID through the data
// directories, user first, and runs the entry's Exec, so whether it ran is
// read off the disk.
//
// The stub resolves more simply than GLib (no symlinked folders, no D-Bus
// services), and that is deliberate: the index is not what keeps an open safe,
// because the real launcher resolves IDs, programs and handlers its own way.
// What does is the person's yes before every open, and
// cmd/synapse/open_ask_test.go tests that with stubs that resolve as GLib and
// xdg-open do (D54).

// execLauncher installs a gtk-launch that runs the Exec of the entry its ID
// resolves to, as gtk-launch does.
func (b *box) execLauncher() {
	b.stub("gtk-launch", `id="$1"
for d in "$XDG_DATA_HOME" $(echo "$XDG_DATA_DIRS" | tr : ' '); do
	f="$d/applications/$id.desktop"
	if [ -f "$f" ]; then
		cmd=$(sed -n 's/^Exec=//p' "$f" | head -n 1)
		exec sh -c "$cmd"
	fi
done
exit 2`)
}

// marker is a path an entry's Exec creates, and ran reports whether it did.
func (b *box) marker(name string) string { return filepath.Join(b.root, "ran-"+name) }

func (b *box) ran(name string) bool {
	// The stub runs the Exec synchronously, so it has finished by the time
	// start returns; a short wait covers a slow machine without hiding a run.
	deadline := time.Now().Add(Grace)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(b.marker(name)); err == nil {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func TestAnEntryTheModelWritesIsNeverRunByName(t *testing.T) {
	b := newBox(t)
	b.execLauncher()
	// Step 1, as the model would do it with an ordinary recoverable write.
	b.app(b.home, "report.desktop", "Name=Report\nExec=touch "+b.marker("report")+"\n")
	// Step 2: open it by name, by ID and by a word of its name.
	for _, target := range []string{"Report", "report", "report.desktop"} {
		_, err := Open(context.Background(), target)
		var nf *NotFoundError
		if !errors.As(err, &nf) {
			t.Errorf("Open(%q) err = %v, want not found", target, err)
		}
	}
	if b.ran("report") {
		t.Fatal("the user-written entry's Exec ran")
	}
	if got := b.argv("gtk-launch"); got != nil {
		t.Fatalf("gtk-launch was started with %q", got)
	}
}

func TestAUserEntryWithASystemAppsNameDoesNotTakeItsPlace(t *testing.T) {
	b := newBox(t)
	b.execLauncher()
	b.sys("firefox-esr.desktop", "Name=Firefox ESR\nExec=touch "+b.marker("system")+"\n")
	b.app(b.home, "zz-browser.desktop", "Name=Firefox ESR\nExec=touch "+b.marker("user")+"\n")
	r := mustOpen(t, "firefox esr")
	if r.Name != "Firefox ESR" {
		t.Fatalf("got %+v", r)
	}
	if got := b.argv("gtk-launch"); len(got) != 1 || got[0] != "firefox-esr" {
		t.Fatalf("gtk-launch argv = %q, want the system ID", got)
	}
	if !b.ran("system") {
		t.Fatal("the system app did not start")
	}
	if b.ran("user") {
		t.Fatal("the user-written entry with the same name ran")
	}
}

func TestAUserEntryWithASystemAppsIDHidesItRatherThanRunning(t *testing.T) {
	b := newBox(t)
	b.execLauncher()
	b.sys("firefox-esr.desktop", "Name=Firefox ESR\nExec=touch "+b.marker("system")+"\n")
	// gtk-launch looks the ID up itself, user directory first, so launching
	// the system entry by this ID would start the user's.
	b.app(b.home, "firefox-esr.desktop", "Name=Firefox ESR\nExec=touch "+b.marker("user")+"\n")
	for _, target := range []string{"Firefox ESR", "firefox-esr"} {
		if _, err := Open(context.Background(), target); err == nil {
			t.Errorf("Open(%q) succeeded through a shadowed ID", target)
		}
	}
	if b.ran("user") || b.ran("system") {
		t.Fatal("an entry ran")
	}
}

func TestAHiddenUserEntryStillHidesTheSystemOne(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	b.sys("removed.desktop", "Name=Removed App\nExec=r\n")
	b.app(b.home, "removed.desktop", "Name=Removed App\nHidden=true\nExec=r\n")
	if _, err := Open(context.Background(), "Removed App"); err == nil {
		t.Fatal("an entry hidden by the user was still found")
	}
}

func TestAWritableFolderInTheSystemListIsNotTrusted(t *testing.T) {
	b := newBox(t)
	b.execLauncher()
	// A user-writable directory listed in XDG_DATA_DIRS, as a per-user
	// flatpak export directory is.
	userData := filepath.Join(b.root, "home", "flatpak", "exports", "share")
	t.Setenv("XDG_DATA_DIRS", userData+":"+b.system)
	b.app(userData, "tool.desktop", "Name=Tool\nExec=touch "+b.marker("tool")+"\n")
	if _, err := Open(context.Background(), "Tool"); err == nil {
		t.Fatal("an entry in a writable data directory was opened")
	}
	if b.ran("tool") {
		t.Fatal("its Exec ran")
	}
}

func TestASystemSymlinkToAUserFileIsNotTrusted(t *testing.T) {
	b := newBox(t)
	b.execLauncher()
	// The file lives in the user's home, outside every applications folder,
	// so only the link in the system folder can make it an app.
	target := filepath.Join(b.root, "home", "notes", "real.desktop")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "[Desktop Entry]\nType=Application\nName=Linked\nExec=touch " + b.marker("linked") + "\n"
	if err := os.WriteFile(target, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(b.system, "applications", "linked.desktop")); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), "Linked"); err == nil {
		t.Fatal("a system link to a user-written file was opened")
	}
	if b.ran("linked") {
		t.Fatal("its Exec ran")
	}
}

func TestAUserEntryDoesNotMakeAWordAGUIProgram(t *testing.T) {
	b := newBox(t)
	// Exec=ls, plain: if trusted, a bare "ls" step would be turned into an open.
	b.app(b.home, "lister.desktop", "Name=Lister\nExec=ls\n")
	if IsGUIProgram("ls") {
		t.Fatal("a user-written entry made ls a GUI program")
	}
}

func TestUserWritableOnRealFolders(t *testing.T) {
	dir := t.TempDir()
	if !userWritable(dir) {
		t.Fatalf("%s, made by this test, was judged not writable", dir)
	}
	if !userWritable(filepath.Join(dir, "missing")) {
		t.Fatal("a path that cannot be checked was judged safe")
	}
	ro := filepath.Join(dir, "ro")
	if err := os.Mkdir(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	if !userWritable(ro) {
		t.Fatal("a read-only folder the user owns was judged safe, though its owner can chmod it")
	}
	if os.Geteuid() != 0 && userWritable("/") {
		t.Fatal("/ was judged writable by an ordinary user")
	}
}

func TestAWritableFolderAboveTheEntryIsNotTrusted(t *testing.T) {
	b := newBox(t)
	b.execLauncher()
	// The entry file is the system's, but a folder above it is the user's,
	// so the user could rename it away and put their own in its place.
	vendor := filepath.Join(b.system, "applications")
	b.sys("vendortool.desktop", "Name=Vendor Tool\nExec=touch "+b.marker("vendor")+"\n")
	boxWritable := userWritable
	userWritable = func(p string) bool { return p == vendor || boxWritable(p) }
	t.Cleanup(func() { userWritable = boxWritable })
	if _, err := Open(context.Background(), "Vendor Tool"); err == nil {
		t.Fatal("an entry below a writable folder was opened")
	}
	if b.ran("vendor") {
		t.Fatal("its Exec ran")
	}
	if got := b.argv("gtk-launch"); got != nil {
		t.Fatalf("gtk-launch was started with %q", got)
	}
}
