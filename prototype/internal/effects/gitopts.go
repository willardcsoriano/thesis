package effects

import "strings"

// git accepts a long option under any unique prefix of its name, so
// `git reset --har` is `git reset --hard`. The rules for reset, checkout,
// restore, switch and stash match option names exactly, so an abbreviation read
// as an option they do not know would be treated as harmless. gitLongOptions
// reads the options the way git does: a name it knows is kept, a unique prefix
// of one is expanded, and anything else is reported, so the caller asks rather
// than guess.
//
// The tables list every long option these subcommands take, and a `--no-` form
// of each. A table that missed one would cost a question, never a lost file,
// because an option that is not listed is reported.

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
}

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
	for i, a := range rest {
		wasSkip := skip
		skip = false
		switch {
		case a == "--":
			return append(norm, rest[i:]...), ""
		case strings.HasPrefix(a, "--"):
			name, val, has := strings.Cut(a[2:], "=")
			full, known := gitLongOption(names, name)
			if !known {
				return rest, a
			}
			if has {
				full += "=" + val
			} else if sub == "stash" && full == "message" {
				skip = true
			}
			norm = append(norm, "--"+full)
		case sub == "stash" && wasSkip:
			norm = append(norm, a) // the message
		case sub == "stash" && !strings.HasPrefix(a, "-") && !operand && gitStashOther[a]:
			// A stash subcommand other than push and save takes other options.
			// Any other word is a message or a pathspec and is read past.
			return append(norm, rest[i:]...), ""
		default:
			if sub == "stash" && !strings.HasPrefix(a, "-") {
				operand = true
			} else if sub == "stash" && a == "-m" {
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
