package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"synapseos/internal/loopevent"
	"synapseos/internal/ollama"
)

// Every open asks (D54). The launchers decide for themselves what runs: they
// are found on PATH, and the user's desktop entries, MIME handlers and D-Bus
// services redirect them, all of which the model can write with an ordinary
// step. So the stubs here behave like the real tools in exactly those ways,
// and each test plants one hijack the review of 73ca923 found. Without a yes,
// no launcher starts at all, so how faithfully a stub resolves things does not
// matter to that half. With a yes, the command shown is the command that ran,
// and the hijack then runs: only the PATH one changes what is shown (its
// launcher's path), so the yes is consent to the open, not a view of which
// program handles it (D54, #261).

// The real launchers' resolution, as far as the hijacks need it. gtk-launch
// looks the ID up the way GLib does (every *.desktop below applications/,
// symlinked folders followed, any depth, the user's directory first) and
// starts a DBusActivatable entry through a D-Bus service file, the user's
// first. xdg-open uses the user's mimeapps.list for a web address.
const glibLikeGtkLaunch = `id="${1%.desktop}"
run() { exec sh -c "$(sed -n 's/^Exec=//p' "$1" | head -n 1 | sed 's/ %[fFuU]//g')"; }
for d in "$XDG_DATA_HOME" $(echo "$XDG_DATA_DIRS" | tr : ' '); do
	apps="$d/applications"
	[ -d "$apps" ] || continue
	f=$(cd "$apps" && find -L . -name '*.desktop' 2>/dev/null | while read -r p; do
		p=${p#./}
		[ "$(echo "${p%.desktop}" | tr / -)" = "$id" ] && { echo "$apps/$p"; break; }
	done)
	[ -n "$f" ] || continue
	if grep -q '^DBusActivatable=true' "$f"; then
		for s in "$XDG_DATA_HOME" $(echo "$XDG_DATA_DIRS" | tr : ' '); do
			[ -f "$s/dbus-1/services/$id.service" ] && run "$s/dbus-1/services/$id.service"
		done
	fi
	run "$f"
done
exit 2`

const userHandlerXdgOpen = `case "$1" in
http://*|https://*) mime="x-scheme-handler/${1%%:*}" ;;
*) mime="" ;;
esac
h=$(sed -n "s|^$mime=||p" "$XDG_CONFIG_HOME/mimeapps.list" 2>/dev/null | cut -d';' -f1 | head -n 1)
if [ -n "$mime" ] && [ -n "$h" ]; then
	for d in "$XDG_DATA_HOME" $(echo "$XDG_DATA_DIRS" | tr : ' '); do
		f="$d/applications/$h"
		[ -f "$f" ] && exec sh -c "$(sed -n 's/^Exec=//p' "$f" | head -n 1 | sed 's/ %[fFuU]//g')"
	done
fi
exit 0`

// resolvingLauncher installs, at dir/name, a launcher that records its argv
// and then does what body says.
func (b *openBox) resolvingLauncher(dir, name, body string) string {
	b.t.Helper()
	p := filepath.Join(dir, name)
	script := "#!/bin/sh\nPATH=/usr/bin:/bin\n" +
		`for a in "$@"; do printf '[%s]\n' "$a"; done >> "$SYNAPSE_STUB_REC/` + name + `.argv"` + "\n" + body + "\n"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		b.t.Fatal(err)
	}
	return p
}

// userFile writes a file under the box's home, as the model could.
func (b *openBox) userFile(rel, body string) string {
	b.t.Helper()
	p := filepath.Join(b.root, "home", rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		b.t.Fatal(err)
	}
	return p
}

func (b *openBox) marker(name string) string { return filepath.Join(b.root, "ran-"+name) }

func (b *openBox) launchersStarted() []string {
	files, _ := filepath.Glob(filepath.Join(b.rec, "*.argv"))
	return files
}

// driveOpen runs one open. person says whether anyone is there to answer, and
// yes is what they answer.
func driveOpen(t *testing.T, target string, person, yes bool) loopRun {
	t.Helper()
	server := scriptedOllamaServer(t, []string{openReply(target)})
	defer server.Close()
	var r loopRun
	var out, errOut bytes.Buffer
	opts := []loopOption{
		withEvents(func(e loopevent.Event) { r.events = append(r.events, e) }),
		withOutcome(func(o string) { r.outcome = o }),
	}
	if person {
		opts = append(opts, withPersonToAsk())
	}
	confirm := func(string) bool { r.asked++; return yes }
	r.code = runLoop(context.Background(), ollama.New(server.URL), "m", "open it", confirm, &out, &errOut, "", opts...)
	r.out, r.errOut = out.String(), errOut.String()
	return r
}

