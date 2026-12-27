package effects

import "testing"

// git config and git remote set-url replace or drop a value that nothing keeps.
func TestGitSettingWritesAsk(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		// xargs adds the operands when it runs (the review of #364).
		"echo user.name x | xargs git config",
		"printf 'user.name\\nx\\n' | xargs -n2 git config",
		"printf 'user.name x\\n' | xargs git config --global",
		"echo x | xargs git config user.name",
		"echo -e 'user.name\\0x' | xargs -0 git config",
		"git config user.email new@example.invalid",
		"git config --global core.editor vim",
		"git config --unset user.email",
		"git config --unset-all remote.origin.fetch",
		"git config --replace-all a.b c",
		"git config --unse a.b",
		"git config --remove-section alias",
		"git config --rename-section a b",
		"git config --edit",
		"git config -e",
		"git config -f other.cfg a.b c",
		"git config --type bool a.b true",
		"git config set a.b c",
		"git config user.name --global",
		"git config a.b --get",
		"git config a.b -l",
		"git config a.b --list",
		"git config a.b --bool",
		"git config set a.b -l",
		"git config a.b c --get",
		"git config --global a.b -l",
		"git config -f other.cfg a.b --get",
		"git config unset a.b",
		"git config edit",
		"git remote set-url origin https://example.invalid/x.git",
		"git remote -v set-url --delete origin x",
		"git remote set-branches origin main",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Unrecoverable {
			t.Errorf("%q: %v %q, want unrecoverable", cmd, v.Class, v.Reasons)
		}
	}
}

func TestGitSettingReadsPass(t *testing.T) {
	wd := fixture(t)
	for _, cmd := range []string{
		// A read option before the operands xargs adds keeps it a read.
		"echo user.name | xargs git config --get",
		"echo a.b | xargs git config --global --get-all",
		"git config user.email",
		"git config --get user.email",
		"git config --global --get-all a.b",
		"git config -l",
		"git config --list --show-origin",
		"git config -f other.cfg a.b",
		"git config --type bool a.b",
		"git config --get-color color.diff.new green",
		"git config get a.b",
		"git config list",
		"git remote -v",
		"git remote set-branches --add origin topic",
	} {
		if v := analyze(t, wd, cmd, false).Verdict(); v.Class != Recoverable {
			t.Errorf("%q: %v %q, want recoverable", cmd, v.Class, v.Reasons)
		}
	}
}

// With resolution on, what xargs feeds git config is read and judged.
func TestGitConfigFedByXargsIsResolved(t *testing.T) {
	wd := fixture(t)
	for cmd, want := range map[string]Class{
		"echo user.name x | xargs git config":                 Unrecoverable,
		"printf 'user.name\\nx\\n' | xargs -n2 git config":    Unrecoverable,
		"printf 'user.name x\\n' | xargs git config --global": Unrecoverable,
		"echo x | xargs git config user.name":                 Unrecoverable,
		"echo -e 'user.name\\0x' | xargs -0 git config":       Unrecoverable,
		"echo user.name | xargs git config":                   Recoverable,
	} {
		if v := analyze(t, wd, cmd, true).Verdict(); v.Class != want {
			t.Errorf("%q: %v %q, want %v", cmd, v.Class, v.Reasons, want)
		}
	}
}
