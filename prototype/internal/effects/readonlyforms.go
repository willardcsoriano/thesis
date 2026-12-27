package effects

import (
	"regexp"
	"slices"
	"strings"
)

// writingForms are the commands of the read-only set that have an option or mode
// which writes a file, changes the system, or runs another program. Each reports
// whether args may select one. A command that does is not in the read-only form,
// no rule covers it, and so it asks. The checks err towards asking: a letter
// anywhere in a cluster counts, and so does any abbreviation of a long option.
var writingForms = map[string]func(args []string) bool{
	"file":    writingOption("C", "compile"),
	"ss":      writingOption("KD", "kill", "diag"),
	"lsof":    writingOption("D"),
	"blkid":   writingOption("cg", "cache-file", "garbage-collect"),
	"dmesg":   writingOption("CcDEn", "clear", "read-clear", "console-off", "console-on", "console-level"),
	"history": writingOption("wa"),
	"info":    writingOption("o", "output", "dribble"),
	"tree":    writingOption("oR"), // -R writes 00Tree.html into each directory
	"sdiff":   writingOption("o", "output", "diff-program"),
	"sar":     writingOption("o"),
	"lastlog": writingOption("CS", "clear", "set"),
	"zstdcat": writingOption("o", "output", "rm"),
	"jobs":    writingOption("x"), // jobs -x runs a command
	"ag":      writingOption("", "pager"),
	"ack":     writingOption("", "pager", "ackrc"),
	"rg":      ripgrepRuns,
	"man":     manRuns,
	"less":    lessWrites,
	"date":    dateSets,
	"hostname": func(args []string) bool {
		return len(parseOpts(args, "F", "file").operands) > 0 || hasShort(args, "Fb") || hasLong(args, "file", "boot")
	},
	"vi":    vimMayWrite,
	"vim":   vimMayWrite,
	"emacs": onlyOpens(`-nw|--no-window-system|-q|-Q|--quick|--no-init-file|--no-splash`),
	"code":  editorMayAct,
	"subl":  editorMayAct,
	"mate":  editorMayAct,
	"gedit": editorMayAct,
	"kate":  editorMayAct,
}

// writingOption matches any of the short letters, or any of the long options.
func writingOption(short string, long ...string) func([]string) bool {
	return func(args []string) bool { return hasShort(args, short) || hasLong(args, long...) }
}

// options returns the arguments before "--".
func options(args []string) []string {
	if i := slices.Index(args, "--"); i >= 0 {
		return args[:i]
	}
	return args
}

// hasShort reports whether a single-dash argument contains one of the letters.
func hasShort(args []string, letters string) bool {
	for _, a := range options(args) {
		if len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsAny(a[1:], letters) {
			return true
		}
	}
	return false
}

// hasLong reports whether an argument is one of the long options, or an
// abbreviation of one.
func hasLong(args []string, names ...string) bool {
	for _, a := range options(args) {
		given, ok := strings.CutPrefix(a, "--")
		given, _, _ = strings.Cut(given, "=")
		if !ok || given == "" {
			continue
		}
		for _, n := range names {
			if strings.HasPrefix(n, given) {
				return true
			}
		}
	}
	return false
}

// ripgrepRuns matches the options that name a program for rg to run. rg takes no
// abbreviations, and --pretty must not match --pre.
func ripgrepRuns(args []string) bool {
	for _, a := range options(args) {
		name, _, _ := strings.Cut(a, "=")
		if name == "--pre" || name == "--hostname-bin" {
			return true
		}
	}
	return false
}

// manRuns matches the options that name a program for man to run. Naming cat as
// the pager is the usual way to print a page, and runs nothing that writes.
func manRuns(args []string) bool {
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--pager=cat" || a == "-Pcat":
		case (a == "-P" || a == "--pager") && i+1 < len(args) && args[i+1] == "cat":
			i++
		default:
			rest = append(rest, a)
		}
	}
	return hasShort(rest, "CPH") || hasLong(rest, "config-file", "pager", "html")
}

// lessPlus are the +commands that only move or search.
var lessPlus = regexp.MustCompile(`^\+\+?([FGgR]|[0-9]+[gG]?|/[^$\x00-\x1f\x7f]*)?$`)

// lessWrites matches less's log file and lesskey options (a lesskey source can
// set LESSOPEN) and any +command beyond movement, since +!cmd runs a shell and +s saves to a file.
// A control character ends the search pattern of -p, and a $ ends any string
// option, so what follows either one is run as commands or read as more options.
func lessWrites(args []string) bool {
	opts := options(args)
	for i, a := range opts {
		isControl := func(r rune) bool { return r < ' ' || r == 0x7f }
		optionOrValue := strings.HasPrefix(a, "-") || i > 0 && strings.HasPrefix(opts[i-1], "-")
		if strings.IndexFunc(a, isControl) >= 0 ||
			optionOrValue && strings.Contains(strings.TrimSuffix(a, "$"), "$") {
			return true
		}
		if strings.HasPrefix(a, "+") && !lessPlus.MatchString(a) {
			return true
		}
		if strings.HasPrefix(strings.ToLower(a), "--log") {
			return true
		}
	}
	return hasShort(args, "oOk") || hasLong(args, "lesskey-file", "lesskey-src", "lesskey-content")
}

