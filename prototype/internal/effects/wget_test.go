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
		// the last -O wins, however it is spelled
		{"wget -qO- --output-document=a.txt" + u, false, RecoverableWithCapture, log, nil},
		{"wget --output-document=- -O a.txt" + u, false, RecoverableWithCapture, log, nil},
		{"wget -O a.txt --output-document=-" + u, false, Recoverable, nil, []string{"create x"}},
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
