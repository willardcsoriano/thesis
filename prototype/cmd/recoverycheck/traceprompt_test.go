package main

import "testing"

// While tracing, bash expands PS4 as a prompt before every command, which runs any
// command substitution the value holds. The value is quoted where it is assigned, so
// no other rule sees the command: these lines ran unasked with nothing saved, and
// the file was lost. Every line in the first test moves a over b in bash.

const tracePromptSetup = "echo A > a && echo B > b"

func TestTracePromptThatRunsACommandIsAsked(t *testing.T) {
	asked(t, tracePromptSetup, []string{
		`PS4='$(mv a b)'; set -x; true`,
		`PS4='$(mv a b)' bash -xc true`,
		`PS4='$(mv a b)'; set -o xtrace; true`,
		"PS4='`mv a b`'; set -x; true",

		// Declarations, and env in front of the shell.
		`export PS4='$(mv a b)'; bash -xc true`,
		`declare -x PS4='$(mv a b)'; bash -x -c true`,
		`declare -- PS4[0]='$(mv a b)'; set -x; true`,
		`declare 'PS4[0]=$(mv a b)'; set -x; true`,
		`readonly PS4='$(mv a b)'; set -x; true`,
		`typeset PS4='$(mv a b)'; set -o xtrace; true`,
		`f() { local PS4='$(mv a b)'; set -x; true; }; f`,
		`PS4='$(mv a b)'; export PS4; bash -xc true`,
		`env PS4='$(mv a b)' bash -xc true`,
		`env "PS4=\$(mv a b)" bash -x -c true`,
		"nice env -i PS4='`mv a b`' /bin/bash -xc 'PATH=/usr/bin:/bin true'",
		`PS4='$(mv a b)' env bash -xc true`,
		`time PS4='$(mv a b)' bash -xc true`,

		// Other quotings, and prompt escapes that spell $ and a backtick.
		`PS4='${x:-$(mv a b)}'; set -x; :`,
		`PS4="\$(mv a b)"; set -x; true`,
		`PS4=\$\(mv\ a\ b\); set -x; true`,
		`x='$(mv a b)'; PS4=$x; set -x; true`,
		`PS4+='$(mv a b)'; set -x; true`,
		`PS4=$'\044(mv a b)'; set -x; true`,
		`PS4='\044(mv a b)'; set -x; true`,
		`PS4="\\140mv a b\\140"; set -x; true`,
		`PS4='\'044'(mv a b)'; set -x; true`,
		`PS4='\'; PS4+='044(mv a b)'; set -x; true`,

		// Where the value is set and where the trace is turned on.
		`(PS4='$(mv a b)'; set -x; true)`,
		`set -x; PS4='$(mv a b)'; true`,
		`bash -c "PS4='\$(mv a b)'; set -x; true"`,
		`eval "PS4='\$(mv a b)'"; set -x; true`,
		`echo true > s.sh; PS4='$(mv a b)' bash -x s.sh`,
		`export PS4='$(mv a b)'; bash <<< 'set -x; true'`,
		`trap "PS4='\$(mv a b)'; set -x; true" EXIT`,

		// Values that arrive without a plain assignment.
		`printf -vPS4 '\044(mv a b)'; set -x; true`,
		`printf -v PS4 '%s' '$(mv a b)'; set -x; true`,
		`read -r PS4 <<< '$(mv a b)'; set -x; true`,
		`command read PS4 < <(echo '$(mv a b)'); set -x; true`,
		`mapfile PS4 <<< '$(mv a b)'; set -x; true`,
		`readarray -t PS4 <<< '$(mv a b)'; set -x; true`,
		`for PS4 in '$(mv a b)'; do set -x; true; done`,
		`set -- '$(mv a b)'; for PS4; do set -x; true; done`,
		`select PS4 in '$(mv a b)'; do set -x; true; break; done <<< 1`,
		`unset PS4; : ${PS4:='$(mv a b)'}; set -x; true`,
		`unset PS4; : "${PS4=\$(mv a b)}"; set -x; true`,
	})
}

// A value that is only its text runs nothing, so a line may run beside it.
func TestHarmlessTracePromptRestoresOrAsks(t *testing.T) {
	askOrRestore(t, tracePromptSetup, []string{
		`PS4='+ '; set -x; rm a`,
		`PS4=+ bash -x -c 'rm a'`,
		`PS4=; set -x; mv a b`,
		`export PS4='trace: '; set -o xtrace; rm a b`,
		`env PS4='+ ' bash -xc 'echo C > a'`,
		`for PS4 in '+ ' '> '; do set -x; rm -f a; done`,
	})
}

// The name PS4 is held in a variable here, so the line's words do not show it; it
// is asked about where the name has been resolved. The first four were known to run
// unasked when the check was written; the rest were not used to write it.
func TestTracePromptNamedThroughAVariableIsAsked(t *testing.T) {
	asked(t, tracePromptSetup, []string{
		`v='PS4=$(mv a b)'; export "$v"; set -x; true`,
		`v='PS4=$(mv a b)'; declare "$v"; set -x; true`,
		`p='PS4=$(mv a b)'; env "$p" bash -xc true`,
		`n=PS4; printf -v "$n" '%s' '$(mv a b)'; set -x; true`,
	})
	askOrRestore(t, tracePromptSetup, []string{
		`n=PS4; read -r "$n" <<< '$(mv a b)'; set -x; true`,
		`n=PS; v="${n}4=\$(mv a b)"; export "$v"; set -x; true`,
		`set -- 'PS4=$(mv a b)'; export "$1"; set -x; true`,
		`a=('PS4=$(mv a b)'); readonly "${a[0]}"; set -x; true`,
		`v='PS4=$(mv a b)'; typeset -x "$v"; bash -xc true`,
		`f() { local "$1"; set -x; true; }; f 'PS4=$(mv a b)'`,
		`n=PS4; mapfile -t "$n" <<< '$(mv a b)'; set -x; true`,
		"n=PS4; for i in 1; do printf -v \"$n\" '%s' '`mv a b`'; done; set -x; true",
		`p='PS4=$(mv a b)'; nice env "$p" bash -xc true`,
		`n=PS4; IFS= read -r "$n" < <(echo '$(mv a b)'); (set -x; true)`,
		`n=PS4; declare "$n=\$(mv a b)"; set -x; true`,
		`n=PS4; export "$n"='$(mv a b)'; bash -xc true`,
		`k=PS4; declare -n r="$k"; r='$(mv a b)'; set -x; true`,
		`n=PS4; eval "$n='\$(mv a b)'"; set -x; true`,
	})
}
