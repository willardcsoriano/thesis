package effects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The question about ${name@P} keeps the plan: the rest of the line is read as
// before, so an approved `...; echo "${x@P}"; mv s t` still has its move undone.
func TestPromptExpansionKeepsThePlan(t *testing.T) {
	wd := t.TempDir()
	if err := os.WriteFile(filepath.Join(wd, "s"), []byte("MINE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for line, asks := range map[string]bool{
		`x=abc; echo "${x@P}"; mv s t`: true,
		`echo "${x@P}"`:                true,
		`x=abc; echo "${x@Q}"; mv s t`: false,
		`echo "${x@}"; mv s t`:         false,
	} {
		an := analyze(t, wd, line, false)
		asked := false
		for _, is := range an.Issues {
			asked = asked || strings.Contains(is.Reason, "@P")
		}
		if asked != asks {
			t.Errorf("%s: asked about @P = %v, want %v: %+v", line, asked, asks, an.Issues)
		}
		if asks && !an.PlanStands() {
			t.Errorf("%s: the plan does not stand: %+v", line, an.Issues)
		}
	}
}

// A value of PS4 is asked about wherever the line gives it one, since bash expands
// it as a prompt while tracing; a value that is only its text is not.
func TestTracePromptValueIsAsked(t *testing.T) {
	wd := t.TempDir()
	for line, asks := range map[string]bool{
		`PS4='$(mv a b)'; set -x; true`: true,
		// The name is itself held in a variable, and is known only once resolved.
		`v='PS4=$(mv a b)'; export "$v"; set -x; true`:         true,
		`v='PS4=$(mv a b)'; declare "$v"; set -x; true`:        true,
		`p='PS4=$(mv a b)'; env "$p" bash -xc true`:            true,
		`n=PS4; printf -v "$n" '%s' '$(mv a b)'; set -x; true`: true,
		`n=PS4; read -r "$n" <<< '$(mv a b)'; set -x; true`:    true,
		`v='PS4=+ '; export "$v"; set -x; true`:                false,
		`n=PS3; read -r "$n" <<< '$(mv a b)'; set -x; true`:    false,
		`v='OTHER=$(mv a b)'; export "$v"; set -x; true`:       false,
		`PS4='$(mv a b)' bash -xc true`:                        true,
		`PS4='$(mv a b)'; set -o xtrace; true`:                 true,
		"PS4='`mv a b`'; set -x; true":                         true,
		`PS4='$(mv a b)'`:                                      true, // tracing may be on already
		`PS4+='$(mv a b)'`:                                     true,
		`PS4=$x`:                                               true,
		`PS4="$x"`:                                             true,
		`PS4=('$(mv a b)')`:                                    true,
		`PS4[0]='$(mv a b)'`:                                   true,
		`PS4='\044(mv a b)'`:                                   true,
		`PS4='\140mv a b\140'`:                                 true,
		`export PS4='$(mv a b)'`:                               true,
		`export "PS4=\$(mv a b)"`:                              true,
		`declare 'PS4[0]=$(mv a b)'`:                           true,
		`export "PS4=$x"`:                                      true,
		`declare PS4='$(mv a b)'`:                              true,
		`typeset PS4='$(mv a b)'`:                              true,
		`readonly PS4='$(mv a b)'`:                             true,
		`f() { local PS4='$(mv a b)'; }`:                       true,
		`env PS4='$(mv a b)' bash -xc true`:                    true,
		`/usr/bin/env 'PS4=$(mv a b)' bash -xc true`:           true,
		`timeout 5 env PS4='$(mv a b)' bash -xc true`:          true,
		`sudo PS4='$(mv a b)' bash -xc true`:                   true,
		`find . -exec env PS4='$(mv a b)' bash -xc true \;`:    true,
		`ls | xargs env PS4='$(mv a b)' bash -xc true`:         true,
		`read PS4`:                              true,
		`read -r PS4 < f`:                       true,
		`read -raPS4 < f`:                       true,
		`builtin read PS4`:                      true,
		`mapfile PS4 < f`:                       true,
		`readarray -t PS4 < f`:                  true,
		`printf -v PS4 '%s' "$x"`:               true,
		`printf -vPS4 '\044(mv a b)'`:           true,
		`for PS4 in '$(mv a b)'; do :; done`:    true,
		`for PS4; do :; done`:                   true,
		`: ${PS4:='$(mv a b)'}`:                 true,
		`: "${PS4=\$(mv a b)}"`:                 true,
		`PS4='+ '; set -x; ls`:                  false,
		`PS4=+ bash -x script`:                  false,
		`PS4=; ls`:                              false,
		`PS4=+\ ; ls`:                           false,
		`export PS4='+ '`:                       false,
		`export PS4`:                            false,
		`local PS4`:                             false,
		`env PS4=+ ls`:                          false,
		`env 'PS4=+ ' ls`:                       false,
		`PS4=('+ ')`:                            false,
		`for PS4 in '+ ' '> '; do :; done`:      false,
		`: ${PS4:='+ '}`:                        false,
		`echo "${PS4:-$x}" "$PS4"`:              false,
		`echo PS4`:                              false,
		`echo 'PS4=$(x)'`:                       false,
		`printf 'PS4=%s\n' "$x"`:                false,
		`x=PS4; echo $x`:                        false,
		`for x in PS4 '$(x)'; do echo $x; done`: false,
		`read -r line`:                          false,
		`mapfile -t lines < f`:                  false,
		`PS1='$(date)'`:                         false,
		`MYPS4='$(x)'`:                          false,
		`env MYPS4='$(x)' ls`:                   false,
		`export PS40='$(x)'`:                    false,
		`PS1='\u@\h '; export PS1`:              false,
	} {
		an := analyze(t, wd, line, false)
		asked := false
		for _, is := range an.Issues {
			asked = asked || is.Reason == whyTracePrompt
		}
		if asked != asks {
			t.Errorf("%s: asked about PS4 = %v, want %v: %+v", line, asked, asks, an.Issues)
		}
	}
}

// The question about PS4 keeps the plan, like the one about ${name@P}.
func TestTracePromptKeepsThePlan(t *testing.T) {
	wd := t.TempDir()
	if err := os.WriteFile(filepath.Join(wd, "s"), []byte("MINE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	an := analyze(t, wd, `PS4='$(x)'; mv s t`, false)
	if an.Verdict().Class != Unrecoverable || !an.PlanStands() {
		t.Errorf("class %v, plan stands %v: %+v", an.Verdict().Class, an.PlanStands(), an.Issues)
	}
}
