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

// curl and rsync are left out of the check on shortened options because they reject one.
func TestCommandsThatTakeNoAbbreviation(t *testing.T) {
	for _, argv := range [][]string{
		{"curl", "--outpu", "out", "http://127.0.0.1:9/"},
		{"rsync", "--dry-ru", "a", "b"},
	} {
		if _, err := exec.LookPath(argv[0]); err != nil {
			t.Skipf("%s is not installed", argv[0])
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), "HOME="+cmd.Dir, "LC_ALL=C")
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "unknown") {
			t.Errorf("%s took %s: err %v\n%s", argv[0], argv[1], err, out)
		}
	}
}
