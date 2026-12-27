package effects

import "testing"

// Each of these can write, change the system, or run a program, so none may be
// taken as read-only.
func TestWritingFormsAsk(t *testing.T) {
	for _, cmd := range []string{
		// reported
		"vim -es +%d +wq a.txt",
		"sdiff -o a.txt logs/x.log a.txt",
		"git -C src diff --output=main.go",
		"tree -o a.txt",
		"git -C src branch -f side HEAD",
		"emacs --batch a.txt -f save-buffer",
		"history -w a.txt",
		"sar -o a.txt 1 1",
		"less -O a.txt logs/x.log",
		"info -o a.txt ls",
		"git log --output=a.txt",
		"git worktree remove --force wt",
		"git tag -f v1",
		"git submodule deinit -f --all",
		// other writers and spellings
		"vim -c '%d|wq' a.txt",
		"vim '+/x|!rm a.txt' a.txt",
		"vim -s keys a.txt",
		"vim -V9a.txt a.txt",
		"echo ':%d' | vim a.txt",
		"vim a.txt <<EOF\n:wq\nEOF",
		"{ vi a.txt; } < logs/x.log",
		"emacs -batch -l x.el",
		"code --install-extension x",
		"subl --command build",
		"less -So a.txt logs/x.log",
		"less --log-f=a.txt logs/x.log",
		"less '+!rm a.txt' logs/x.log",
		"less +s logs/x.log",
		"man -P 'rm a.txt' ls",
		"man --html=rm ls",
		"tree -R -L 2",
		"sdiff --outp=a.txt a.txt logs/x.log",
		"sort --outp=a.txt logs/x.log",
		"sort --compress-program=rm logs/x.log",
		"rg --pre rm x",
		"ag --pager 'rm a.txt' x",
		"zstdcat -o a.txt x.zst",
		"file -C -m a.txt",
		"history -a",
		"ss -K dst 10.0.0.1",
		"dmesg -C",
		"date -s 2030-01-01",
		"date --se=2030-01-01",
		"date 010100002030",
		"hostname -F a.txt",
		"git show --output a.txt HEAD",
		"git grep -Orm x",
		"git grep --open-files-in-pag=rm x",
		"git ls-remote --upload-pack='rm a.txt' .",
		"git branch --forc side HEAD",
		"git worktree prune",
		"git worktree add -B side ../wt",
		"git submodule foreach 'rm a.txt'",
		"git notes remove HEAD",
		"git remote prune origin",
		"git fetch --prune",
		"git fetch . +main:side",
		"git fsck --lost-found",
		"git push --receive-pack='rm a.txt' . main",
		"less $'+/a\\r!touch x\\r' a.txt",
		"less $'--lesskey-content=#env\\nLESSOPEN=|cmd %s' a.txt",
		"less -k keys a.txt",
		"man -C cfg ls",
		"jobs -x rm a.txt",
		"git notes --ref review remove HEAD",
		"git branch -v -D side",
		"git branch -a -C master side",
		"git branch -v --del side",
		"git branch -v -u origin/main",
		"git remote -v remove origin",
		"date -u -I 010100002030",
		"date -us 2030-01-01",
		"hostname --fil=a.txt",
		"less -p $'a\\r!touch x\\r' a.txt",
		"less $'-pa\\r!touch x\\r' a.txt",
		"less $'-Sp' $'a\\r!touch x\\r' a.txt",
		"less $'--pattern=a\\r!touch x\\r' a.txt",
		"less --PATTERN $'a\\r!touch x\\r' a.txt",
		"less '-Pfoo$+!touch x' a.txt",
		"less -P 'foo$Ox' a.txt",
		"git tag --del v1",
		// #465: the value of an option is not an option, and a stash's message
		// may be a word that looks like a subcommand or an option.
		"git tag --cleanup --list -d v1",
		"git tag --cleanup --format -d v1",
		"git tag --cleanup -l -d v1",
		"git tag --clean --list -d v1",
		"git tag -m -l -d v1",
		"git tag -F -l -d v1",
		"git tag -u -l -d v1",
		"git switch --orphan fresh",
		"git switch --orph fresh",
		"git switch --orphan=fresh",
		"git stash -m -- -u",
		"git stash push --pathspec-from-file=paths.txt",
		"git notes edit -m '' HEAD",
		"git remote set-url -d origin x",
		"git remote rename -d origin other",
		"git remote rename origin other",
		"git remote set-head -d origin",
		"git remote set-head origin --del",
	} {
		t.Run(cmd, func(t *testing.T) {
			an := analyze(t, fixture(t), cmd, true)
			if v := an.Verdict(); v.Class == Recoverable {
				t.Errorf("%q is called %s; effects %v", cmd, v.Class, an.Effects)
			}
		})
	}
}

// The reading forms of the same commands still pass without a question.
func TestReadingFormsStillRun(t *testing.T) {
	for _, cmd := range []string{
		"vim a.txt", "vim -R +12 a.txt", "git log | vim -", "emacs -nw a.txt", "code -g a.txt",
		"sdiff a.txt logs/x.log", "tree -L 2", "less -S +F logs/x.log", "less +/error logs/x.log",
		"man ls", "man -P cat ls", "history", "sar 1 1", "info ls", "rg --pretty x", "zstdcat x.zst",
		"file a.txt", "date -u +%s", "date -d yesterday", "date -Iseconds", "hostname -f", "ss -tlnp",
		"git log --oneline", "git diff --output-indicator-new=x", "git grep -n x", "git branch -a",
		"git tag -l", "git worktree list", "git submodule status", "git fetch origin main",
		"git branch side", "git tag v2",
		"jobs -l", "git remote -v", "git branch -v", "git branch -r --contains HEAD", "date -r a.txt +%s", "date -uIseconds",
		"less -p 'end$' a.txt", "less -pmain a.txt", "git branch --sort -committerdate", "git branch -a --sort -committerdate",
		"git tag -l --sort -v:refname", "git tag --sort -creatordate",
		"git tag --cleanup=strip -l", "git tag -l --points-at HEAD", "git tag --format -l", "git stash list", "git stash show", "git remote set-head origin -a",
	} {
		t.Run(cmd, func(t *testing.T) {
			an := analyze(t, fixture(t), cmd, true)
			if v := an.Verdict(); v.Class != Recoverable {
				t.Errorf("%q: class %s, issues %v", cmd, v.Class, an.Issues)
			}
		})
	}
}
