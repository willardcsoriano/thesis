package effects

import "strings"

// git accepts a long option under any unique prefix of its name, so
// `git reset --har` is `git reset --hard`. The rules for reset, checkout,
// restore, switch, stash, push, branch, tag, fetch, remote, worktree, submodule
// and notes match option names exactly, so an abbreviation read as an option
// they do not know would be treated as harmless. gitLongOptions
// reads the options the way git does: a name it knows is kept, a unique prefix
// of one is expanded, and anything else is reported, so the caller asks rather
// than guess.
//
// The tables list every long option these subcommands take, and a `--no-` form
// of each. A table that missed one would cost a question, never a lost file,
// because an option that is not listed is reported. For a subcommand with
// subcommands of its own (remote, worktree, submodule, notes) the table is the
// union of theirs: a name two of them share can only make an abbreviation
// ambiguous, which asks.

var gitLongOpts = map[string]map[string]bool{
	"reset": setOf(`quiet mixed soft hard merge keep recurse-submodules patch intent-to-add pathspec-from-file
		pathspec-file-nul refresh unified inter-hunk-context`),
	"checkout": setOf(`quiet force guess overlay recurse-submodules progress merge conflict detach track orphan
		ignore-other-worktrees ours theirs patch ignore-skip-worktree-bits overwrite-ignore pathspec-from-file
		pathspec-file-nul unified inter-hunk-context`),
	"restore": setOf(`source staged worktree ignore-unmerged overlay quiet recurse-submodules progress merge conflict
		ours theirs patch ignore-skip-worktree-bits pathspec-from-file pathspec-file-nul unified inter-hunk-context`),
	"switch": setOf(`create force-create guess discard-changes force quiet recurse-submodules progress merge conflict
		detach track orphan ignore-other-worktrees`),
	"stash": setOf(`keep-index staged patch quiet include-untracked all message pathspec-from-file pathspec-file-nul
		unified inter-hunk-context`),
	"push": setOf(`all branches prune mirror dry-run porcelain delete tags follow-tags signed atomic push-option
		receive-pack exec force-with-lease force-if-includes force repo set-upstream thin quiet verbose progress
		recurse-submodules verify ipv4 ipv6`),
	"branch": setOf(`delete set-upstream-to create-reflog force move copy color ignore-case omit-empty column
		remotes all list show-current quiet abbrev track recurse-submodules set-upstream unset-upstream
		edit-description contains merged points-at sort format verbose`),
	"tag": setOf(`annotate sign local-user force delete verify list sort color ignore-case omit-empty column
		contains merged points-at trailer edit cleanup create-reflog format message file`),
	"fetch": setOf(`all append atomic depth deepen shallow-since shallow-exclude unshallow update-shallow
		negotiation-tip negotiate-only dry-run porcelain write-fetch-head force keep multiple prefetch prune
		prune-tags tags refetch refmap recurse-submodules jobs set-upstream submodule-prefix
		recurse-submodules-default update-head-ok upload-pack quiet verbose progress server-option
		show-forced-updates stdin auto-maintenance auto-gc write-commit-graph filter ipv4 ipv6`),
	"remote": setOf(`verbose tags mirror prune dry-run auto delete add push all progress`),
	"worktree": setOf(`guess-remote orphan force detach lock dry-run porcelain quiet verbose expire reason checkout
		track relative-paths`),
	"submodule": setOf(`branch default quiet progress all remote force cached files summary-limit rebase merge
		no-fetch checkout init name reference dissociate recursive depth jobs single-branch recommend-shallow
		require-init filter`),
	"notes": setOf(`ref message file reuse-message reedit-message allow-empty force stdin dry-run quiet verbose
		commit abort strategy separator stripspace ignore-missing include-unreachable`),
}

// gitStopWords names, for a subcommand, the word after which the rest of the
// line is a command for another program and not options of git's own.
var gitStopWords = map[string]string{"submodule": "foreach"}

// gitStashOther lists the stash subcommands that take options other than push's.
var gitStashOther = setOf(`list show drop pop apply branch clear create store`)

