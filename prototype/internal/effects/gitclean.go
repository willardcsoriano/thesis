package effects

import (
	"iter"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
			switch to := globals[i]; {
			case to == "":
			case filepath.IsAbs(to) || dir == c.sc.wd:
				dir = c.abs(to)
			default:
				dir = filepath.Join(dir, to)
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
	c.cleanOnly = true
	root := repoRoot(wd)
	if cmd.dry || root == "" {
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
	// The listing below still names what would be removed now; when the line can
	// change that first, it is not the whole answer.
	if why := st.cleanStale(&cc, root); why != "" {
		st.unresolved(c, why+", so what git clean removes cannot be listed beforehand")
	}
	defer func() { st.virt.previews++ }()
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

// previewStale is cleanStale for git reset --hard, checkout, restore and stash:
// what they put back is listed from the index and HEAD before the line, so any
// earlier change but a plain removal of something git does not read counts (#318).
// An earlier git clean does not: it removes only files those commands leave alone.
func (st *state) previewStale(c *call, root string) string {
	switch {
	case st.virt.stale:
		return "an earlier part of the line can change the index, the files git compares or its settings"
	case changesGitEnv(c.sc):
		return "the line sets variables that decide which repository, index or settings git reads"
	}
	return st.removesGitInput(c, root)
}

// cleanStale says why what git clean finds when it runs may differ from what its
// dry run found before the line, or "" when it cannot. It does not model the
// change: anything but a plain removal of something git does not read counts.
func (st *state) cleanStale(c *call, root string) string {
	switch {
	case st.virt.stale:
		return "an earlier part of the line can change files or git's settings"
	case st.virt.previews > 0:
		return "an earlier git clean, reset, checkout, restore or stash on the line changes files first"
	case changesGitEnv(c.sc):
		return "the line sets variables that decide which settings git reads"
	}
	return st.removesGitInput(c, root)
}

// removesGitInput says which file an earlier part of the line removes that git
// reads when it decides what a command changes, or "" when none: an ignore or
// attributes file, anything in a git directory, or a file git takes settings from.
func (st *state) removesGitInput(c *call, root string) string {
	if len(st.virt.removed) == 0 {
		return ""
	}
	// Removing an ignore file, anything in a git directory, or a file git takes
	// settings from changes what counts as ignored.
	raw, ok := st.dry(c, append(append([]string{}, gitSafe...), "config", "--list", "--show-origin", "-z"))
	if !ok {
		return "git's settings could not be read"
	}
	home, _, _ := c.sc.lookup("HOME", st.a.Env)
	xdg, _, _ := c.sc.lookup("XDG_CONFIG_HOME", st.a.Env)
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	abs := func(p string) string {
		if rest, tilde := strings.CutPrefix(p, "~/"); tilde {
			return filepath.Join(home, rest)
		}
		if !filepath.IsAbs(p) {
			return filepath.Join(root, p)
		}
		return filepath.Clean(p)
	}
	read := []string{filepath.Join(xdg, "git", "ignore")}
	var gitDirs []string
	fields := strings.Split(string(raw), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		if file, ok := strings.CutPrefix(fields[i], "file:"); ok {
			read = append(read, abs(file))
			if filepath.Base(file) == "config" && !filepath.IsAbs(file) {
				gitDirs = append(gitDirs, filepath.Dir(abs(file)))
			}
		}
		if key, value, _ := strings.Cut(fields[i+1], "\n"); key == "core.excludesfile" && value != "" {
			read = append(read, abs(value))
		}
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}
	for _, f := range read {
		read = append(read, real(f))
	}
	within := func(p, dir string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }
	for removed := range st.virt.removed {
		for _, p := range []string{removed, filepath.Join(real(filepath.Dir(removed)), filepath.Base(removed))} {
			hit := filepath.Base(p) == ".gitignore" || filepath.Base(p) == ".gitattributes" || slices.Contains(strings.Split(p, "/"), ".git")
			hit = hit || slices.ContainsFunc(read, func(f string) bool { return within(f, p) })
			hit = hit || slices.ContainsFunc(gitDirs, func(d string) bool { return within(p, d) })
			if hit {
				return "an earlier part of the line removes " + removed + ", which git reads"
			}
		}
	}
	return ""
}

// changesGitEnv reports whether the line has changed where git finds its
// settings or repository.
func changesGitEnv(sc *scope) bool {
	if sc.everything || sc.envUnknown || sc.touchesVar("HOME") || sc.touchesVar("XDG_CONFIG_HOME") {
		return true
	}
	for _, names := range []iter.Seq[string]{maps.Keys(sc.vars), maps.Keys(sc.unset), maps.Keys(sc.unknown)} {
		for k := range names {
			if strings.HasPrefix(k, "GIT_") {
				return true
			}
		}
	}
	return false
}
