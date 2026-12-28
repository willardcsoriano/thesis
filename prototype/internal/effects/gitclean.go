package effects

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// git clean is resolved by its own dry run, and an empty listing means "removes
// nothing". So the command line is read the way git reads it, an option this
// does not know is unresolved rather than dropped, and so is a dry run whose
// output cannot be read or which failed.

// cleanCmd is the part of a git clean command line after the subcommand.
type cleanCmd struct {
	dry      bool     // -n or --dry-run: nothing is removed
	opts     []string // the options that decide what is removed
	operands []string
}

// parseClean reads git clean's arguments. It reports the first argument it does
// not know, which includes abbreviated and negated forms other than those below.
func parseClean(args []string) (cmd cleanCmd, unknown string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			cmd.operands = append(cmd.operands, args[i+1:]...)
			return cmd, ""
		case a == "--dry-run":
			cmd.dry = true
		case a == "--force":
			cmd.opts = append(cmd.opts, a)
		case a == "--quiet", a == "--no-quiet", a == "--interactive", a == "--no-interactive":
			// Quiet would silence the listing. Interactive only narrows what is
			// removed, so the full listing covers it.
		case a == "--exclude" && i+1 < len(args):
			i++
			cmd.opts = append(cmd.opts, "--exclude="+args[i])
		case strings.HasPrefix(a, "--exclude="):
			cmd.opts = append(cmd.opts, a)
		case len(a) > 1 && a[0] == '-' && a[1] != '-':
		cluster:
			for j := 1; j < len(a); j++ {
				switch a[j] {
				case 'n':
					cmd.dry = true
				case 'q', 'i':
				case 'd', 'x', 'X', 'f': // -ff also removes nested repositories
					cmd.opts = append(cmd.opts, "-"+string(a[j]))
				case 'e':
					// The rest of the cluster, or else the next argument, is the
					// pattern, whatever it looks like.
					pat := a[j+1:]
					if pat == "" {
						if i+1 >= len(args) {
							return cmd, a
						}
						i++
						pat = args[i]
					}
					cmd.opts = append(cmd.opts, "--exclude="+pat)
					break cluster
				default:
					return cmd, a
				}
			}
		case strings.HasPrefix(a, "-") && a != "-":
			return cmd, a
		default:
			cmd.operands = append(cmd.operands, a)
		}
	}
	return cmd, ""
}

// cleanDir follows the options before the subcommand to the folder git clean runs
// in. Only -C and the pager options are followed: any other (-c, --git-dir,
// --work-tree) can change what is removed.
func cleanDir(c *call, globals []string) (dir, unknown string) {
	dir = c.sc.wd
	for i := 0; i < len(globals); i++ {
		switch a := globals[i]; {
		case a == "-C" && i+1 < len(globals):
			i++
			if to := globals[i]; to != "" {
				dir = gitChdir(c, dir, to)
			}
		case a == "--no-pager", a == "-P", a == "-p", a == "--paginate":
		default:
			return "", a
		}
	}
	return dir, ""
}