// dateSets reports whether date may set the clock: by -s, or by an operand that
// is not an output format. -I takes a value only when it is attached to it.
func dateSets(args []string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return slices.ContainsFunc(args[i+1:], notFormat)
		case strings.HasPrefix(a, "--"):
			name, _, attached := strings.Cut(a[2:], "=")
			if strings.HasPrefix("set", name) {
				return true
			}
			takesValue := strings.HasPrefix("date", name) || strings.HasPrefix("file", name) ||
				strings.HasPrefix("reference", name) || strings.HasPrefix("rfc-3339", name)
			if takesValue && !attached {
				i++
			}
		case len(a) > 1 && a[0] == '-':
		cluster:
			for j := 1; j < len(a); j++ {
				switch a[j] {
				case 's':
					return true
				case 'I':
					break cluster
				case 'd', 'f', 'r':
					if j == len(a)-1 {
						i++
					}
					break cluster
				}
			}
		case notFormat(a):
			return true
		}
	}
	return false
}

func notFormat(operand string) bool { return !strings.HasPrefix(operand, "+") }

// onlyOpens is for an editor whose options and +commands can run code. Only the
// listed options, a line number, and file names count as opening a file.
func onlyOpens(flags string) func([]string) bool {
	ok := regexp.MustCompile(`^(--|--help|--version|\+[0-9]*(:[0-9]+)?|` + flags + `)$`)
	return func(args []string) bool {
		for _, a := range options(args) {
			if (strings.HasPrefix(a, "-") && a != "-" || strings.HasPrefix(a, "+")) && !ok.MatchString(a) {
				return true
			}
		}
		return false
	}
}

var (
	vimMayWrite  = onlyOpens(`-R|-n|-d|-b|-M|-m|-N|-v|-h|-[oOp][0-9]*|--noplugin|--clean`)
	editorMayAct = func() func([]string) bool {
		opens := onlyOpens(`-n|-a|-w|-r|-d|-g|-b|-h|-v|--new-window|--reuse-window|--add|--wait|--diff|--goto|--background|--new-document|--new-tab|--standalone|--list-extensions|--show-versions`)
		return func(args []string) bool {
			// code tunnel and code serve-web start servers.
			return opens(args) || len(args) > 0 && (args[0] == "tunnel" || args[0] == "serve-web")
		}
	}()
)

// readsKeystrokes reports whether name, with standard input fed by the command
// line, takes that input as editing commands. "vim -" reads it as text instead.
func readsKeystrokes(name string, args []string) bool {
	return (name == "vi" || name == "vim") && !slices.Contains(args, "-")
}

// gitBranchChanges reports whether git branch is given an option that deletes,
// renames or copies a branch, and gitBranchConfigures one that edits its settings.
func gitBranchChanges(rest []string) bool {
	return hasShort(rest, "dDmMcC") || hasLong(rest, "delete", "move", "copy")
}

func gitBranchConfigures(rest []string) bool {
	return hasShort(rest, "u") || hasLong(rest, "set-upstream-to", "unset-upstream", "edit-description")
}

// gitOptions drops the value of an option that takes one, which may begin with a
// dash and is not a cluster of options: the sort key or format of a branch or tag
// listing, and for a tag also the mode of --cleanup, the message, the file of the
// message, the key and the object --points-at names (git tag --cleanup --list -d v1
// deletes v1: --list is the mode).
func gitOptions(sub string, rest []string) []string {
	if sub != "branch" && sub != "tag" {
		return rest
	}
	tagValue := []string{"cleanup", "message", "file", "local-user", "points-at", "sort", "format"}
	var kept []string
	for i := 0; i < len(rest); i++ {
		kept = append(kept, rest[i])
		a := rest[i]
		if a == "--" {
			return append(kept, rest[i+1:]...)
		}
		if a == "--sort" || a == "--format" {
			i++
			continue
		}
		if sub != "tag" {
			continue
		}
		if long, ok := strings.CutPrefix(a, "--"); ok {
			if !strings.Contains(long, "=") && long != "" && slices.ContainsFunc(tagValue, func(n string) bool { return strings.HasPrefix(n, long) }) {
				i++
			}
		} else if len(a) > 1 && a[0] == '-' {
			// The first option letter that takes a value ends the cluster: what
			// follows it is the value, and with nothing after it the value is the
			// next word.
			if j := strings.IndexAny(a[1:], "mFu"); j >= 0 && j == len(a)-2 {
				i++
			}
		}
	}
	return kept
}

// stashArgs is what follows git stash.
type stashArgs struct {
	// sub is the subcommand, push when none is given.
	sub string
	// untracked is -u or -a, and fromFile is --pathspec-from-file, whose
	// pathspec is not known before the file is read.
	untracked, fromFile bool
	// paths is the pathspec of a push.
	paths []string
}

