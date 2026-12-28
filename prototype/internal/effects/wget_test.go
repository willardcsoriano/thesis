package effects

import "testing"

// wget writes more than what it downloads, and --spider or -O - says nothing about
// those files (#558). The forms were checked against wget 1.25.0.
func TestWgetWritesBesidesTheDownload(t *testing.T) {
	const u = " https://example.com/x"
	log := []string{"write a.txt"}
	saved := []string{"create x"}
	runRuleCases(t, []ruleCase{
		{"wget -qO- -o a.txt" + u, false, RecoverableWithCapture, log, nil},
		{"wget -O - --output-file=a.txt" + u, false, RecoverableWithCapture, log, nil},
		{"wget --spider -o a.txt" + u, false, RecoverableWithCapture, log, saved},
		{"wget -qO- -a a.txt" + u, false, RecoverableWithCapture, log, nil},
		{"wget --spider --append-output a.txt" + u, false, RecoverableWithCapture, log, saved},
		{"wget -qoa.txt -O -" + u, false, RecoverableWithCapture, log, nil},
		{"wget -O out.txt -o a.txt" + u, false, RecoverableWithCapture, []string{"create out.txt", "write a.txt"}, nil},
		// --spider still empties the -O file.
		{"wget --spider -O a.txt" + u, false, RecoverableWithCapture, log, saved},
		// every -O counts, however it is spelled: which one wins is not relied on
		{"wget -qO- --output-document=a.txt" + u, false, RecoverableWithCapture, log, nil},
		{"wget --output-document=- -O a.txt" + u, false, RecoverableWithCapture, log, nil},
		{"wget -O a.txt --output-document=-" + u, false, RecoverableWithCapture, log, nil},
		{"wget -qO- --save-cookies a.txt" + u, false, RecoverableWithCapture, log, nil},
		{"wget --spider --save-cookies=a.txt" + u, false, RecoverableWithCapture, log, saved},
		{"wget -qO- --rejected-log=a.txt" + u, false, RecoverableWithCapture, log, nil},
		{"wget -qO- --hsts-file a.txt" + u, false, RecoverableWithCapture, log, nil},
		// for a cookie jar, - is a file of that name
		{"wget -qO- --save-cookies -" + u, false, Recoverable, []string{"create -"}, nil},
		// a file this analysis cannot see
		{"wget -qO- -e logfile=a.txt" + u, false, Unrecoverable, nil, nil},
		{"wget -qO- --execute=LOG_FILE=a.txt" + u, false, Unrecoverable, nil, nil},
		{"wget -qO- --config=data.csv" + u, false, Unrecoverable, nil, nil},
		{"wget --spider --warc-file=a" + u, false, Unrecoverable, nil, nil},
		// nothing written
		{"wget -qO- -o /dev/null" + u, false, Recoverable, nil, saved},
		{"wget --spider -o /dev/null" + u, false, Recoverable, nil, saved},
		{"wget -qO- -o -" + u, false, Recoverable, nil, []string{"create -"}},
		{"wget -qO- -a -" + u, false, Recoverable, nil, []string{"create -"}},
		{"wget -qO- -e robots=off" + u, false, Recoverable, nil, nil},
		{"wget -qO- -e use_proxy=yes -e http_proxy=h:1" + u, false, Recoverable, nil, nil},
		{"wget -qO- --save-cookies /dev/null" + u, false, Recoverable, nil, nil},
	})
}