func (st *state) gitClean(c *call, rest []string) {
	wd, unknown := cleanDir(c, c.args[:len(c.args)-len(rest)-1])
	cmd, u := parseClean(rest)
	if unknown == "" {
		unknown = u
	}
	if unknown != "" {
		st.unresolved(c, "git clean with "+unknown+", which is not modelled")
		return
	}
	if cmd.dry {
		return
	}
	// The words above were read by the analysis, not by bash, and two spellings are
	// read differently (#485). Bash keeps a carriage return as an ordinary
	// character in a word, so -e keep<CR>zz is one pattern, where the parser ends
	// the word there. And bash expands a tilde after = or : in a word that starts
	// like an assignment (-e a=~), where the analysis keeps it as typed. Neither
	// reading can be told apart from the source cheaply, so a clean whose source
	// holds one is not listed beforehand.
	if strings.Contains(c.src, "\r") || strings.Contains(c.src, "=~") || strings.Contains(c.src, ":~") {
		st.unresolved(c, "git clean with a carriage return or a tilde after = or : in its words, which the shell may read differently from the analysis")
		return
	}
	// The dry run below is made before the line runs. Rather than model what the
	// rest of the line can change about it, it is trusted only for a line that
	// can change nothing (#314). The listing still names what would be removed
	// now, so it is read either way.
	if st.gitRepoElsewhere(c, "git clean removes") {
		return
	}
	st.requireTrustedLine(c, "git clean removes")
	root := repoRoot(wd)
	if root == "" {
		return
	}
	// The listing is read, so it is asked for untranslated and with every unusual
	// name quoted. The shell reports the exit status, which the resolver does not.
	argv := []string{"bash", "-c", `LC_ALL=C "$@"; echo "` + dryStatus + `$?"`, "_"}
	argv = append(argv, gitSafe...)
	argv = append(argv, "-c", "core.quotePath=true", "clean", "-n")
	argv = append(argv, cmd.opts...)
	argv = append(append(argv, "--"), cmd.operands...)
	sc := c.sc.clone()
	sc.wd = wd
	cc := *c
	cc.sc = sc
	raw, ok := st.dry(&cc, argv)
	if !ok {
		return
	}
	if !st.plainGitDir(&cc, root) {
		st.unresolved(c, "the repository's git directory or exclude file is not a plain file under .git, so what git clean removes cannot be listed beforehand")
	}
	out, status := splitStatus(raw)
	if status != "0" {
		st.unresolved(c, "git clean's dry run failed (exit status "+status+"), so what it removes cannot be listed beforehand")
		return
	}
	for _, l := range lines(out) {
		p, found := strings.CutPrefix(l, "Would remove ")
		if !found {
			if !strings.HasPrefix(l, "Would skip repository ") && l != "Would refuse to remove current working directory" {
				st.unresolved(c, "git clean's dry run printed a line that was not understood")
			}
			continue
		}
		if strings.HasPrefix(p, `"`) {
			name, err := strconv.Unquote(p)
			if err != nil {
				st.unresolved(c, "git clean's dry run printed a name that was not understood")
				continue
			}
			p = name
		}
		st.add(c, Effect{Kind: Remove, Path: filepath.Join(wd, strings.TrimSuffix(p, "/"))})
	}
}

// requireTrustedLine makes the command ask unless the line is one that its
// listing of what it changes, made before the line runs, can be trusted for (#314).
// The same holds for git reset --hard, checkout, restore, switch and stash, which
// list what they put back the same way (#318).
func (st *state) requireTrustedLine(c *call, what string) {
	if !st.lineTrustsClean() {
		st.unresolved(c, "the line holds more than this one git command that lists what it changes beforehand, cd and read-only commands, so what "+what+" cannot be listed beforehand")
	}
}

// gitIndexChange lists the index write of git add, rm --cached or mv. Where the
// index cannot be copied, the command asks without giving up the line's other
// copies: it changes nothing else in the tree (review of #591).
func (st *state) gitIndexChange(c *call, dirOpt, wd, root, what string) {
	n := len(st.an.Issues)
	if st.gitIndexRepo(c, dirOpt, wd, root, what+" changes the index") {
		st.askUntrustedIndex(c, what+" changes")
		st.gitIndexWrite(c, wd)
	}
	for i := n; i < len(st.an.Issues); i++ {
		if st.an.Issues[i].Kind == IssueUnresolved {
			st.an.Issues[i].Kind = IssueUnfollowed
		}
	}
}

// askUntrustedIndex asks about a change to the index on a line requireTrustedLine
// would not trust. What the command changes is still listed, so the ask keeps the
// line's copies (review of #591).
func (st *state) askUntrustedIndex(c *call, what string) {
	if !st.lineTrustsClean() {
		st.issue(IssueUnfollowed, c.src, what+" the index on a line that holds more than this one git command, cd and read-only commands")
	}
}

// shellState are the builtins of the read-only set that can change what a later
// command on the line does, or run one, and the editors, which can write.
var shellState = setOf(`trap set shopt unset read mapfile readarray getopts alias unalias hash let shift
return exit break continue history fc vi vim nano emacs code subl mate gedit kate`)