// gitLongOption resolves one option name (without its dashes and its =value)
// against names, the way git's option parser does: an exact name wins, else a
// prefix that fits exactly one name. ok is false for an unknown or ambiguous name.
func gitLongOption(names map[string]bool, name string) (full string, ok bool) {
	if name == "" {
		return "", false
	}
	candidates := func(n string) (found []string) {
		for k := range names {
			if strings.HasPrefix(k, n) {
				found = append(found, k)
			}
			if strings.HasPrefix("no-"+k, n) {
				found = append(found, "no-"+k)
			}
		}
		return found
	}
	if names[name] || strings.HasPrefix(name, "no-") && names[strings.TrimPrefix(name, "no-")] {
		return name, true
	}
	if found := candidates(name); len(found) == 1 {
		return found[0], true
	}
	return "", false
}

// mayTakeAValue reports whether an option word written without =value could take the
// next word as its value. A long option may (the tables do not say which do). A short
// one may unless every letter is one that is a plain switch in every subcommand here
// (-q, -v, -f); the others, such as tag -m and checkout -b, take one.
func mayTakeAValue(a string) bool {
	if len(a) < 2 || a[0] != '-' || a == "--" || strings.Contains(a, "=") {
		return false
	}
	if a[1] == '-' {
		return true
	}
	return strings.Trim(a[1:], "qvf") != ""
}

// gitLongOptions returns rest with every long option written in full, and the
// first argument it cannot resolve ("" when all resolve). Reading stops at "--".
// For stash only the options that belong to the push form are read: those before
// the first operand, and those after push or save.
func gitLongOptions(sub string, rest []string) (norm []string, unknown string) {
	names, ok := gitLongOpts[sub]
	if !ok {
		return rest, ""
	}
	norm = make([]string, 0, len(rest))
	skip := false    // the next word is the value of -m or --message
	operand := false // a word that is not an option has been seen
	bare := false    // the word before is an option written without =value
	for i, a := range rest {
		wasSkip := skip
		skip = false
		wasBare := bare
		bare = mayTakeAValue(a)
		switch {
		case a == "--":
			return append(norm, rest[i:]...), ""
		case strings.HasPrefix(a, "--"):
			name, val, has := strings.Cut(a[2:], "=")
			full, known := gitLongOption(names, name)
			if !known {
				return rest, a
			}
			if wasBare && full != name {
				// A word that is only part of an option's name, right after an option
				// that may take a value, may be that value: git would read it as the
				// value, and the name written in full would swallow the next word.
				return rest, a
			}
			if has {
				full += "=" + val
			} else if sub == "stash" && full == "message" {
				skip = true
			}
			norm = append(norm, "--"+full)
		case gitStopWords[sub] != "" && a == gitStopWords[sub] && !operand:
			return append(norm, rest[i:]...), ""
		case sub == "stash" && wasSkip:
			norm = append(norm, a) // the message
		case sub == "stash" && !strings.HasPrefix(a, "-") && !operand && gitStashOther[a]:
			// A stash subcommand other than push and save takes other options.
			// Any other word is a message or a pathspec and is read past.
			return append(norm, rest[i:]...), ""
		default:
			if !strings.HasPrefix(a, "-") {
				operand = true
			}
			if sub == "stash" && a == "-m" {
				skip = true
			}
			norm = append(norm, a)
		}
	}
	return norm, ""
}

// gitDryRun reports whether git add, stage, rm or mv with these arguments only
// lists what it would do. git reads -n, --dry-run and any unique prefix of the long
// name, and a later --no-dry-run (or a prefix of it) turns the dry run off again,
// so a line is a dry run only when nothing on it may cancel one: with a cancel
// anywhere it counts as the real command, which at worst asks once too often.
// Reading stops at "--", after which the words are names.
func gitDryRun(args []string) bool {
	dry, cancel := false, false
	for _, a := range args {
		switch {
		case a == "--":
			return dry && !cancel
		case strings.HasPrefix(a, "--"):
			name, _, _ := strings.Cut(a[2:], "=")
			if name == "" {
				continue
			}
			if strings.HasPrefix("dry-run", name) {
				dry = true
			}
			if n, ok := strings.CutPrefix(name, "no-"); ok && strings.HasPrefix("dry-run", n) {
				cancel = true
			}
		case strings.HasPrefix(a, "-") && len(a) > 1:
			if strings.Contains(a[1:], "n") {
				dry = true
			}
		}
	}
	return dry && !cancel
}