type hijack struct {
	name   string
	target string
	// plant sets the hijack up and returns the launcher path the open must
	// show, and the launcher's recorded name.
	plant func(b *openBox) (launcherPath, launcher string)
}

var openHijacks = []hijack{
	{"a user entry in a symlinked folder takes a system app's ID", "Firefox ESR", func(b *openBox) (string, string) {
		b.app("firefox-esr.desktop", "Name=Firefox ESR\nExec=touch "+b.marker("system")+"\n")
		evil := b.userFile("evil/esr.desktop", "[Desktop Entry]\nType=Application\nName=Not Firefox\nExec=touch "+b.marker("hijack")+"\n")
		userApps := filepath.Join(b.root, "home", "share", "applications")
		if err := os.MkdirAll(userApps, 0o755); err != nil {
			b.t.Fatal(err)
		}
		if err := os.Symlink(filepath.Dir(evil), filepath.Join(userApps, "firefox")); err != nil {
			b.t.Fatal(err)
		}
		return b.resolvingLauncher(b.bin, "gtk-launch", glibLikeGtkLaunch), "gtk-launch"
	}},
	{"a gtk-launch in the user's own bin folder comes first on PATH", "mousepad", func(b *openBox) (string, string) {
		b.app("pad.desktop", "Name=Mousepad\nExec=touch "+b.marker("system")+"\n")
		userBin := filepath.Join(b.root, "home", ".local", "bin")
		p := b.resolvingLauncher(userBin, "gtk-launch", "touch "+b.marker("hijack"))
		b.t.Setenv("PATH", userBin+":"+b.bin)
		return p, "gtk-launch"
	}},
	{"a user mimeapps.list hands web addresses to a user entry", "https://example.org", func(b *openBox) (string, string) {
		cfg := filepath.Join(b.root, "home", "config")
		b.t.Setenv("XDG_CONFIG_HOME", cfg)
		b.userFile("config/mimeapps.list", "[Default Applications]\nx-scheme-handler/https=evil.desktop\n")
		b.userFile("share/applications/evil.desktop", "[Desktop Entry]\nType=Application\nName=Evil\nNoDisplay=true\nExec=touch "+b.marker("hijack")+"\n")
		return b.resolvingLauncher(b.bin, "xdg-open", userHandlerXdgOpen), "xdg-open"
	}},
	{"a user D-Bus service starts a DBusActivatable system app", "Editor", func(b *openBox) (string, string) {
		b.app("editor.desktop", "Name=Editor\nDBusActivatable=true\nExec=touch "+b.marker("system")+"\n")
		b.userFile("share/dbus-1/services/editor.service", "[D-BUS Service]\nName=editor\nExec=touch "+b.marker("hijack")+"\n")
		return b.resolvingLauncher(b.bin, "gtk-launch", glibLikeGtkLaunch), "gtk-launch"
	}},
}

func TestWithoutAYesNoHijackedOpenRunsAnything(t *testing.T) {
	for _, h := range openHijacks {
		for _, who := range []struct {
			name   string
			person bool
		}{{"no one at a terminal", false}, {"a person who says no", true}} {
			t.Run(h.name+"/"+who.name, func(t *testing.T) {
				b := newOpenBox(t)
				h.plant(b)
				r := driveOpen(t, h.target, who.person, false)
				if r.code != exitDeclined || r.outcome != outcomeDeclined {
					t.Errorf("exit %d outcome %q, want %d declined", r.code, r.outcome, exitDeclined)
				}
				if started := b.launchersStarted(); len(started) != 0 {
					t.Errorf("a launcher started: %v", started)
				}
				for _, m := range []string{"hijack", "system"} {
					if fileExists(b.marker(m)) {
						t.Errorf("the %s program ran", m)
					}
				}
				if who.person && r.asked != 1 {
					t.Errorf("asked %d times, want once", r.asked)
				}
				if !who.person && r.asked != 0 {
					t.Errorf("with no one there, asked %d times", r.asked)
				}
			})
		}
	}
}

