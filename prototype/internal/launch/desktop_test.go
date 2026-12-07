package launch

import (
	"reflect"
	"testing"
)

func TestDesktopGroupReadsOnlyTheMainGroupAndDefaultKeys(t *testing.T) {
	kv := desktopGroup("# c\n[Desktop Entry]\nName=Real\nName[de]=Echt\nExec=app %U\n\n[Desktop Action x]\nName=Other\nExec=other\n")
	if kv["Name"] != "Real" || kv["Exec"] != "app %U" || len(kv) != 2 {
		t.Fatalf("kv = %v", kv)
	}
}

func TestEscapesAndLists(t *testing.T) {
	kv := desktopGroup("[Desktop Entry]\nName=A\\sB\\\\C\nKeywords=one;two\\;half;;three\n")
	if kv["Name"] != `A B\C` {
		t.Fatalf("Name = %q", kv["Name"])
	}
	if got := splitList(kv["Keywords"]); !reflect.DeepEqual(got, []string{"one", "two;half", "three"}) {
		t.Fatalf("keywords = %q", got)
	}
}

func TestExecProgram(t *testing.T) {
	cases := []struct {
		exec  string
		bin   string
		plain bool
	}{
		{"mousepad %F", "mousepad", true},
		{"/usr/lib/firefox-esr/firefox-esr %u", "firefox-esr", true},
		{`"/opt/My App/run" %U`, "run", true},
		{"env GDK_BACKEND=x app", "env", false},
		{"app --new-window", "app", false},
		{"app %%", "app", false},
		{"", "", false},
	}
	for _, c := range cases {
		bin, plain := execProgram(c.exec)
		if bin != c.bin || plain != c.plain {
			t.Errorf("execProgram(%q) = %q, %v; want %q, %v", c.exec, bin, plain, c.bin, c.plain)
		}
	}
}

func TestIsGUIProgram(t *testing.T) {
	b := newBox(t)
	b.sys("pad.desktop", "Name=Mousepad\nExec=mousepad %F\n")
	b.sys("ff.desktop", "Name=Browser\nExec=/usr/lib/firefox-esr/firefox-esr %u\nTerminal=false\n")
	b.sys("vim.desktop", "Name=Vim\nExec=vim %F\nTerminal=true\n")
	b.sys("wrap.desktop", "Name=Wrapped\nExec=env X=1 wrapped\n")
	b.sys("args.desktop", "Name=Args\nExec=withargs --flag\n")
	for word, want := range map[string]bool{
		"mousepad": true, "firefox-esr": true, "vim": false, "env": false, "wrapped": false,
		"withargs": false, "ls": false, "": false, "/usr/bin/mousepad": false, "mouse pad": false, "Mousepad": false,
	} {
		if got := IsGUIProgram(word); got != want {
			t.Errorf("IsGUIProgram(%q) = %v, want %v", word, got, want)
		}
	}
}
