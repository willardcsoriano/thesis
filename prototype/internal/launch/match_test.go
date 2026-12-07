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
		{ID: "a", Name: "Pad Pro Extended", GenericName: "Notes", execBin: "pad", execPlain: true},
		{ID: "b", Name: "Pad", GenericName: "Notes", execBin: "pad", execPlain: true},
	}
	got := Match(es, "notes")
	if len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("got %+v", got)
	}
}
