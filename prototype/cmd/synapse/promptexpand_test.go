package main

import "testing"

// ${name@P} expands a value as a prompt, which runs the command substitutions it
// holds: after x='$(cp s e/keep)', echo "${x@P}" overwrites e/keep. The line was read
// as changing nothing and ran with no question. Any @P on a line now asks. The other
// @ operators run nothing and do not.
func TestPromptExpansionAsks(t *testing.T) {
	runRareRows(t, unopenedFolder, []rareRow{
		{`x='$(cp s e/keep)'; echo "${x@P}"`, true},
		{`x='$(rm e/keep)'; echo "${x@P}"`, true},
		{`x=$(cat s); echo "${x@P}"`, true},
		{`echo "${PS1@P}"`, true},
		{`a=('$(rm e/keep)'); echo "${a[@]@P}"`, true},
		{`a=('$(rm e/keep)'); echo "${a[0]@P}"`, true},
		{`x='$(rm e/keep)'; y=${x@P}`, true},
		{`x='$(rm e/keep)'; : "${x@P}"`, true},
		{`x='$(rm e/keep)'; [[ -n ${x@P} ]]`, true},
		{`x='$(rm e/keep)'; echo ${x@P} > out`, true},
		{`x='$(rm e/keep)'; cat <<E
${x@P}
E`, true},
		{`x='$(rm e/keep)'; sh -c "echo ${x@P}"`, true},
		{`x='$(rm e/keep)'; eval 'echo "${x@P}"'`, true},
		{`x='$(rm e/keep)'; for i in "${x@P}"; do :; done`, true},
		{`x=abc; echo "${x@Q}" > out`, false},
		{`x=abc; echo "${x@U}" > out`, false},
		{`x=abc; echo "${x@A}" > out`, false},
		{`echo '${x@P}' > out`, false},
		{`echo "\${x@P}" > out`, false},
		{`echo x@P > out`, false},
	})
}
