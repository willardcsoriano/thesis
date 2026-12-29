package effects

import "testing"

// Every file curl writes is read off the line or the line asks (#598). The forms
// were checked against curl 8.14.1 writing from a local server.
func TestCurlWrittenFiles(t *testing.T) {
	const u = " http://example.com/x"
	runRuleCases(t, []ruleCase{
		{"curl -s --remote-name-all http://example.com/a.txt", false, Unrecoverable, nil, nil},
		{"curl -s --etag-save a.txt" + u, false, Unrecoverable, nil, nil},
		{"curl -s --hsts a.txt" + u, false, Unrecoverable, nil, nil},
		{"curl -s --alt-svc a.txt" + u, false, Unrecoverable, nil, nil},
		{"curl -s --libcurl a.txt" + u, false, Unrecoverable, nil, nil},
		{"curl -s --ssl-sessions a.txt" + u, false, Unrecoverable, nil, nil},
		{"curl -s -w '%output{a.txt}x'" + u, false, Unrecoverable, nil, nil},
		{"curl -s -w'%output{>>a.txt}x'" + u, false, Unrecoverable, nil, nil},
		{"curl -s --write-out '%output{a.txt}x'" + u, false, Unrecoverable, nil, nil},
		{"curl -sw @a.txt" + u, false, Unrecoverable, nil, nil},
		{"curl -s --expand-output '{{n}}' --variable n=a.txt" + u, false, Unrecoverable, nil, nil},
		{"curl -s -OJ http://example.com/a.txt", false, Unrecoverable, nil, nil},
		{"curl -s -o 'a#1' 'http://example.com/{t,u}'", false, Unrecoverable, nil, nil},
		{"curl -s -O 'http://example.com/{a,b}'", false, Unrecoverable, nil, nil},
		{"curl -s -O 'http://example.com/[1-3].txt'", false, Unrecoverable, nil, nil},
		{"curl -s -o a.txt --output-dir logs" + u + " --next -o b.txt" + u, false, Unrecoverable, nil, nil},

		// Each -o counts: one URL uses the first, two URLs or --next use them all.
		{"curl -s -o a.txt -o b.txt" + u, false, RecoverableWithCapture, []string{"write a.txt", "write b.txt"}, nil},
		{"curl -s -o a.txt" + u + " --next -o b.txt" + u, false, RecoverableWithCapture, []string{"write a.txt", "write b.txt"}, nil},
		{"curl -s -D a.txt -D new.txt" + u, false, RecoverableWithCapture, []string{"write a.txt", "create new.txt"}, nil},
		{"curl -s -c a.txt --cookie-jar b.txt" + u, false, RecoverableWithCapture, []string{"write a.txt", "write b.txt"}, nil},
		// A URL with no file name is saved as curl_response.
		{"curl -s -O http://example.com/", false, Recoverable, []string{"create curl_response"}, nil},
		{"curl -s -O http://example.com?q=/y", false, Recoverable, []string{"create curl_response"}, nil},
		{"curl -s -O http://example.com/a.txt#part", false, RecoverableWithCapture, []string{"write a.txt"}, nil},

		// curl removes . and .. from a URL before naming the file, so these ask.
		{"curl -s -O http://example.com/a.txt/.", false, Unrecoverable, nil, nil},
		{"curl -s -O http://example.com/a.txt/b/..", false, Unrecoverable, nil, nil},
		{"curl -s -O http://example.com/dir/sub/..", false, Unrecoverable, nil, nil},
		{"curl -s -O http://example.com/dir/..", false, Unrecoverable, nil, nil},
		{"curl -s -O http://example.com/a.txt/%2e", false, Unrecoverable, nil, nil},
		{"curl -s -O http://example.com/a.txt/b/%2E%2e", false, Unrecoverable, nil, nil},
		{"curl -s -O example.com/a.txt/./?q=1", false, Unrecoverable, nil, nil},
		{"curl -s -O --output-dir logs http://example.com/a.txt/.", false, Unrecoverable, nil, nil},
		// curl takes a backslash for a slash.
		{`curl -s -O 'http://example.com/b/a\a.txt'`, false, Unrecoverable, nil, nil},
		// Dots inside a name, in the query or after -o change nothing.
		{"curl -s -O http://example.com/..a.txt", false, Recoverable, []string{"create ..a.txt"}, nil},
		{"curl -s -O http://example.com/new.txt?p=/../x", false, Recoverable, []string{"create new.txt"}, nil},
		{"curl -s -o new.txt http://example.com/dir/..", false, Recoverable, []string{"create new.txt"}, nil},

		// To -c, % is a file name; to -D it is stderr.
		{"curl -s -c %" + u, false, Recoverable, []string{"create %"}, nil},
		{"curl -s -sc%" + u, false, Recoverable, []string{"create %"}, nil},
		{"curl -s --cookie-jar %" + u, false, Recoverable, []string{"create %"}, nil},
		{"curl -s -D %" + u, false, Recoverable, nil, nil},
		{"curl -s --dump-header %" + u, false, Recoverable, nil, nil},
		// Not --expand-*.
		{"curl -s --expect100-timeout 5" + u, false, Recoverable, nil, nil},

		// A value joined to its option.
		{"curl -s -Da.txt" + u, false, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"curl -sDa.txt" + u, false, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"curl -s -D./a.txt" + u, false, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"curl -s -ca.txt" + u, false, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"curl -s -oa.txt" + u, false, RecoverableWithCapture, []string{"write a.txt"}, nil},
		// The c or D inside another option's value is not read as an option.
		{"curl -s -tfilc -o a.txt" + u, false, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"curl -s -Ecert -o a.txt" + u, false, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"curl -s -HX-Code:1" + u, false, Recoverable, nil, nil},
		{"curl -s -AcurlDoc" + u, false, Recoverable, nil, nil},

		// A URL list read from a file saves every URL in it, with or without -O (#614).
		{"curl -s @list", false, Unrecoverable, nil, nil},
		{"curl -s -O @list", false, Unrecoverable, nil, nil},
		// The files the options name are still listed, so they are copied first.
		{"curl -s -o a.txt @list", false, Unrecoverable, []string{"write a.txt"}, nil},
		{"curl -s -D a.txt @list", false, Unrecoverable, []string{"write a.txt"}, nil},
		{"curl -s -c a.txt @list", false, Unrecoverable, []string{"write a.txt"}, nil},
		{"curl -s --url @list", false, Unrecoverable, nil, nil},
		{"curl -s --url @-", false, Unrecoverable, nil, nil},
		{"curl -s" + u + " @list", false, Unrecoverable, nil, nil},
		{"curl -s -- @list", false, Unrecoverable, nil, nil},
		// An @ inside a URL, or in another option's value, is not a list.
		{"curl -s http://user@example.com/x", false, Recoverable, nil, nil},
		{"curl -s -H @headers" + u, false, Recoverable, nil, nil},

		// Ordinary lines are judged as before.
		{"curl -s" + u, false, Recoverable, nil, nil},
		{"curl -s -o new.txt" + u, false, Recoverable, []string{"create new.txt"}, nil},
		{"curl -s -w '%{http_code}'" + u, false, Recoverable, nil, nil},
		{"curl -s -o /dev/null -w '%{http_code}'" + u, false, Recoverable, nil, nil},
		{"curl -s -D - -o /dev/null" + u, false, Recoverable, nil, nil},
		{"curl -s 'http://example.com/{a,b}'", false, Recoverable, nil, nil},
		{"curl -s -g -O 'http://example.com/[1-3].txt'", false, Recoverable, []string{"create [1-3].txt"}, nil},
		{"curl -s -O 'http://[::1]/new.txt'", false, Recoverable, []string{"create new.txt"}, nil},
		{"curl -s --ssl" + u, false, Recoverable, nil, nil},

		// A URL given with --url is a URL for -O, and another option's value is not.
		{"curl -s -O --url http://example.com/a.txt", false, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"curl -s -O --url 'http://example.com/{a,b}'", false, Unrecoverable, nil, nil},
		{"curl -s --proxy http://example.com/b.txt -O http://example.com/new.txt", false, Recoverable, []string{"create new.txt"}, []string{"write b.txt"}},
	})
}

// An absolute -o names that file, not one of the same spelling under the working
// directory.
func TestCurlAbsoluteOutput(t *testing.T) {
	wd := t.TempDir()
	a := analyze(t, wd, "curl -s -o /etc/hosts http://example.com/x", false)
	if len(a.Effects) != 1 || a.Effects[0].Path != "/etc/hosts" {
		t.Errorf("effects = %v, want a write of /etc/hosts", a.Effects)
	}
}
