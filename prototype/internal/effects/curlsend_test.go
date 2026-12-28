package effects

import "testing"

// A curl line that sends anything asks, however its options are written (#599). The
// forms were checked against curl 8.14.1 sending to a local server.
func TestCurlSendOptions(t *testing.T) {
	const u = " http://example.com/x"
	var cases []ruleCase
	for _, opts := range []string{
		"-sXDELETE", "-sX DELETE", "-sd a=b", "-da=b", "-sF f=@a.txt", "-sT a.txt",
		"-s --data-raw a=b", "-s --form-string a=b", "-s --json {}", "-s -X GET -d a=b",
		"-s --data-urlencode a=b", "-s -G -T a.txt",
		// --no-get takes -G back, and -G holds only up to --next.
		"-s -G -d q=1 --no-get",
		"-s -G -d q=1" + u + " --next -d b=2",
		"-s -G -d q=1" + u + " -: -s -d b=2",
		// -G written as the value of an option is not -G.
		"-s -H -G -d a=b", "-s -A -G -d a=b", "-s --referer -G -d a=b",
		// And -o written as a value does not take the option after it.
		"-s --referer -o -d a=b",
	} {
		cases = append(cases, ruleCase{"curl " + opts + u, false, Unrecoverable, nil, nil})
	}
	for _, line := range []string{
		"curl -sQ 'DELE x' ftp://example.com/", "curl -s --quote 'DELE x' ftp://example.com/",
	} {
		cases = append(cases, ruleCase{line, false, Unrecoverable, nil, nil})
	}
	for _, opts := range []string{
		"-s", "-s -G -d q=1", "-sGd q=1", "-d q=1 -G", "-s -d q=1 --get", "-s -G --json {}",
		"-sXGET", "-s -XHEAD", "-s -X GET", "-s --request GET",
		// A value is not an option, though it looks like one.
		"-s -H X-d:1", "-s -AcurlFTQ", "-s --referer http://example.com/-d",
	} {
		cases = append(cases, ruleCase{"curl " + opts + u, false, Recoverable, nil, nil})
	}
	runRuleCases(t, cases)
}
