package effects

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestShortenedLongOptions(t *testing.T) {
	runRuleCases(t, []ruleCase{
		{"mv --target-directory=logs a.txt", false, Recoverable, []string{"create logs/a.txt"}, nil},
		// cp, mv, ln and install expand a shortened option themselves (#565).
		{"mv --target-dir=logs a.txt", false, Recoverable, []string{"create logs/a.txt"}, nil},
		{"mv --no-clob a.txt b.txt", false, Recoverable, nil, nil},
		{"sort --outp=b.txt a.txt", false, Unrecoverable, nil, nil},
		{"sed --in-pl s/a/b/ a.txt", false, Unrecoverable, nil, nil},
		// Judged read-only before, as sed was with the option it did not know.
		{"sed --in-pla=.bak s/a/b/ a.txt", false, Unrecoverable, nil, nil},
		{`find . -name a.txt -exec sed --in-pl s/a/b/ {} +`, false, Unrecoverable, nil, nil},
		{"echo a.txt | xargs sed --in-pl s/a/b/", false, Unrecoverable, nil, nil},
		{"mkdir --par new/sub", false, Unrecoverable, nil, nil},
		{"touch --no-cr a.txt", false, Unrecoverable, nil, nil},
		// The rules that read every prefix of an option keep reading it.
		{"rm --recurs logs", false, RecoverableWithCapture, []string{"remove logs"}, nil},
		{"chmod --rec 600 src", false, RecoverableWithCapture, nil, nil},
		// After --, nothing is an option.
		{"touch -- --nonsense", false, Recoverable, []string{"create --nonsense"}, nil},
		{"touch --help", false, Recoverable, nil, nil},
	})
}

// Some curl builds take the start of a long option as the whole of it, so a start of
// one the rule reads asks, whatever the installed curl does with it.
func TestShortenedCurlOptions(t *testing.T) {
	runRuleCases(t, []ruleCase{
		{"curl -s --outpu a.txt http://example.com/x", false, Unrecoverable, nil, nil},
		{"curl -s --remote-n http://example.com/a.txt", false, Unrecoverable, nil, nil},
		{"curl -s --cookie-j a.txt http://example.com/x", false, Unrecoverable, nil, nil},
		{"curl -s --dat x http://example.com/x", false, Unrecoverable, nil, nil},
		// Whole options, two of them also the start of a longer one.
		{"curl -s --output a.txt http://example.com/x", false, RecoverableWithCapture, []string{"write a.txt"}, nil},
		{"curl -s --cookie k=v http://example.com/x", false, Recoverable, nil, nil},
		// An option the rule does not read is not asked about.
		{"curl --silent --fail --location http://example.com/x", false, Recoverable, nil, nil},
	})
}

// rsync is left out of the check on shortened options because it rejects one.
func TestRsyncTakesNoAbbreviation(t *testing.T) {
	if _, err := exec.LookPath("rsync"); err != nil {
		t.Skip("rsync is not installed")
	}
	cmd := exec.Command("rsync", "--dry-ru", "a", "b")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "HOME="+cmd.Dir, "LC_ALL=C")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "unknown") {
		t.Errorf("rsync took --dry-ru: err %v\n%s", err, out)
	}
}
