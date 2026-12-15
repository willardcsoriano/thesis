package launch

import (
	"context"
	"errors"
	"testing"
)

// Real Debian trixie desktop entries, cut to the keys the lookup reads (ID, Name,
// GenericName, Keywords, Exec, NoDisplay, Categories). Sources: mousepad
// 0.6.3-1, thunar 4.20.2-1+deb13u1, xfce4-terminal 1.1.4-1.
var realEntries = map[string]string{
	"org.xfce.mousepad.desktop": "Name=Mousepad\nGenericName=Text Editor\nExec=mousepad %U\nTerminal=false\n" +
		"Categories=Utility;TextEditor;GTK;\nKeywords=Edit;Text;Simple;XFCE;Lightweight;Fast;\n",
	"org.xfce.mousepad-settings.desktop": "Name=Text Editor Settings\nExec=mousepad --preferences\nTerminal=false\n" +
		"Categories=XFCE;GTK;Settings;DesktopSettings;X-XFCE-SettingsDialog;X-XFCE-PersonalSettings;\n" +
		"Keywords=Text;Editor;Mousepad;Preferences;Settings;Configure;\n",
	"thunar.desktop": "Name=Thunar File Manager\nGenericName=File Manager\nExec=thunar %U\nTerminal=false\n" +
		"Categories=System;Core;GTK;FileTools;FileManager;\n" +
		"Keywords=file manager;explorer;finder;browser;folders;directory;directories;partitions;drives;network;devices;rename;move;copy;delete;permissions;home;trash;\n",
	"thunar-bulk-rename.desktop": "Name=Bulk Rename\nGenericName=Bulk Rename\nExec=thunar --bulk-rename %F\nTerminal=false\n" +
		"Categories=Utility;Core;GTK;Filesystem;\nKeywords=bulk;renamer;renaming;thunar;files;folders;directory;directories;\n",
	"thunar-settings.desktop": "Name=Thunar Preferences\nExec=thunar-settings\nTerminal=false\n" +
		"Categories=XFCE;GTK;Settings;DesktopSettings;X-XFCE-SettingsDialog;X-XFCE-PersonalSettings;\n" +
		"Keywords=thunar;settings;preferences;configure;thumbnails;file size;date format;shortcuts pane;tree view;tabs;\n",
	"xfce4-terminal.desktop": "Name=Xfce Terminal\nGenericName=Terminal Emulator\nExec=xfce4-terminal\nTerminal=false\n" +
		"Categories=GTK;System;TerminalEmulator;\nKeywords=terminal;command line;prompt;cli;cmd;xterm;bash;shell;dos;\n",
	"xfce4-terminal-settings.desktop": "Name=Xfce Terminal Settings\nExec=xfce4-terminal --preferences\nTerminal=false\n" +
		"Categories=XFCE;GTK;Settings;DesktopSettings;X-XFCE-SettingsDialog;X-XFCE-PersonalSettings;\n" +
		"Keywords=terminal;settings;preferences;configuration;configure;\n",
}

func TestRealXfceEntriesResolveToTheMainApp(t *testing.T) {
	cases := map[string]string{
		"mousepad":         "Mousepad",
		"thunar":           "Thunar File Manager",
		"xfce4-terminal":   "Xfce Terminal",
		"terminal":         "Xfce Terminal",
		"text editor":      "Mousepad",
		"file manager":     "Thunar File Manager",
		"the terminal app": "Xfce Terminal",
	}
	for target, want := range cases {
		t.Run(target, func(t *testing.T) {
			b := newBox(t)
			b.runner("gtk-launch")
			for f, body := range realEntries {
				b.sys(f, body)
			}
			r, err := Open(context.Background(), target)
			if err != nil || r.Name != want {
				t.Fatalf("Open(%q) = %+v, %v; want %q", target, r, err, want)
			}
		})
	}
}

func TestTheSettingsEntryIsStillReachableByItsOwnName(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	for f, body := range realEntries {
		b.sys(f, body)
	}
	if r := mustOpen(t, "text editor settings"); r.Name != "Text Editor Settings" {
		t.Fatalf("got %+v", r)
	}
}

