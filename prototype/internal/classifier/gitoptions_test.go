package classifier

import "testing"

// #315: git's own options between "git" and the subcommand hid it from the list.
func TestGitOwnOptionsDoNotHideCleanOrReset(t *testing.T) {
	for _, opts := range []string{
		"-C sub", "-C sub -C ..", `-C "my dir"`, `-C 'a;b'`, `-C my\ dir`, `-C "$(pwd)"`,
		"-c core.excludesFile=/dev/null", "-c core.quotePath=false", `-c user.name="a b"`,
		"--git-dir=.git", "--git-dir .git --work-tree .", "--no-pager", "-P", "--namespace x",
	} {
		clean, reset := "git "+opts+" clean -fdq", "git "+opts+" reset -q --hard HEAD~1"
		if v, _ := Classify(clean); v != Irreversible || !IsGitCleanForce(clean) {
			t.Errorf("%q: verdict %v, clean force %v", clean, v, IsGitCleanForce(clean))
		}
		if v, _ := Classify(reset); v != Irreversible || !IsOptionedGitResetHard(reset) || IsGitResetHard(reset) {
			t.Errorf("%q: verdict %v, optioned %v, plain %v", reset, v, IsOptionedGitResetHard(reset), IsGitResetHard(reset))
		}
	}
	for _, line := range []string{
		"git -C sub status", "git -c a=b log --grep clean", "git commit -m 'reset --hard'",
		"git checkout clean -f", "git -C sub clean -n", "git -C sub reset --soft HEAD~1",
		"git log; echo clean -f", "git -C sub status | grep reset --hard",
	} {
		if IsGitCleanForce(line) || IsGitResetHard(line) || IsOptionedGitResetHard(line) {
			t.Errorf("%q read as a git clean or reset", line)
		}
	}
	if IsOptionedGitResetHard("git reset --hard") || !IsGitResetHard("git reset --hard") {
		t.Error("a plain reset read as one with options")
	}
}