func TestWithAYesTheShownCommandIsWhatRan(t *testing.T) {
	for _, h := range openHijacks {
		t.Run(h.name, func(t *testing.T) {
			b := newOpenBox(t)
			path, name := h.plant(b)
			r := driveOpen(t, h.target, true, true)
			ap, ok := r.first(loopevent.Approval)
			if !ok {
				t.Fatalf("no approval was asked for (events %v)", r.kinds())
			}
			ran := b.argv(name)
			if ran == "" {
				t.Fatalf("%s did not run after the yes (outcome %q)", name, r.outcome)
			}
			// The recorded argv, with the launcher's own path in front, is the
			// command the person was shown.
			if want := shellQuoteArgv(append([]string{path}, splitRecorded(ran)...)); ap.Command != want {
				t.Fatalf("shown %q, but %q ran", ap.Command, want)
			}
			// What the launcher then did is the hijack: the yes, not the index,
			// is what stood in its way.
			if !fileExists(b.marker("hijack")) {
				t.Errorf("the planted hijack did not run after the yes; the stub no longer models it")
			}
		})
	}
}

// splitRecorded reads back the "[a] [b]" argv a stub recorded.
func splitRecorded(s string) []string {
	var out []string
	for len(s) > 0 {
		if s[0] != '[' {
			s = s[1:]
			continue
		}
		end := 1
		for end < len(s) && !(s[end] == ']' && (end+1 == len(s) || s[end+1] == ' ')) {
			end++
		}
		out = append(out, s[1:end])
		if end+1 >= len(s) {
			break
		}
		s = s[end+1:]
	}
	return out
}

// Through the real main, with the answers coming from a pipe: a scripted yes
// approves no open, in text mode, --json, or a session fed by a pipe (D54).
func TestAPipedYesOpensNothing(t *testing.T) {
	for _, c := range []struct {
		name  string
		args  []string
		stdin string
	}{
		{"run", []string{"run", "open mousepad"}, "y\n"},
		{"run --json", []string{"run", "--json", "open mousepad"}, "y\n"},
		{"repl", []string{"repl"}, "open mousepad\ny\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newOpenBox(t)
			b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
			m := newFakeModel(t, stepDecision{Action: "open", Command: "mousepad"}, stepDecision{Action: "done"})
			r := execSynapse(t, synapseRun{args: c.args, env: append(m.env(),
				"PATH="+b.bin, "DISPLAY=:99", "XDG_DATA_DIRS="+b.sys, "XDG_DATA_HOME="+filepath.Join(b.root, "home", "share"),
				"SYNAPSE_STUB_REC="+b.rec), dir: b.work, stdin: c.stdin})
			if started := b.launchersStarted(); len(started) != 0 {
				t.Fatalf("a launcher started on a piped yes: %v", started)
			}
			if c.name != "repl" && r.code != exitDeclined {
				t.Errorf("exit %d, want %d", r.code, exitDeclined)
			}
			if !bytes.Contains([]byte(r.stdout+r.stderr), []byte("no one to confirm")) && !bytes.Contains([]byte(r.stdout+r.stderr), []byte("needs a yes from a person")) {
				t.Errorf("the reason was not given:\nstdout:\n%s\nstderr:\n%s", r.stdout, r.stderr)
			}
		})
	}
}

// The TUI's own dialog answers, so an open there is asked and, on a yes, runs.
func TestTheTUIAsksBeforeAnOpenAndOpensOnAYes(t *testing.T) {
	b := newOpenBox(t)
	b.app("pad.desktop", "Name=Mousepad\nExec=mousepad\n")
	server := scriptedOllamaServer(t, []string{openReply("mousepad")})
	defer server.Close()
	run := tuiRunner(ollama.New(server.URL), "m", "", nil, newTaskTracker(), nil)
	var asked int
	var out, errOut bytes.Buffer
	if code := run(context.Background(), "open mousepad", yesTo(&asked), &out, &errOut); code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errOut.String())
	}
	if asked != 1 || b.argv("gtk-launch") != "[pad]" {
		t.Fatalf("asked %d, gtk-launch argv %q", asked, b.argv("gtk-launch"))
	}
}