func TestTwoDifferentEditorsStillTie(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	for f, body := range realEntries {
		b.sys(f, body)
	}
	b.sys("kate.desktop", "Name=Kate\nGenericName=Text Editor\nExec=kate %U\n")
	_, err := Open(context.Background(), "text editor")
	var amb *AmbiguousError
	if !errors.As(err, &amb) || len(amb.Candidates) != 2 {
		t.Fatalf("err = %v, want two candidates (Mousepad, Kate)", err)
	}
}

func TestSameProgramPrefersTheFewestExtraNameWords(t *testing.T) {
	es := []Entry{
		{ID: "a", Name: "Pad Pro Extended", GenericName: "Notes", execReal: "pad", realPlain: true},
		{ID: "b", Name: "Pad", GenericName: "Notes", execReal: "pad", realPlain: true},
	}
	got := Match(es, "notes")
	if len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("got %+v", got)
	}
}

func TestAmbiguousWhenSeveralProgramsRemain(t *testing.T) {
	b := newBox(t)
	b.runner("gtk-launch")
	for f, body := range realEntries {
		b.sys(f, body)
	}
	// "settings" is three different programs' settings entries; none is the
	// one meant, and silently opening Thunar Preferences would be a guess.
	_, err := Open(context.Background(), "settings")
	var amb *AmbiguousError
	if !errors.As(err, &amb) || len(amb.Candidates) < 3 {
		t.Fatalf("err = %v, want an ambiguity over the settings entries", err)
	}
}

func TestWrappersDoNotCollapseDifferentApps(t *testing.T) {
	es := []Entry{
		entryFor("a", "Writer One", "Editor", "flatpak run org.one.Writer %U"),
		entryFor("b", "Writer Two", "Editor", "flatpak run --branch=stable org.two.Writer %U"),
	}
	if got := Match(es, "editor"); len(got) != 2 {
		t.Fatalf("two Flatpak editors: got %d entries, want both", len(got))
	}
	snaps := []Entry{
		entryFor("a", "One", "Editor", "snap run one %U"),
		entryFor("b", "Two", "Editor", "/snap/bin/two %U"),
		entryFor("c", "Three", "Editor", "env GDK_BACKEND=x three %U"),
	}
	if got := Match(snaps, "editor"); len(got) != 3 {
		t.Fatalf("snap, snap path and env editors: got %d entries, want all three", len(got))
	}
}

func TestNativeAppBeatsItsWrappedTwin(t *testing.T) {
	es := []Entry{
		entryFor("wrapped", "Pad (X11)", "Editor", "env GDK_BACKEND=x11 pad --new-window"),
		entryFor("native", "Pad", "Editor", "pad %U"),
		entryFor("flat", "Pad Flatpak", "Editor", "flatpak run org.example.Pad %U"),
	}
	got := Match(es, "editor")
	// The native entry and its wrapped twin are one program; the Flatpak is
	// another, so the request still does not pick between them.
	if len(got) != 2 || got[0].ID == "wrapped" || got[1].ID == "wrapped" {
		t.Fatalf("got %+v", got)
	}
	es = es[:2]
	if got := Match(es, "editor"); len(got) != 1 || got[0].ID != "native" {
		t.Fatalf("got %+v, want only the native entry", got)
	}
}

func TestRealProgram(t *testing.T) {
	for exec, want := range map[string]string{
		"pad %U":                   "pad",
		"/usr/bin/pad":             "pad",
		"env A=1 B=2 pad %F":       "pad",
		"env -i pad":               "pad",
		"flatpak run org.x.App %U": "flatpak:org.x.App",
		"flatpak run --branch=stable --arch=x86_64 org.x.App": "flatpak:org.x.App",
		"snap run name":                   "snap:name",
		"/snap/bin/name %U":               "snap:name",
		"env FOO=1 flatpak run org.x.App": "flatpak:org.x.App",
		"flatpak":                         "flatpak",
		"env":                             "env",
	} {
		if got, _ := realProgram(exec); got != want {
			t.Errorf("realProgram(%q) = %q, want %q", exec, got, want)
		}
	}
}

func entryFor(id, name, generic, exec string) Entry {
	e := Entry{ID: id, Name: name, GenericName: generic}
	e.execBin, e.execPlain = execProgram(exec)
	e.execReal, e.realPlain = realProgram(exec)
	return e
}
