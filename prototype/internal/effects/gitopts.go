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
	for i, a := range rest {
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
			}
			norm = append(norm, "--"+full)
		case sub == "stash" && !strings.HasPrefix(a, "-") && a != "push" && a != "save":
			// A stash subcommand other than push and save takes other options.
			return append(norm, rest[i:]...), ""
		default:
			norm = append(norm, a)
		}
	}
	return norm, ""
}