// An option's value may look like another option. wget takes the next word as the
// value of --referer, -R and the rest, so it is not the -O or -P it looks like
// (#558). The last line spells an option short, which is not read, so every value of
// -O and -P counts as a file written.
func TestWgetValueThatLooksLikeAnOption(t *testing.T) {
	const u = " https://example.com/x"
	log := []string{"write a.txt"}
	runRuleCases(t, []ruleCase{
		{"wget -q -O a.txt --referer --output-document=-" + u, false, RecoverableWithCapture, log, nil},
		{"wget -q -O a.txt --header --output-document=-" + u, false, RecoverableWithCapture, log, nil},
		{"wget -q -O a.txt -R --output-document=-" + u, false, RecoverableWithCapture, log, nil},
		{"wget -q -O a.txt -A --output-document=-" + u, false, RecoverableWithCapture, log, nil},
		{"wget -q -O a.txt -A -O-" + u, false, RecoverableWithCapture, log, nil},
		{"wget -q --referer -o -O a.txt" + u, false, RecoverableWithCapture, log, []string{"create -O"}},
		{"wget -q --referer -P -O a.txt" + u, false, RecoverableWithCapture, log, nil},
		{"wget -q -c -P logs --referer --directory-prefix=d2" + u + ".log", false, RecoverableWithCapture, []string{"write logs/x.log"}, []string{"create d2/x.log"}},
		{"wget -q -c -P logs --referer --spider" + u + ".log", false, RecoverableWithCapture, []string{"write logs/x.log"}, nil},
		{"wget -qO- -A --spider -o a.txt" + u, false, RecoverableWithCapture, log, nil},
		{"wget -q -O a.txt --refer --output-document=-" + u, false, RecoverableWithCapture, log, nil},
		{"wget -q -c -P logs --refer --directory-prefix=d2" + u + ".log", false, RecoverableWithCapture, []string{"write logs/x.log", "create d2/x.log"}, nil},
	})
}

// Under -x and -E wget saves to a name the URL does not give, -K keeps a copy under a
// name it replaces, --delete-after removes the file -nc would keep, and -k makes wget
// ignore -nc (#583). The forms were checked against wget 1.25.0.
func TestWgetNamesAndNoClobber(t *testing.T) {
	const u = " https://example.com/a.txt"
	write := []string{"write a.txt"}
	beside := []string{"create a.txt.1"}
	runRuleCases(t, []ruleCase{
		{"wget -x" + u, false, Unrecoverable, nil, nil},
		{"wget --force-directories -c" + u, false, Unrecoverable, nil, nil},
		{"wget -nH -x" + u, false, Unrecoverable, nil, nil},
		{"wget -nc -E" + u, false, Unrecoverable, nil, nil},
		{"wget -c --adjust-extension" + u, false, Unrecoverable, nil, nil},
		{"wget -nc --html-extension" + u, false, Unrecoverable, nil, nil},
		{"wget -k -K" + u, false, Unrecoverable, nil, nil},
		{"wget -nc --convert-file-only --backup-converted" + u, false, Unrecoverable, nil, nil},
		{"wget -kK -O out.txt" + u, false, Unrecoverable, nil, nil},
		{"wget --delete-after -nc" + u, false, Unrecoverable, nil, nil},
		{"wget --delete-after --no-clobber -c" + u, false, Unrecoverable, nil, nil},
		// wget ignores -nc when it converts
		{"wget -nc -c -k" + u, false, RecoverableWithCapture, write, nil},
		{"wget -nc -c --convert-links" + u, false, RecoverableWithCapture, write, nil},
		{"wget -nc -c --convert-file-only" + u, false, RecoverableWithCapture, write, nil},
		{"wget -nc -k" + u, false, Recoverable, beside, write},
		// -nc taken back, or only a value of another option
		{"wget -c --no-clobber=off" + u, false, RecoverableWithCapture, write, nil},
		{"wget -c -nc --no-no-clobber" + u, false, RecoverableWithCapture, write, nil},
		{"wget -q -c --referer -nc" + u, false, RecoverableWithCapture, write, nil},
		// -n takes the rest of its word, or the next one, as letters
		{"wget -q -nd -np -c" + u, false, RecoverableWithCapture, write, nil},
		{"wget -np" + u, false, Recoverable, beside, write},
		{"wget -c -ndc" + u, false, Recoverable, nil, write},
		{"wget -c -n c" + u, false, Recoverable, nil, write},
		{"wget -qnc -c" + u, false, Recoverable, nil, write},
		// neither removes nor copies anything on its own
		{"wget --delete-after" + u, false, Recoverable, beside, write},
		{"wget -K" + u, false, Recoverable, beside, write},
	})
}