// parseStash reads the arguments of git stash. The message of -m is a value even
// when it begins with a dash, so git stash -m -- -u saves a stash called "--" and
// takes -u as an option, and git stash -m list is not git stash list.
func parseStash(rest []string) stashArgs {
	var a stashArgs
	// Git takes the first argument as the subcommand only when it does not begin
	// with a dash; a leading option makes the call a push (stashSub, #419), and any
	// bare word after it is a path.
	sub := "push"
	start := 0
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		sub = rest[0]
		start = 1
	}
	for i := start; i < len(rest); i++ {
		w := rest[i]
		switch {
		case w == "--":
			a.paths = append(a.paths, rest[i+1:]...)
			i = len(rest)
		case strings.HasPrefix(w, "--"):
			name, _, has := strings.Cut(w[2:], "=")
			switch {
			case name != "" && strings.HasPrefix("message", name):
				if !has {
					i++
				}
			case len(name) >= len("pathspec-fr") && strings.HasPrefix("pathspec-from-file", name):
				a.fromFile = true
				if !has {
					i++
				}
			case name != "" && (strings.HasPrefix("include-untracked", name) || strings.HasPrefix("all", name)):
				a.untracked = true
			}
		case len(w) > 1 && w[0] == '-':
			for j := 1; j < len(w); j++ {
				if w[j] == 'm' {
					if j == len(w)-1 {
						i++
					}
					break
				}
				if w[j] == 'u' || w[j] == 'a' {
					a.untracked = true
				}
			}
		case sub == "push":
			a.paths = append(a.paths, w)
		}
	}
	a.sub = sub
	return a
}

// gitWrites says why a git command whose subcommand is otherwise taken as safe
// writes a file, discards something, or runs a program; "" when it does not.
func gitWrites(sub string, rest []string) string {
	rest = gitOptions(sub, rest)
	first := firstOperand(rest)
	forced := hasShort(rest, "f") || hasLong(rest, "force")
	switch {
	case sub == "":
		return ""
	case (gitReadSubs[sub] || sub == "reflog" || sub == "stash") && slices.ContainsFunc(options(rest), func(a string) bool {
		return a == "--output" || strings.HasPrefix(a, "--output=")
	}):
		return "git " + sub + " --output writes a file"
	case sub == "grep" && (hasShort(rest, "O") || hasLong(rest, "open-files-in-pager")),
		(sub == "ls-remote" || sub == "fetch" || sub == "clone") && hasLong(rest, "upload-pack"),
		sub == "clone" && hasShort(rest, "u"),
		sub == "push" && hasLong(rest, "receive-pack", "exec"),
		sub == "submodule" && first == "foreach":
		return "git " + sub + " runs a program it is given"
	// The paths come from a file the analysis does not read, so what the command
	// overwrites or removes is unknown: ask. Git takes any unambiguous prefix of a
	// long option, which hasLong covers.
	case (sub == "checkout" || sub == "restore" || sub == "stash" || sub == "rm") &&
		hasLong(rest, "pathspec-from-file", "pathspec-file-nul"):
		return "git " + sub + " reads the paths it acts on from a file"
	case sub == "fsck" && hasLong(rest, "lost-found"):
		return "git fsck --lost-found writes files"
	case (sub == "branch" || sub == "tag") && forced:
		return "git " + sub + " --force moves an existing " + sub
	case sub == "worktree" && (first == "remove" || first == "prune" || first == "move"),
		sub == "worktree" && first == "add" && (forced || hasShort(rest, "B")):
		return "git worktree " + first + " can remove or overwrite a worktree or branch"
	case sub == "submodule" && (first == "deinit" || first == "update" && forced):
		return "git submodule " + first + " can discard a submodule's working tree"
	// --ref takes a value, so the subcommand is not always the first operand.
	case sub == "notes" && (slices.Contains(rest, "remove") || slices.Contains(rest, "prune") ||
		slices.Contains(rest, "edit") || forced):
		return "git notes discards notes"
	case sub == "remote" && (first == "prune" || first == "update" && (hasShort(rest, "p") || hasLong(rest, "prune"))):
		return "git remote " + first + " deletes remote-tracking branches"
	case sub == "remote" && (first == "set-url" || first == "rename" ||
		first == "set-head" && (hasShort(rest, "d") || hasLong(rest, "delete"))):
		return "git remote " + first + " overwrites or deletes a setting"
	case sub == "fetch" && (forced || hasShort(rest, "pP") || hasLong(rest, "prune", "prune-tags") ||
		slices.ContainsFunc(rest, func(a string) bool { return strings.HasPrefix(a, "+") })):
		return "git fetch can overwrite or delete refs"
	}
	return ""
}

// orphanOption reports whether a git switch line carries --orphan, which git also
// accepts as any unambiguous prefix. The prefix is read from "--o" on, so a short
// spelling asks rather than slips by.
func orphanOption(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if strings.HasPrefix(a, "--o") && !strings.Contains(a, "=") && strings.HasPrefix("--orphan", a) {
			return true
		}
		if strings.HasPrefix(a, "--orphan=") {
			return true
		}
	}
	return false
}