// lineTrustsClean reports whether the line as typed holds nothing but cd,
// read-only commands and one git clean, reset, checkout, restore, switch or stash
// that changes files, joined by ; or &&. A loop,
// a substitution, a pipe, a background job, a redirect to a file, an assignment,
// a wrapper and a nested script are all outside that.
func (st *state) lineTrustsClean() bool {
	if st.depth != 0 {
		return false
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(st.src), "")
	if err != nil {
		return false
	}
	cleans := 0
	var plain func(*syntax.Stmt) bool
	plain = func(s *syntax.Stmt) bool {
		if s.Background || s.Coprocess || s.Negated || !harmlessRedirs(s.Redirs) {
			return false
		}
		switch x := s.Cmd.(type) {
		case *syntax.BinaryCmd:
			return x.Op == syntax.AndStmt && plain(x.X) && plain(x.Y)
		case *syntax.CallExpr:
			if len(x.Assigns) > 0 || len(x.Args) == 0 {
				return false
			}
			words := make([]string, len(x.Args))
			literal := true
			for i, w := range x.Args {
				text, known, inert := inertWord(w.Parts)
				if !inert || i == 0 && !known {
					return false
				}
				words[i], literal = text, literal && known
			}
			name, args := words[0], words[1:]
			if name == "git" {
				switch _, sub, rest := gitSplit(args); sub {
				case "clean":
					if cmd, unknown := parseClean(rest); unknown != "" || !cmd.dry {
						cleans++
					}
					return true
				case "reset", "checkout", "restore", "switch", "stash":
					if !readOnlyForm(name, args, literal) {
						cleans++
					}
					return true
				case "add", "stage", "mv", "rm":
					// These change the index, which is copied (#432), and a plain git rm
					// also removes files the copy does not list, so each counts as a
					// change the listing is not made for, unless it is only a dry run.
					if gitDryRun(rest) {
						return true
					}
					cleans++
					return true
				}
			}
			switch {
			case name == "cd":
				return true
			case shellState[name], name == "env" && len(args) > 0:
				return false
			case (name == "printf" || name == "test" || name == "[") && slices.Contains(args, "-v"):
				return false // -v assigns, or evaluates a subscript
			}
			return readOnlyForm(name, args, literal)
		}
		return false
	}
	for _, s := range f.Stmts {
		if !plain(s) {
			return false
		}
	}
	return cleans == 1
}

// inertWord reports whether expanding a word can run or assign nothing, and its
// text when that is known without expanding it.
func inertWord(parts []syntax.WordPart) (text string, known, inert bool) {
	known = true
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			text += p.Value
			known = known && !strings.ContainsAny(p.Value, `*?[{\`) || p.Value == "[" || p.Value == "]"
		case *syntax.SglQuoted:
			text += p.Value
			known = known && !p.Dollar
		case *syntax.DblQuoted:
			t, k, ok := inertWord(p.Parts)
			if !ok {
				return "", false, false
			}
			text, known = text+t, known && k
		case *syntax.ParamExp:
			if p.Excl || p.Length || p.Width || p.Index != nil || p.Slice != nil || p.Repl != nil || p.Exp != nil || p.Names != 0 {
				return "", false, false
			}
			known = false
		default:
			return "", false, false
		}
	}
	return text, known, true
}

// harmlessRedirs allows only redirects that write no file.
func harmlessRedirs(redirs []*syntax.Redirect) bool {
	for _, r := range redirs {
		if r.Word == nil {
			return false
		}
		to := r.Word.Lit()
		null := to == "/dev/null"
		dup := r.Op == syntax.DplOut && (to == "1" || to == "2" || to == "-")
		if !null && !dup {
			return false
		}
	}
	return true
}

// plainGitDir reports whether git keeps this repository in the .git directory at
// its root, with info/exclude a plain file there. Elsewhere, what an ignore
// check reads is not where the line's other parts would be judged to reach.
func (st *state) plainGitDir(c *call, root string) bool {
	raw, ok := st.dry(c, append(append([]string{}, gitSafe...), "rev-parse", "--git-dir", "--git-common-dir"))
	if !ok {
		return false
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}
	dot := filepath.Join(real(root), ".git")
	dirs := lines(raw)
	if len(dirs) != 2 {
		return false
	}
	for _, d := range dirs {
		if real(absIn(c.sc, d)) != dot {
			return false
		}
	}
	for _, f := range []struct {
		path string
		dir  bool
	}{{dot, true}, {filepath.Join(dot, "info"), true}, {filepath.Join(dot, "info", "exclude"), false}} {
		info, err := os.Lstat(f.path)
		if errors.Is(err, fs.ErrNotExist) && f.path != dot {
			continue
		}
		if err != nil || f.dir && !info.IsDir() || !f.dir && !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}
