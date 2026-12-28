package effects

import "testing"

// wget reads a settings file before its command line, and a setting there can name a
// file it writes, whatever the line asks to be saved. WGETRC, SYSTEM_WGETRC and HOME
// choose the file (#580). All three were checked against wget 1.25.0: each
// overwrote a file named only there.
func TestWgetSettingsFileTheLineChooses(t *testing.T) {
	const u = " https://example.com/x"
	ask := func(line string) ruleCase { return ruleCase{line, false, Unrecoverable, nil, nil} }
	run := func(line string) ruleCase { return ruleCase{line, false, Recoverable, nil, nil} }
	runRuleCases(t, []ruleCase{
		ask("WGETRC=rc wget -qO-" + u),
		ask("SYSTEM_WGETRC=rc wget -qO-" + u),
		ask("HOME=h wget -qO-" + u),
		ask("WGETRC=rc wget" + u),
		ask("WGETRC=rc wget -q -O out.txt" + u),
		ask("WGETRC=rc wget --spider" + u),
		ask("export WGETRC=rc; wget -qO-" + u),
		ask("export HOME=$PWD && wget -qO-" + u),
		ask("env WGETRC=rc wget -qO-" + u),
		ask("WGETRC=rc timeout 5 wget -qO-" + u),
		ask("WGETRC=rc; export WGETRC; wget -qO- " + u + " | cat"),
		ask("WGETRC=rc xargs wget -qO-" + u),
		ask("WGETRC=rc find . -name a.txt -exec wget -qO-" + u + ` \;`),
		ask("WGETRC=$(cat where) wget -qO-" + u),
		// No file is chosen.
		run("WGETRC= wget -qO-" + u),
		run("WGETRC=/dev/null wget -qO-" + u),
		run("unset WGETRC; wget -qO-" + u),
		run("env -i wget -qO-" + u),
		run("LANG=C wget -qO-" + u),
		run("HOME=h; true"),
	})
}
