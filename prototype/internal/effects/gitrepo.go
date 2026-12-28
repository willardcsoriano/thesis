package effects

import (
	"os"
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
