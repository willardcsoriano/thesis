package effects

import (
	"regexp"
	"slices"
	"strings"
)

// A wrapper that refuses its own arguments runs nothing, while the rules read the
// command it was to run as run: `timeout abc mkdir new; mv e new` (#618). A wrapper
// listed here is taken at its word only when its options and the values it is given
// are ones the tool accepts, as GNU coreutils 9.7 and util-linux list them. Anything
// else asks, as for a command that may be refused (refused.go).

var (
	wrapDuration = regexp.MustCompile(`^([0-9]+\.?[0-9]*|\.[0-9]+)[smhd]?$`)
	wrapInteger  = regexp.MustCompile(`^[-+]?[0-9]+$`)
	wrapSignal   = regexp.MustCompile(`^(SIG)?(HUP|INT|QUIT|KILL|TERM|USR1|USR2|STOP|CONT|ALRM|PIPE|ABRT)$|^([0-9]|[1-5][0-9]|6[0-4])$`)
	wrapBuffer   = regexp.MustCompile(`^(0|[1-9][0-9]*(K|M|G|KB|MB|GB)?)$`)
	wrapDigits   = regexp.MustCompile(`^-[0-9]$`)
)

// wrapOption is one option of a wrapper: whether its value is accepted, or nil when it
// takes none.
type wrapOption func(val string) bool

func noValue(val string) bool { return val == "" }

func matches(re *regexp.Regexp) wrapOption { return re.MatchString }

func anyValue(string) bool { return true }

func oneOf(vals ...string) wrapOption {
	return func(val string) bool { return slices.Contains(vals, val) }
}

var (
	ioniceClass = oneOf("0", "1", "2", "3", "none", "realtime", "best-effort", "idle")
	ioniceLevel = oneOf("0", "1", "2", "3", "4", "5", "6", "7")
	lineOrSize  = func(val string) bool { return val == "L" || wrapBuffer.MatchString(val) }
)

// wrapOptions are the wrappers checked, each with the options it takes.
var wrapOptions = map[string]map[string]wrapOption{
	"timeout": {
		"-f": noValue, "--foreground": noValue, "-p": noValue, "--preserve-status": noValue,
		"-v": noValue, "--verbose": noValue,
		"-k": matches(wrapDuration), "--kill-after": matches(wrapDuration),
		"-s": matches(wrapSignal), "--signal": matches(wrapSignal),
	},
	"nice": {"-n": matches(wrapInteger), "--adjustment": matches(wrapInteger)},
	"ionice": {"-c": ioniceClass, "--class": ioniceClass, "-n": ioniceLevel, "--classdata": ioniceLevel,
		"-t": noValue, "--ignore": noValue},
	// Standard input cannot be line buffered.
	"stdbuf": {"-i": matches(wrapBuffer), "--input": matches(wrapBuffer),
		"-o": lineOrSize, "--output": lineOrSize, "-e": lineOrSize, "--error": lineOrSize},
	"nohup":   {},
	"exec":    {"-c": noValue, "-l": noValue, "-a": anyValue},
	"command": {"-p": noValue, "-v": noValue, "-V": noValue},
	"builtin": {},
	// env refuses -0 with a command. Its long options are checked where they are read.
	"env": {"-i": noValue, "-v": noValue, "-u": anyValue, "-C": anyValue, "-S": anyValue, "-a": anyValue,
		"--ignore-environment": noValue, "--debug": noValue, "--unset": anyValue, "--chdir": anyValue,
		"--split-string": anyValue, "--argv0": anyValue, "--block-signal": anyValue, "--default-signal": anyValue,
		"--ignore-signal": anyValue, "--list-signal-handling": noValue},
	"setsid": {"-c": noValue, "--ctty": noValue, "-f": noValue, "--fork": noValue, "-w": noValue, "--wait": noValue},
}

// bashBuiltins are what `builtin NAME` runs: bash 5.2's own commands, as compgen -b
// lists them. Any other name is refused, mkdir included.
var bashBuiltins = strings.Fields(`. : [ alias bg bind break builtin caller cd command compgen complete compopt
	continue declare dirs disown echo enable eval exec exit export false fc fg getopts hash help history jobs kill
	let local logout mapfile popd printf pushd pwd read readarray readonly return set shift shopt source suspend
	test times trap true type typeset ulimit umask unalias unset wait`)

// wrapperRefuses reports whether the wrapper name may refuse the options it is given,
// each with its value, the arguments before the command (timeout's duration), or the
// command cmd itself, and so run nothing. It reports false for a wrapper that is not
// checked.
func wrapperRefuses(name string, optNames, optVals, positional []string, wants int, cmd string) bool {
	takes, checked := wrapOptions[name]
	if !checked {
		return false
	}
	if name == "builtin" && !slices.Contains(bashBuiltins, cmd) {
		return true
	}
	for i, o := range optNames {
		if name == "nice" && wrapDigits.MatchString(o) && optVals[i] == "" {
			continue // nice -5, the old spelling of -n 5
		}
		if ok := takes[o]; ok == nil || !ok(optVals[i]) {
			return true
		}
	}
	if name == "stdbuf" && len(optNames) == 0 {
		return true // it needs a mode
	}
	if len(positional) < wants {
		return true
	}
	return name == "timeout" && !wrapDuration.MatchString(strings.TrimSpace(positional[0]))
}
