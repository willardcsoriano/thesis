package effects

import (
	"path/filepath"
	"strings"
)

// gitInitValued are the options of git init that take the next word as their value
// when it is not attached with "=". The value may begin with a dash, so it is
// skipped rather than read as an option or the folder.
var gitInitValued = setOf(`-b --initial-branch --object-format --ref-format`)

// gitInit records what git init makes: the .git folder, and the folder itself when
// it does not exist yet (git init NEW makes it). A folder that already holds a
// repository is only reinitialised, which adds nothing to take back, so it is left
// alone (#486). Forms that put the repository somewhere else or fill it from a
// template are not modelled, so they ask.
func (st *state) gitInit(c *call, wd string, rest []string) {
	if st.gitRepoElsewhere(c, "git init creates") {
		return
	}
	// A line that sets GIT_DIR or GIT_WORK_TREE itself (a prefix assignment, an
	// export, env) names a place git init is not followed to.
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE"} {
		_, set := c.sc.vars[name]
		_, unknown := c.sc.unknown[name]
		if set || unknown {
			st.unresolved(c, name+" is set on the line, which is not followed, so what git init creates cannot be listed beforehand")
			return
		}
	}
	var operands []string
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case a == "--":
			operands = append(operands, rest[i+1:]...)
			i = len(rest)
		case a == "--bare", a == "--separate-git-dir", strings.HasPrefix(a, "--separate-git-dir="),
			a == "--template", strings.HasPrefix(a, "--template="):
			st.unresolved(c, "git init "+strings.SplitN(a, "=", 2)[0]+" puts the repository, or what fills it, somewhere that is not followed")
			return
		case gitInitValued[a]:
			i++
		case strings.HasPrefix(a, "--initial-branch="), strings.HasPrefix(a, "--object-format="),
			strings.HasPrefix(a, "--ref-format="), strings.HasPrefix(a, "--shared"),
			a == "-q", a == "--quiet":
		case strings.HasPrefix(a, "-b") && len(a) > 2 && a[2] != '-':
			// -bmain: the branch name attached to the option.
		case strings.HasPrefix(a, "-") && a != "-":
			st.unresolved(c, "git init "+a+" is not an option the analysis knows, so what it creates is not known")
			return
		default:
			operands = append(operands, a)
		}
	}
	if len(operands) > 1 {
		st.unresolved(c, "git init was given more than one folder")
		return
	}
	dir := wd
	if len(operands) == 1 {
		sc := c.sc.clone()
		sc.wd = wd
		cc := *c
		cc.sc = sc
		dir = cc.abs(operands[0])
	}
	// The folder and its missing parents are made first, shallowest first.
	var missing []string
	for q := dir; ; q = filepath.Dir(q) {
		if _, ok := st.lstat(q); ok || q == "/" || q == "." {
			break
		}
		missing = append(missing, q)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		st.add(c, Effect{Kind: Create, Path: missing[i], Dir: true})
	}
	if git := filepath.Join(dir, ".git"); !st.exists(git) {
		st.add(c, Effect{Kind: Create, Path: git, Dir: true})
	}
}
