package effects

import (
	"os"
	"path/filepath"
	"strings"
)

// gitRedirected reports whether the global options of a git command, the ones ahead
// of its subcommand, point it at a git directory or a working tree of their own:
// --git-dir, --work-tree, --config-env or -c naming core.worktree. repoRoot looks for
// a .git around the folder the command runs in, so for such a command it names a
// repository the command does not use (#393).
func gitRedirected(args []string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-C" || a == "--namespace" || a == "--exec-path" || a == "--super-prefix":
			i++
		case a == "-c" || a == "--config-env":
			i++
			if i < len(args) && strings.HasPrefix(strings.ToLower(args[i]), "core.worktree") {
				return true
			}
		case strings.HasPrefix(strings.ToLower(a), "--config-env=core.worktree"):
			return true
		case a == "--git-dir" || a == "--work-tree" || strings.HasPrefix(a, "--git-dir=") || strings.HasPrefix(a, "--work-tree="):
			return true
		case strings.HasPrefix(a, "-"):
		default:
			return false
		}
	}
	return false
}

// gitRepoElsewhere makes the command ask when git may use a repository or working
// tree other than the one found around the folder it runs in: it was named by an
// option or set in the environment the process runs in. A line that sets them itself is
// not a trusted line, so it asks already. The preview of
// what a reset, checkout, restore, switch, stash or clean overwrites is read from
// the repository around the folder, so it would list another one's files, or none.
// It reports whether it asked.
func (st *state) gitRepoElsewhere(c *call, what string) bool {
	switch {
	case gitRedirected(c.args):
		st.unresolved(c, "git is told which repository or working tree to use by --git-dir, --work-tree or core.worktree, which is not followed, so what "+what+" cannot be listed beforehand")
	case len(envValues("GIT_DIR", os.Environ(), st.a.Env)) > 0, len(envValues("GIT_WORK_TREE", os.Environ(), st.a.Env)) > 0,
		st.lineSetsGitRepo(c):
		st.unresolved(c, "GIT_DIR or GIT_WORK_TREE may be set, which is not followed, so what "+what+" cannot be listed beforehand")
	default:
		return false
	}
	return true
}

// gitWrittenDir is the folder "-C dir" names, as written: what staleWalk walks.
func gitWrittenDir(c *call, dir string) string {
	switch {
	case filepath.IsAbs(dir):
		return dir
	case dir == "":
		return c.sc.wd
	}
	// Not filepath.Join, which folds `..` before the link ahead of it is followed.
	return c.sc.wd + "/" + dir
}

// gitIndexRepo reports whether the repository found around wd, the one the index
// copy is of, is the one git uses for a command that changes the index. When it
// is not, or cannot be told, the command asks and the copy is not made: no
// repository around the folder where one is named by GIT_DIR or GIT_WORK_TREE
// (set by the line or the environment), a link in the folder's path made, replaced
// or left leading nowhere by an earlier part of the line, or a folder that is not there yet below a link into another repository.
// repoRoot resolves the links of a folder that exists, as git does (#335), and walks
// up the path as written for one that does not. With no repository found and none
// named, git fails by itself and there is nothing to ask about.
func (st *state) gitIndexRepo(c *call, dirOpt, wd, root, what string) bool {
	if st.gitRepoElsewhere(c, what) {
		return false
	}
	// wd has its links followed as the disk has them now, so the path git is given
	// is walked too: the line may re-point a link in it, or make what it leads to.
	if st.staleWalk(gitWrittenDir(c, dirOpt), true, true) {
		st.unresolved(c, "the folder is reached through a link this line changes, or one that leads nowhere yet, so what "+what+" cannot be listed beforehand")
		return false
	}
	// The folder is checked as written and with its links resolved: the line's
	// links are recorded under the resolved folder, so a session folder reached
	// through a link would miss them as written.
	for _, from := range []string{wd, resolvedPath(wd)} {
		for p := from; p != "/" && p != "."; p = filepath.Dir(p) {
			if dir, made := st.virt.madeAt(p); made && !dir || st.isLink(p) {
				st.unresolved(c, "the folder is reached through a link made on this line, which is not followed, so what "+what+" cannot be listed beforehand")
				return false
			}
		}
	}
	real := repoRoot(resolvedPath(wd))
	if root == "" && real == "" {
		if st.gitRepoBrought(wd) {
			st.unresolved(c, "the line puts a repository where git will look, so what "+what+" cannot be listed beforehand")
		}
		return false
	}
	if root == "" || real == "" || resolvedPath(root) != real {
		st.unresolved(c, "a link in the folder's path leads to another repository, so what "+what+" cannot be listed beforehand")
		return false
	}
	return true
}

// lineSetsGitRepo reports whether the line itself may have set GIT_DIR or
// GIT_WORK_TREE for this command: in front of it (GIT_DIR=x git ...), by an earlier
// export, or by something the analysis cannot see through. The process and caller
// environments are read separately, so this looks only at what the line did (#482).
func (st *state) lineSetsGitRepo(c *call) bool {
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE"} {
		if _, set, ok := c.sc.lookup(name, nil); !ok || set {
			return true
		}
	}
	return false
}

// gitProgramVars are the variables outside GIT_* that git reads to find a program to
// run, or the configuration that names one.
var gitProgramVars = []string{"PAGER", "EDITOR", "VISUAL", "SSH_ASKPASS", "HOME", "XDG_CONFIG_HOME"}

// gitVarSet reports whether git run in sc may see such a variable, or any GIT_*
// one, as the line rather than the user left it. Which of them name a program or a
// file to write is git's to change, so none is allowed by name (#552).
func gitVarSet(sc *scope) bool { return sc.envDiffers(gitProgramVars, "GIT_") }

// gitRepoBrought reports whether the line can make a repository that already
// exists the one git finds from wd, which has none now: it moves a folder to wd or
// above it, moves, links or writes a .git there, or moves or links something into a
// .git there. A repository the line makes or copies is a new one, which undo
// removes.
func (st *state) gitRepoBrought(wd string) bool {
	moved := func(p string) bool {
		if _, ok := st.virt.movedHere(p); ok {
			return true
		}
		_, _, ok := st.virt.movedOrigin(p)
		return ok
	}
	for _, from := range []string{wd, resolvedPath(wd)} {
		for p := from; ; p = filepath.Dir(p) {
			git := filepath.Join(p, ".git")
			dir, made := st.virt.madeAt(git)
			if moved(p) || moved(git) || made && !dir || st.virt.broughtBelow(git) {
				return true
			}
			if p == "/" || p == "." {
				break
			}
		}
	}
	return false
}

// broughtBelow reports whether a move or a symlink of the line put something below
// dir. git writes through a linked index, so a .git made of another repository's
// parts changes that repository.
func (o *overlay) broughtBelow(dir string) bool {
	below := canonSpelling(dir) + "/"
	for p := range o.movedFrom {
		if strings.HasPrefix(p, below) {
			return true
		}
	}
	for p := range o.links {
		if strings.HasPrefix(canonSpelling(p), below) {
			return true
		}
	}
	return false
}
