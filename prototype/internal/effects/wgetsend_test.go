package effects

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// A wget line that sends anything asks, as the same request through curl does (#581).
// The forms were checked against wget 1.25.0 sending to a local server.
func TestWgetSendOptions(t *testing.T) {
	const u = " http://example.com/x"
	var cases []ruleCase
	for _, opts := range []string{
		"--post-data=d=1", "--post-data d=1", "--post-data=", "--post-file=a.txt",
		"--method=DELETE", "--method DELETE", "--method=delete",
		"--method=PUT --body-data=b=1", "--method=PUT --body-file=a.txt", "--method=GET --body-data=b=1",
		"--spider --post-data=d=1",
		// wget takes a shortened option.
		"--post-d=d=1", "--post-f a.txt", "--body-d=b=1 --method=GET", "--meth=DELETE", "--me PUT",
		"--post-da x=1", "--post-fi=a.txt", "--body-da=b=1", "--body-fi=a.txt", "--meth DELETE",
		// And the same settings as a .wgetrc command.
		"-e post_data=d=1", "-epost-file=a.txt", "--execute=method=delete", "--exec=post_data=d=1",
	} {
		cases = append(cases, ruleCase{"wget -qO- " + opts + u, false, Unrecoverable, nil, nil})
	}
	for _, line := range []string{
		"wget --post-data=d=1" + u, "wget -q --spider --method=DELETE" + u,
		"echo $(wget -qO- --post-data=d=1" + u + ")",
		"find . -maxdepth 0 -exec wget -qO- --method=DELETE" + u + " \\;",
		// A shortened option is no read inside a substitution either.
		"echo $(wget -qO- --post-f a.txt" + u + ")",
		"echo $(wget -qO- --body-d=b=1" + u + ")",
		"echo $(wget -qO- --meth=DELETE" + u + ")",
		// curl, the same requests.
		"curl -s -d d=1" + u, "curl -sX DELETE" + u, "curl -s -X PUT -d b=1" + u,
	} {
		cases = append(cases, ruleCase{line, false, Unrecoverable, nil, nil})
	}
	for _, line := range []string{
		"wget -qO-" + u, "wget -qO- --method=GET" + u, "wget -qO- --method=get" + u, "wget -qO- --method=head" + u,
		"wget -q --spider" + u, "wget -qO- --header X-d:1" + u,
		// A value is not an option, though it looks like one.
		"wget -qO- --referer --post-data=d=1" + u,
		"echo $(wget -qO-" + u + ")",
		"curl -s" + u, "curl -sX GET" + u,
	} {
		cases = append(cases, ruleCase{line, false, Recoverable, nil, nil})
	}
	runRuleCases(t, cases)
}

// The warning says that data is sent, however the option is spelled.
func TestWgetSendIsNamed(t *testing.T) {
	const u = " http://example.com/x"
	named := func(line string) bool {
		res := New(t.TempDir()).Analyze(context.Background(), line)
		return slices.ContainsFunc(res.Issues, func(i Issue) bool { return i.Reason == wgetSendsWhy })
	}
	for _, opts := range []string{
		"--post-data=d=1", "--post-d=d=1", "--post-da x=1", "--post-fi=a.txt", "--body-da=b=1", "--body-fi a.txt",
		"--meth=DELETE", "--me PUT", "--method=GET --meth=DELETE",
	} {
		if line := "wget -qO- " + opts + u; !named(line) {
			t.Errorf("%q does not say it sends", line)
		}
	}
	// -b, -m and -p are letters, not shortened send options.
	for _, opts := range []string{"--meth=get", "--me=HEAD", "-b", "-m", "-p"} {
		if line := "wget -qO- " + opts + u; named(line) {
			t.Errorf("%q says it sends", line)
		}
	}
}

// A sending wget changes no file, but nothing may run it before the owner says yes:
// not as the producer of a pipe, not inside a substitution, not under find (#581).
func TestSendingWgetIsNeverRunAheadOfConsent(t *testing.T) {
	const send = "wget -qO- --post-data=d=1 http://example.com/x"
	for _, line := range []string{
		send + " | xargs rm",
		"env " + send + " | xargs rm",
		"rm $(" + send + ")",
		"echo \"$(" + send + ")\"",
		"for f in $(" + send + "); do rm \"$f\"; done",
		"find . -exec " + send + " \\;",
		"ls | xargs " + send,
		// A shortened send option is no read either.
		"echo $(wget -qO- --post-da=x=1 http://example.com/x)",
		"rm $(wget -qO- --body-fi a.txt http://example.com/x)",
		"find . -exec wget -qO- --post-da=x=1 http://example.com/x \\;",
		"ls | xargs wget -qO- --meth=DELETE http://example.com/x",
	} {
		var ran []string
		a := New(t.TempDir())
		a.Run = func(_ context.Context, _ string, argv []string) ([]byte, error) {
			ran = append(ran, strings.Join(argv, " "))
			if argv[0] == "find" { // one match, so that the inner command would run
				return []byte("0\t./a\x00"), nil
			}
			return nil, nil
		}
		res := a.Analyze(context.Background(), line)
		if res.ReadOnly() {
			t.Errorf("%q asks nothing", line)
		}
		for _, r := range ran {
			if strings.Contains(r, "wget") {
				t.Errorf("%q ran %q before consent", line, r)
			}
		}
	}
}
