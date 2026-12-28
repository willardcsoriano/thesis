package effects

import (
	"strings"
	"testing"
)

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
		// -np lines that asked while it was read as -n -p, and still have to
		{"wget -np -c https://example.com/%61.txt", false, Unrecoverable, nil, nil},
		{"wget -np --backups=1" + u, false, Unrecoverable, nil, nil},
		{"wget -np -c --default-page=keep https://example.com/", false, Unrecoverable, nil, nil},
		{"wget -np -c --restrict-file-names=lowercase" + u, false, Unrecoverable, nil, nil},
		{"wget -np -c 'ftp://example.com/*.txt'", false, Unrecoverable, nil, nil},
		// wget drops an FTP ;type= suffix and cuts a long name
		{"wget -np -N 'ftp://example.com/a.txt;type=a'", false, Unrecoverable, nil, nil},
		{"wget -np -N 'ftp://example.com/a.txt;foo'", false, Unrecoverable, nil, nil},
		{"wget -np -c 'http://example.com/a\tb'", false, Unrecoverable, nil, nil},
		{"wget -np -c http://example.com/a€b", false, Unrecoverable, nil, nil},
		// bytes outside 128-159 keep their name, so the line is still followed
		{"wget -q -c http://example.com/café", false, Recoverable, []string{"create café"}, nil},
		{"wget -np -c 'ftp://example.com/a.txt;TYPE=i'", false, Unrecoverable, nil, nil},
		{"wget -np -c 'https://example.com/a.txt?sig=" + strings.Repeat("x", 300) + "'", false, Unrecoverable, nil, nil},
		{"wget -np -N https://example.com/" + strings.Repeat("n", 101), false, Unrecoverable, nil, nil},
		{"wget -np --recurs" + u, false, Unrecoverable, nil, nil},
		{"wget -np --page-req" + u, false, Unrecoverable, nil, nil},
		{"wget -np -c --force-dir" + u, false, Unrecoverable, nil, nil},
		{"wget -np --cont" + u, false, Unrecoverable, nil, nil},
		{"wget -np --timestamp" + u, false, Unrecoverable, nil, nil},
		{"wget -np --output-doc=a.txt" + u, false, Unrecoverable, nil, nil},
		{"wget -np --rejected-l=a.txt" + u, false, Unrecoverable, nil, nil},
		// --reject is its own option, not a short form
		{"wget -c --reject=gif" + u, false, RecoverableWithCapture, write, nil},
		// --spider saves nothing, unless it is taken back or removes under -nc
		{"wget --spider" + u, false, Recoverable, nil, append(write, beside...)},
		{"wget -c --spider=off" + u, false, RecoverableWithCapture, write, nil},
		{"wget -c --spider --no-spider" + u, false, RecoverableWithCapture, write, nil},
		{"wget -nc --spider --delete-after" + u, false, Unrecoverable, nil, nil},
		// the query is part of the name, and a host alone or a folder gives index.html
		{"wget -c 'https://example.com/a.txt?x=1'", false, Recoverable, []string{"create a.txt?x=1"}, write},
		{"wget -c 'https://example.com/a.txt?x=b/c'", false, Recoverable, []string{"create a.txt?x=b%2Fc"}, write},
		{"wget -c https://example.com", false, Recoverable, []string{"create index.html"}, nil},
		{"wget -c https://example.com/d/..", false, Recoverable, []string{"create index.html"}, nil},
		{"wget -c 'https://example.com/a.txt#part?x'", false, RecoverableWithCapture, write, nil},
	})
}
