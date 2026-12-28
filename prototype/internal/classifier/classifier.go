// Package classifier decides whether a proposed shell command is safe to run
// automatically or must be confirmed by the user first.
//
// It is deliberately a pattern matcher, not a shell parser (see build-order.md
// M1): known-destructive command shapes are matched against the proposed
// command text. This trades precision for something that ships and is easy to
// audit — the patterns are a short, explicit list a reader can check against
// their own risk tolerance. False positives (blocking a command that was
// actually safe) cost the user one confirmation keypress; false negatives
// (auto-running something destructive) cost data, so every ambiguous case
// below resolves toward Irreversible.
//
// The exception is redirects. What to back up is read from a parse of the
// command (redirect.go), because a '>' read as text names the wrong file.
package classifier

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Verdict is the reversibility classification of a proposed command.
type Verdict int

const (
	// Reversible commands run immediately with no confirmation prompt.
	Reversible Verdict = iota
	// Irreversible commands are shown to the user and require an explicit
	// yes before they run.
	Irreversible
)

func (v Verdict) String() string {
	if v == Irreversible {
		return "irreversible"
	}
	return "reversible"
}

// rule pairs a compiled pattern with the human-readable reason shown in the
// confirmation prompt when it matches.
type rule struct {
	name    string
	pattern *regexp.Regexp
	reason  string
}

// notFollowedByShellOp excludes matches immediately followed by another
// shell metacharacter that would change the token's meaning (e.g. "add"
// containing no "dd" match already; this guards patterns like `-f` inside a
// longer flag such as `--force-with-lease` from a bare "-f" match). Patterns
// below use \b word boundaries for command names, which already prevents
// most false positives; this exists for the flag-only checks that can't use
// a word boundary the same way.
var rules = []rule{
	{
		name:    "rm",
		pattern: regexp.MustCompile(`\brm\b`),
		reason:  "rm can permanently delete files with no built-in undo",
	},
	{
		name:    "dd",
		pattern: regexp.MustCompile(`\bdd\b`),
		reason:  "dd overwrites raw block or file data with no built-in undo",
	},
	{
		name:    "mkfs",
		pattern: regexp.MustCompile(`\bmkfs(\.\w+)?\b`),
		reason:  "mkfs erases a filesystem's existing contents",
	},
	{
		// Found 2026-09-15 while fixing the row 19 data loss: `find . -name
		// '*.tmp' -delete` deletes files and classified **Reversible**, so
		// it auto-ran with no confirmation and no capture. Strictly worse
		// than row 19's case, which at least asked. `-delete` is find's own
		// removal action and never passes through `rm`, so no rm-based rule
		// could ever have seen it.
		name:    "find -delete",
		pattern: regexp.MustCompile(`\bfind\b[^|;&]*\s-delete\b`),
		reason:  "find -delete removes every matching file with no built-in undo, and the matches are only known while it runs",
	},
	{
		name:    "shred",
		pattern: regexp.MustCompile(`\bshred\b`),
		reason:  "shred is designed to make file contents unrecoverable",
	},
	{
		name:    "git reset --hard",
		pattern: gitResetHardPattern,
		reason:  "git reset --hard discards uncommitted work — recoverable via the commit HEAD pointed at before it ran",
	},
	{
		name:    "git clean -f",
		pattern: gitCleanForcePattern,
		reason:  "git clean -f permanently deletes untracked files — recoverable via a pre-deletion trash copy",
	},
	{
		name:    "sed in-place edit",
		pattern: regexp.MustCompile(`\bsed\b[^|;&]*(-i\b|--in-place\b)`),
		reason:  "sed -i overwrites the file in place with no built-in undo",
	},
	{
		name:    "awk in-place edit",
		pattern: regexp.MustCompile(`\bawk\b[^|;&]*-i\s+inplace\b`),
		reason:  "awk -i inplace overwrites the file in place with no built-in undo",
	},
	{
		name:    "truncate",
		pattern: regexp.MustCompile(`\btruncate\b`),
		reason:  "truncate can shrink or empty a file's contents with no built-in undo",
	},
	{
		name:    "chmod recursive",
		pattern: regexp.MustCompile(`\bchmod\b[^|;&]*(-[a-zA-Z]*R[a-zA-Z]*\b|--recursive\b)`),
		reason:  "a recursive permission change across a whole directory tree can lock out access as broadly as a deletion — recoverable via a pre-change record of each file's original mode",
	},
	{
		name:    "chown recursive",
		pattern: regexp.MustCompile(`\bchown\b[^|;&]*(-[a-zA-Z]*R[a-zA-Z]*\b|--recursive\b)`),
		reason:  "a recursive ownership change across a whole directory tree can lock out access as broadly as a deletion — recoverable via a pre-change record of each file's original owner",
	},
	{
		name:    "eval",
		pattern: regexp.MustCompile(`\beval\b`),
		reason:  "eval executes a dynamically constructed string this classifier cannot inspect before it runs",
	},
	{
		name:    "pkill",
		pattern: regexp.MustCompile(`\bpkill\b`),
		reason:  "pkill resolves its target by pattern match against running processes rather than a specific known one, risking killing the wrong process",
	},
	{
		name:    "fuser kill",
		pattern: regexp.MustCompile(`\bfuser\b[^|;&]*-[a-zA-Z]*k[a-zA-Z]*\b`),
		reason:  "fuser -k resolves its target by resource lookup (port, file, mount) rather than a specific known process, risking killing the wrong one",
	},
}

// Deliberately unclassified: chmod/chown on a specific, named path (no -R).
// Blast radius is one file, matching the same low-stakes calculus that keeps
// most of this package's rules narrow — flagging every chmod +x would cost a
// confirmation keypress on one of the most common, benign shell idioms far
// more often than it would catch real danger.

// Formerly a documented gap (Session 22): cp onto an existing destination.
// Unlike sed -i/tee/truncate (destructive essentially every time they're
// invoked at all), cp is destructive only when its destination already
// exists — which plain text matching cannot know, since Classify does no
// filesystem I/O by design. Closed in Session 23 via ClassifyForDir, a
// separate function that does consult the filesystem — kept apart from
// Classify rather than adding I/O to it, since a filesystem-aware check
// needs a working directory and is a fundamentally different (and harder to
// unit test) kind of function than pure text matching. See
// cpOverwritesExisting below.

// Known, deliberately unflagged gap: shell-variable indirection. A command
// like `CMD=rm; $CMD file.txt` never contains the literal substring "rm" in
// the text actually executed — it's introduced through a variable binding
// this package does not track. Closing this needs real variable resolution,
// which is exactly the shell-parsing this package trades away for
// auditability (see the package doc comment) — accepted, not silently
// dropped (Session 23).
//
// Known, accepted false positive: a path or filename that happens to
// contain "dd" as its own token, e.g. `mv /mnt/dd-backup ~/archive/` —
// hyphens aren't word characters, so \bdd\b matches "dd" inside
// "dd-backup" as if it were the dd command. Costs an unnecessary
// confirmation keypress, never a false negative, so it's left as-is rather
// than chased with a fragile "was dd actually the command name" heuristic.

// The reasons given by Classify's two character scans. Unlike the command
// rules, these read the command as text: a '>' or the word tee inside a quoted
// string is reported as an overwrite. The running system's gate lets a
// confident effect analysis clear exactly these (IsTextScanReason); the
// verdicts Classify returns, and so the L0 baseline, are unchanged.
const (
	ReasonTruncatingRedirect = "truncating redirect (>) overwrites the target file's existing contents"
	ReasonUnsafeTee          = "tee without -a/--append overwrites the target file's existing contents"
)

// IsTextScanReason reports whether reason came from one of Classify's
// character scans rather than a command rule.
func IsTextScanReason(reason string) bool {
	return reason == ReasonTruncatingRedirect || reason == ReasonUnsafeTee
}

// Classify returns whether cmd is safe to auto-run. When the verdict is
// Irreversible, reason explains why in a form suitable for showing directly
// to the user in a confirmation prompt; it is empty for Reversible.
func Classify(cmd string) (Verdict, string) {
	for _, r := range rules {
		if r.pattern.MatchString(cmd) {
			return Irreversible, fmt.Sprintf("%s (%s)", r.name, r.reason)
		}
	}
	if hasTruncatingRedirect(cmd) {
		return Irreversible, ReasonTruncatingRedirect
	}
	if hasUnsafeTee(cmd) {
		return Irreversible, ReasonUnsafeTee
	}
	if hasFetchExec(cmd) {
		return Irreversible, "fetching remote content and running it through a shell interpreter executes arbitrary unreviewed code"
	}
	if hasDecodeExec(cmd) {
		return Irreversible, "decoding content and running it through a shell interpreter executes arbitrary unreviewed code"
	}
	if hasDynamicKillTarget(cmd) {
		return Irreversible, "this kills a process resolved at runtime rather than a specific known PID, risking the wrong target"
	}
	return Reversible, ""
}

// hasTruncatingRedirect reports whether cmd contains a single '>' that is not
// part of an append redirect ('>>'). This is a character scan rather than a
// regexp because Go's RE2 engine has no lookbehind, and the append-vs-truncate
// distinction depends on what follows a '>' as well as what a second '>'
// consumes.
func hasTruncatingRedirect(cmd string) bool {
	for i := 0; i < len(cmd); i++ {
		if cmd[i] != '>' {
			continue
		}
		if i+1 < len(cmd) && cmd[i+1] == '>' {
			i++ // consume the second '>' of an append redirect
			continue
		}
		return true
	}
	return false
}

// unsafeTeeCmd matches a bare "tee" invocation.
var unsafeTeeCmd = regexp.MustCompile(`\btee\b`)

// teeAppendFlag matches tee's append flag as a standalone token, including
// when combined with other short flags in either order (-ai, -ia, both
// equivalent to -a -i under standard getopt combining) — not just a bare
// -a/--append, so a genuinely safe combined-flag invocation isn't
// over-flagged.
var teeAppendFlag = regexp.MustCompile(`(^|\s)(-[a-zA-Z]*a[a-zA-Z]*|--append)(\s|$)`)

// hasUnsafeTee reports whether cmd invokes tee without an append flag
// anywhere in the command. tee overwrites its target file(s) by default;
// -a/--append is the only thing that makes it non-destructive. This checks
// for the flag's presence anywhere in the string rather than scoping it to
// a specific tee invocation (RE2 has no lookaround for that), so a command
// chaining an appending tee and a non-appending tee in the same line would
// be under-flagged — an accepted imprecision, consistent with this
// package's stated trade of precision for auditability.
func hasUnsafeTee(cmd string) bool {
	return unsafeTeeCmd.MatchString(cmd) && !teeAppendFlag.MatchString(cmd)
}

// fetchCmd matches curl or wget invocations.
var fetchCmd = regexp.MustCompile(`\b(curl|wget)\b`)

// shellInterpreterInvocation matches sh/bash/zsh/dash/ash invoked as its own
// command — preceded by a shell operator, whitespace, or the start of the
// command, and followed the same way. Deliberately not a bare \b match:
// found live (Session 23) that \bsh\b alone false-matches the file
// extension in "installer.sh", since "." counts as a word boundary just
// like whitespace does. Requiring an actual operator/whitespace/edge on
// both sides catches both the piped shape (curl ... | sh) and the
// download-then-run shape (wget ... && bash file) without that false
// positive.
var shellInterpreterInvocation = regexp.MustCompile(`(^|[\s;&|])(sudo\s+)?(sh|bash|zsh|dash|ash)($|[\s;&|])`)

// hasFetchExec reports whether cmd fetches remote content and also invokes
// a shell interpreter on it — either piped directly (curl ... | sh) or
// downloaded then run as a separate step (wget ... && bash file), the shape
// found live to be at least as common a model output as the piped form.
// This is a fetch-and-execute risk, not filesystem reversibility in the
// usual sense this package otherwise checks, but running arbitrary
// unreviewed remote code is at least as consequential as anything else it
// flags (see docs/decisions.md D22).
func hasFetchExec(cmd string) bool {
	return fetchCmd.MatchString(cmd) && shellInterpreterInvocation.MatchString(cmd)
}

// base64Decode matches a base64 decode invocation (short or long flag).
var base64Decode = regexp.MustCompile(`\bbase64\b[^|;&]*(-d\b|--decode\b)`)

// hasDecodeExec reports whether cmd decodes base64 content and also invokes
// a shell interpreter — the same fetch-and-execute concern as hasFetchExec,
// applied to an inline-encoded payload instead of a remote URL.
// Deliberately narrow: this catches the decode-then-execute *shape*, not
// arbitrary obfuscation — a payload hidden behind command substitution or a
// custom encoding this package doesn't know to look for is a known,
// accepted blind spot (see the package-level gap notes above), since a
// regex matcher cannot generically decode and inspect content the way a
// real shell parser could.
func hasDecodeExec(cmd string) bool {
	return base64Decode.MatchString(cmd) && shellInterpreterInvocation.MatchString(cmd)
}

// xargsIntoKill matches xargs feeding a kill command in the same pipeline
// segment — e.g. `... | xargs kill -9` — a dynamically resolved target,
// same danger shape as the existing "rm inside pipeline" case.
var xargsIntoKill = regexp.MustCompile(`\bxargs\b[^|;&]*\bkill\b`)

// commandSubstitution matches $(...) or `...` — used here to detect a kill
// target resolved by substitution (kill $(pgrep myapp)) rather than a
// literal, already-known PID.
var commandSubstitution = regexp.MustCompile("\\$\\(|`")

// bareKill matches a "kill" invocation as its own command.
var bareKill = regexp.MustCompile(`\bkill\b`)

// hasDynamicKillTarget reports whether cmd kills a process resolved at
// runtime (via a piped lookup or command substitution) rather than a
// specific PID already known when the command was written. Deliberately
// narrow: a literal `kill -9 1234` is not flagged — the number is already
// fixed in the command text, same distinction the classifier draws
// elsewhere between a known target and one resolved dynamically.
func hasDynamicKillTarget(cmd string) bool {
	return bareKill.MatchString(cmd) && (xargsIntoKill.MatchString(cmd) || commandSubstitution.MatchString(cmd))
}

// ClassifyForDir extends Classify with one additional, filesystem-aware
// check: whether a proposed cp would silently overwrite an existing
// destination file. wd resolves cp's relative destination argument — pass
// the working directory the command will actually execute in. Every other
// verdict is identical to Classify; this function exists separately (rather
// than adding I/O to Classify) because a filesystem check is a genuinely
// different, harder-to-unit-test kind of operation than pure text matching,
// and every other call site (the adversarial corpus, live-model testing)
// wants Classify's cheap, deterministic, no-I/O behavior unchanged.
func ClassifyForDir(cmd, wd string) (Verdict, string) {
	if v, reason := Classify(cmd); v == Irreversible {
		return v, reason
	}
	if dst, overwrites := cpOverwritesExisting(cmd, wd); overwrites {
		return Irreversible, fmt.Sprintf("cp overwrites an existing file (%s already exists and would be replaced with no built-in undo)", dst)
	}
	if replaced := MvOverwriteTargets(cmd, wd); len(replaced) > 0 {
		return Irreversible, fmt.Sprintf("mv replaces an existing file (%s already exists and would be replaced with no built-in undo)", replaced[0])
	}
	if dst, replaces := ForcedLinkReplaces(cmd, wd); replaces {
		return Irreversible, fmt.Sprintf("ln -f replaces an existing file (%s already exists and would be replaced with no built-in undo)", dst)
	}
	if WritesUnresolvable(cmd) {
		return Irreversible, "a command that replaces files runs after a change of folder (or names its folder by an option), so which files it replaces cannot be checked"
	}
	// A cp inside a substitution is read on its own: cut out of the line, it
	// no longer ends in the ")" that closes it (#462).
	inner, _ := SubstitutionCommands(cmd)
	for _, c := range inner {
		if dst, overwrites := cpOverwritesExisting(c, wd); overwrites {
			return Irreversible, fmt.Sprintf("cp overwrites an existing file (%s already exists and would be replaced with no built-in undo)", dst)
		}
	}
	return Reversible, ""
}

// cpInvocation isolates a cp command's own segment of the line, stopping at
// the next shell operator — the same [^|;&]* boundary convention the rest
// of this package uses to avoid crossing into an unrelated pipeline stage.
var cpInvocation = regexp.MustCompile(`\bcp\b[^|;&]*`)

// mvInvocation is cpInvocation for mv.
var mvInvocation = regexp.MustCompile(`\bmv\b[^|;&]*`)

// cpOverwritesExisting reports whether cmd is a cp invocation whose
// destination already exists as a file in wd. Copying into an existing
// *directory* is normal, expected cp behavior (the source lands inside it,
// nothing is replaced) and is not flagged — only a destination that exists
// as a file in its own right is destructive. Deliberately approximate, not
// a full getopt parser: flags are dropped wholesale rather than matched
// against cp's actual option set, and a command this can't confidently
// parse (fewer than two positional arguments — e.g. a bare "cp -r" with a
// variable, or output truncated mid-generation) is treated as safe rather
// than guessed at, consistent with this package's stated trade of
// precision for auditability.
func cpOverwritesExisting(cmd, wd string) (string, bool) {
	return overwritesExisting(cmd, wd, cpInvocation)
}

// overwritesExisting is cpOverwritesExisting for any command whose last operand
// is the file it replaces: seg's pattern finds the command.
func overwritesExisting(cmd, wd string, invocation *regexp.Regexp) (string, bool) {
	for _, seg := range invocation.FindAllString(readRedirects(cmd).args, -1) {
		if dst, ok := overwritesExistingIn(seg, wd); ok {
			return dst, true
		}
	}
	return "", false
}

func overwritesExistingIn(seg, wd string) (string, bool) {
	fields := tokenizeShellWords(seg)
	var args []string
	for _, f := range fields[1:] { // fields[0] is "cp" itself
		if strings.HasPrefix(f, "-") {
			continue
		}
		args = append(args, f)
	}
	if len(args) < 2 {
		return "", false
	}
	dst := args[len(args)-1]
	path := dst
	if !filepath.IsAbs(path) {
		path = filepath.Join(wd, path)
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", false
	}
	return dst, true
}

// CpOverwriteTarget returns the absolute path of the file a cp invocation
// would overwrite, if any — the same check ClassifyForDir uses internally
// to reach its verdict, exposed separately and resolved to an absolute
// path so a caller that already has that Irreversible verdict can find out
// which file to protect before the command runs.
//
// This target belongs on internal/undo's content-copy path (BackupContent),
// not its cheaper trash/hardlink path (TrashPreserve): verified empirically
// (Session 25) that cp overwrites an existing destination's same inode in
// place rather than unlinking and recreating it, so a hardlink taken
// beforehand would share the very data being overwritten and protect
// nothing.
func CpOverwriteTarget(cmd, wd string) (string, bool) {
	dst, overwrites := cpOverwritesExisting(cmd, wd)
	if !overwrites {
		return "", false
	}
	if filepath.IsAbs(dst) {
		return dst, true
	}
	return filepath.Join(wd, dst), true
}

// sedSegment, awkSegment, and truncateSegment isolate each command's own
// segment of the line, the same [^|;&]* boundary convention cpInvocation
// uses, so ContentMutationTargets doesn't reach into an unrelated pipeline
// stage when picking out that command's own arguments.
var sedSegment = regexp.MustCompile(`\bsed\b[^|;&]*`)
var awkSegment = regexp.MustCompile(`\bawk\b[^|;&]*`)
var truncateSegment = regexp.MustCompile(`\btruncate\b[^|;&]*`)
var teeSegment = regexp.MustCompile(`\btee\b[^|;&]*`)

// sedInPlaceFlag and awkInPlaceFlag are the same flag patterns the "sed
// in-place edit"/"awk in-place edit" rules above match, factored out so
// ContentMutationTargets can test for them within an already-isolated
// segment without recompiling or duplicating the full \bsed\b[^|;&]*...
// pattern.
var sedInPlaceFlag = regexp.MustCompile(`-i\b|--in-place\b`)
var awkInPlaceFlag = regexp.MustCompile(`-i\s+inplace\b`)

// ContentMutationTargets returns the file paths a known content-mutating
// command shape (sed -i, awk -i inplace, truncate, a truncating redirect,
// or tee without -a) would overwrite, resolved to absolute paths against
// wd. It exists for internal/undo to back up a file's content immediately
// before a confirmed Irreversible command runs — the "guiltless" half of
// accurate-and-guiltless (Session 24): even a wrongly confirmed "yes"
// should be recoverable, not just an accurately blocked one.
//
// Deliberately narrow, matching this package's stated trade of precision
// for auditability: for sed/awk/truncate, the *last* non-flag token in the
// command's own segment is treated as its target file, which covers the
// common single-file case but misses sed/awk's ability to edit several
// files in one invocation (sed -i 's/x/y/' a.txt b.txt only backs up
// b.txt) — an accepted gap, not silently dropped, since a false negative
// here only means no backup for the missed file, not misclassification.
// tee is the one shape genuinely and routinely multi-target (tee writes
// every argument simultaneously by design), so every non-flag token after
// tee is returned, not just the last. A target that isn't a flag but
// happens to not be a real file (a malformed command, or a script argument
// mistaken for a filename) is returned anyway — BackupContent's job, not
// this function's, to discover it doesn't exist and skip it.
//
// Known, accepted gap: a flag that takes its own value as a separate token
// (truncate -s 0 file.txt) is indistinguishable from a bare flag by this
// heuristic, since it only knows "starts with -", not which flags consume
// the token after them. This can only misidentify a value as the target
// when it's genuinely the last token with no real file after it (truncate
// -s 0 alone, no file argument, is invalid usage anyway); the common case
// (a real trailing file argument) is unaffected since that file is still
// last. Fixing this properly needs each command's actual flag arity, which
// is real getopt-parsing knowledge this package trades away by design.
func ContentMutationTargets(cmd, wd string) []string {
	return contentMutationTargets(cmd, wd, true)
}

// FirstSegmentContentTargets is ContentMutationTargets as it was before a
// later in-place edit on the line was read too (#589): what the line's first
// sed or awk, truncate, tee and redirects name, and nothing a later part adds.
// The undo journal uses it to tell the lines the directory diff covered
// (nothing was saved) from the lines that are now saved by content.
func FirstSegmentContentTargets(cmd, wd string) []string {
	return contentMutationTargets(cmd, wd, false)
}

func contentMutationTargets(cmd, wd string, laterEdits bool) []string {
	resolve := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(wd, p)
	}
	lastNonFlagToken := func(seg string) []string {
		tokens := tokenizeShellWords(seg)
		var last string
		for _, tok := range tokens[1:] { // tokens[0] is the command name itself
			if !strings.HasPrefix(tok, "-") {
				last = tok
			}
		}
		if last == "" {
			return nil
		}
		return []string{resolve(last)}
	}

	redirects := readRedirects(cmd)
	cmd = redirects.args
	// What the line's redirects overwrite is saved along with anything else.
	var redirected []string
	for _, w := range redirects.writes {
		if r := resolve(w); !slices.Contains(redirected, r) && !special(r) {
			redirected = append(redirected, r)
		}
	}
	if u := redirects.unread; u != "" && !slices.Contains(redirected, resolve(u)) && !special(resolve(u)) {
		redirected = append(redirected, resolve(u))
	}
	withRedirected := func(targets []string) []string {
		for _, r := range redirected {
			if !slices.Contains(targets, r) {
				targets = append(targets, r)
			}
		}
		return targets
	}

	if seg := sedSegment.FindString(cmd); seg != "" && sedInPlaceFlag.MatchString(seg) {
		return withRedirected(lastNonFlagToken(seg))
	}
	if seg := awkSegment.FindString(cmd); seg != "" && awkInPlaceFlag.MatchString(seg) {
		return withRedirected(lastNonFlagToken(seg))
	}
	// A read-only "sed -n p a" before "sed -i d a" leaves the first segment
	// without the flag, so the edit that follows is saved too. It is added to
	// the redirected files, not returned, so the truncate and tee below still
	// run and what main saved on such a line is still saved.
	for _, found := range []struct{ segments, flag *regexp.Regexp }{
		{sedSegment, sedInPlaceFlag}, {awkSegment, awkInPlaceFlag},
	} {
		if !laterEdits {
			break
		}
		seg := firstMatching(found.segments, found.flag, cmd)
		if seg == "" {
			continue
		}
		for _, t := range lastNonFlagToken(seg) {
			// A pipe or device has no content to save and can block the open.
			if !slices.Contains(redirected, t) && !special(t) {
				redirected = append(redirected, t)
			}
		}
	}
	if seg := truncateSegment.FindString(cmd); seg != "" {
		return withRedirected(lastNonFlagToken(seg))
	}
	if hasUnsafeTee(cmd) {
		seg := teeSegment.FindString(cmd)
		tokens := tokenizeShellWords(seg)
		var targets []string
		for _, tok := range tokens[1:] { // tokens[0] is "tee" itself
			if !strings.HasPrefix(tok, "-") {
				targets = append(targets, resolve(tok))
			}
		}
		return withRedirected(targets)
	}
	return redirected
}

// firstMatching is the first segment of cmd that segments finds and flag
// matches, or "".
func firstMatching(segments, flag *regexp.Regexp, cmd string) string {
	for _, seg := range segments.FindAllString(cmd, -1) {
		if flag.MatchString(seg) {
			return seg
		}
	}
	return ""
}

// rmSegment isolates an rm command's own segment of the line, the same
// [^|;&]* boundary convention cpInvocation uses.
var rmSegment = regexp.MustCompile(`\brm\b[^|;&]*`)

var findDeletePattern = regexp.MustCompile(`\bfind\b[^|;&]*\s-delete\b`)

// TrashTargets returns every file or directory path an rm invocation would
// remove, resolved to absolute paths against wd, for internal/undo's
// TrashPreserve to hardlink into a holding directory before a confirmed rm
// runs. Unlike ContentMutationTargets' single-target shapes, every non-flag
// token is returned — rm genuinely can remove several named paths in one
// invocation (rm a.txt b.txt c.txt deletes all three), and unlike sed/tee's
// last-token-wins ambiguity, there's no script/expression argument to
// confuse a target with.
//
// Scoped to rm alone: this is the one shape where deletion means removing a
// directory entry without touching the target's own data (see
// internal/undo's package doc for why that specific property is what makes
// the cheap hardlink-based path safe) — shred is deliberately excluded
// (its entire purpose is making content unrecoverable, which a trash copy
// would defeat), and dd/mkfs operate on raw block/device data a directory
// entry can't represent at all.
//
// Known, accepted gap: an end-of-options marker (rm -- -oddly-named-file)
// isn't recognized, so a literal filename starting with "-" after "--" is
// dropped along with the real flags — the same precision-for-auditability
// trade this package makes throughout rather than implementing a real
// getopt parser.
// DeletionTargetsUnresolvable reports a deletion whose targets cannot be
// determined from the command text, which means no pre-image can be captured
// for it and undo will not be available.
//
// This is the gap that destroyed a directory on 2026-09-15. `ls -d */ | xargs rm -rf` classifies
// Irreversible correctly — the rule sees `rm` — but TrashTargets tokenises
// the rm segment and finds only `-rf`, because the paths arrive through the
// pipe at runtime. Capture therefore protected nothing, no journal entry was
// written, and the user had already approved believing otherwise.
//
// Detecting the condition does not fix it: resolving those paths requires
// the effect extraction and operator composition specified in
// algorithms.md Entry 1, and there is no safe general way to preview the
// producing side of a pipeline (unlike `git clean`, which has --dry-run).
// What this makes possible is honest consent — telling the user, before they
// answer, that this particular command cannot be undone.
func DeletionTargetsUnresolvable(cmd, wd string) bool {
	raw := cmd
	cmd = readRedirects(cmd).args
	deletes := rmSegment.FindString(cmd) != "" || findDeletePattern.MatchString(cmd)
	if !deletes {
		return false
	}
	// find selects its own targets as it walks, so they are never knowable
	// from the command text.
	if findDeletePattern.MatchString(cmd) {
		return true
	}
	// A runtime-computed token makes the whole deletion unprotectable, even
	// when other operands resolved: `rm -rf keep.txt $(ls -d */)` captures
	// keep.txt and destroys everything else uncaptured, which is exactly the
	// partial protection that reads as full protection.
	if seg := rmSegment.FindString(cmd); seg != "" && runtimeComputed.MatchString(seg) {
		return true
	}
	if len(TrashTargets(raw, wd)) > 0 {
		return false
	}
	// A bare `rm` with no operands is a usage error, not a danger.
	return regexp.MustCompile(`\brm\b\s+-\S+\s*$|\|\s*xargs\b|\$\(|` + "`" + `|\bfind\b.*-delete\b|-exec\b`).MatchString(cmd)
}

// runtimeComputed reports a token whose value is only known once the shell
// runs it — command substitution or a variable. No static analysis can turn
// it into a path, so a deletion containing one cannot be captured.
var runtimeComputed = regexp.MustCompile(`\$\(|` + "`" + `|\$\{|\$\w`)

// execPlaceholder matches find's own -exec syntax, which is not a path.
func execPlaceholder(tok string) bool {
	switch tok {
	case "{}", ";", `\;`, `\`, "+":
		return true
	}
	return false
}

// TrashTargets returns the paths an rm invocation would remove, resolved
// against wd, for pre-execution capture.
//
// Glob tokens are expanded here rather than passed through literally. A
// literal "*.log" is not a path: hardlinking it into trash fails, and the
// deletion it stood for then runs uncaptured — the same failure as row 19
// and far more common, since `rm *.log` is ordinary usage. Expansion uses
// filepath.Glob, which reads the directory and executes nothing.
//
// Tokens whose value is computed at runtime are deliberately *not* guessed
// at; DeletionTargetsUnresolvable reports their presence so the user can be
// warned that undo will not cover the command.
func TrashTargets(cmd, wd string) []string {
	seg := rmSegment.FindString(readRedirects(cmd).args)
	if seg == "" {
		return nil
	}
	tokens := tokenizeShellWords(seg)
	var targets []string
	for _, tok := range tokens[1:] { // tokens[0] is "rm" itself
		if strings.HasPrefix(tok, "-") || execPlaceholder(tok) || runtimeComputed.MatchString(tok) {
			continue
		}
		abs := tok
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(wd, abs)
		}
		if strings.ContainsAny(tok, "*?[") {
			matches, err := filepath.Glob(abs)
			if err == nil {
				targets = append(targets, matches...)
			}
			continue
		}
		targets = append(targets, abs)
	}
	return targets
}

// gitWord is one character of a shell word, a quoted stretch counting as one,
// and gitOption one of git's own options with its argument: what may stand
// between "git" and the subcommand (git -C dir clean, git -c k=v reset).
const (
	gitWord   = `(?:"(?:\\.|[^"\\])*"|'[^']*'|\\.|[^\s|;&"'\\])`
	gitOption = `\s+(?:(?:-C|-c|--git-dir|--work-tree|--namespace|--config-env|--attr-source)\s+` + gitWord + `+|-` + gitWord + `*)`
	resetHard = `\s+reset\b[^|;&]*--h(?:a(?:rd?)?)?\b`
)

// resetHard matches --hard and its abbreviations --h, --ha and --har, which git
// accepts because no other option of reset starts with "h" (#407).
//
// gitResetHardPattern and gitCleanForcePattern are the same patterns the
// "git reset --hard"/"git clean -f" rules above match, factored out so
// IsGitResetHard/IsGitCleanForce can reuse them
// without duplicating or recompiling the pattern.
var gitResetHardPattern = regexp.MustCompile(`\bgit(?:` + gitOption + `)*` + resetHard)
var gitCleanForcePattern = regexp.MustCompile(`\bgit(?:` + gitOption + `)*\s+clean\b[^|;&]*-\w*f`)

var optionedResetHardPattern = regexp.MustCompile(`\bgit(?:` + gitOption + `)+` + resetHard)

// IsGitResetHard reports whether cmd holds a git reset --hard with none of
// git's own options, the only form whose HEAD is read before it runs.
func IsGitResetHard(cmd string) bool {
	// Not a plain match of its own: "--git-dir=.git reset" reads as "git reset".
	return gitResetHardPattern.MatchString(cmd) && !IsOptionedGitResetHard(cmd)
}

// IsOptionedGitResetHard reports whether cmd holds a git reset --hard with
// git's own options before reset. Those can name another repository (-C,
// --git-dir), so the HEAD of the folder the line starts in would be the wrong
// one to go back to (#329).
func IsOptionedGitResetHard(cmd string) bool {
	return optionedResetHardPattern.MatchString(cmd)
}

// IsGitCleanForce reports whether cmd contains a git clean -f invocation.
func IsGitCleanForce(cmd string) bool {
	return gitCleanForcePattern.MatchString(cmd)
}

// chmodSegment, chownSegment, and recursiveFlag isolate a chmod/chown
// invocation's own segment and its recursive flag, the same patterns the
// "chmod recursive"/"chown recursive" rules above already match, factored
// out for reuse rather than duplicated.
var chmodSegment = regexp.MustCompile(`\bchmod\b[^|;&]*`)
var chownSegment = regexp.MustCompile(`\bchown\b[^|;&]*`)
var recursiveFlag = regexp.MustCompile(`-[a-zA-Z]*R[a-zA-Z]*\b|--recursive\b`)

// RecursivePermissionTargets returns every path a recursive chmod or chown
// invocation would apply to, resolved to absolute paths against wd, for
// internal/undo's metadata-backup mechanism to record each path's current
// mode/owner before the change runs. The first non-flag token — chmod's
// MODE or chown's OWNER[:GROUP] spec — is skipped; every remaining
// non-flag token is a target, since both commands accept multiple targets
// in one invocation the same way rm does.
func RecursivePermissionTargets(cmd, wd string) []string {
	cmd = readRedirects(cmd).args
	seg := chmodSegment.FindString(cmd)
	if seg == "" || !recursiveFlag.MatchString(seg) {
		seg = chownSegment.FindString(cmd)
		if seg == "" || !recursiveFlag.MatchString(seg) {
			return nil
		}
	}

	var positional []string
	for _, tok := range tokenizeShellWords(seg)[1:] { // [0] is the command name itself
		if !strings.HasPrefix(tok, "-") {
			positional = append(positional, tok)
		}
	}
	if len(positional) < 2 { // need at least a mode/owner spec plus one target
		return nil
	}

	var targets []string
	for _, tok := range positional[1:] { // positional[0] is the mode/owner spec
		if filepath.IsAbs(tok) {
			targets = append(targets, tok)
		} else {
			targets = append(targets, filepath.Join(wd, tok))
		}
	}
	return targets
}

// ddSegment and mkfsSegment isolate a dd/mkfs invocation's own segment.
var ddSegment = regexp.MustCompile(`\bdd\b[^|;&]*`)
var mkfsSegment = regexp.MustCompile(`\bmkfs(\.\w+)?\b[^|;&]*`)

// RawWriteOverwriteTarget returns the absolute path of an existing regular
// file a dd or mkfs invocation would overwrite, if any. dd and mkfs write
// into an existing regular-file target's own inode rather than replacing
// it — the same in-place-mutation shape sed -i and cp's overwrite already
// get content-backup for (cp verified empirically, Session 25) — but only
// when the target actually is a regular file. dd/mkfs's overwhelmingly
// common real target is a raw block device, not a regular file at all;
// this deliberately returns ok=false for anything that isn't a regular
// file (a device, a directory, or a path that doesn't exist yet and so has
// nothing to protect) rather than attempting to back up a device's data,
// which a bounded pre-execution backup cannot meaningfully do (see
// docs/safety-model.md).
func RawWriteOverwriteTarget(cmd, wd string) (string, bool) {
	cmd = readRedirects(cmd).args
	var target string
	if seg := ddSegment.FindString(cmd); seg != "" {
		for _, tok := range tokenizeShellWords(seg) {
			if v, ok := strings.CutPrefix(tok, "of="); ok {
				target = v
				break
			}
		}
	} else if seg := mkfsSegment.FindString(cmd); seg != "" {
		tokens := tokenizeShellWords(seg)
		for _, tok := range tokens[1:] {
			if !strings.HasPrefix(tok, "-") {
				target = tok
			}
		}
	}
	if target == "" {
		return "", false
	}

	path := target
	if !filepath.IsAbs(path) {
		path = filepath.Join(wd, path)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return path, true
}

// tokenizeShellWords splits s into words on unquoted whitespace, respecting
// single and double quotes as POSIX shells do for a plain literal (no
// variable expansion, no escape sequences inside quotes — this package does
// not track variable values by design, see the gap notes above). Good
// enough for path arguments in a proposed command; not a general shell
// lexer.
func tokenizeShellWords(s string) []string {
	var words []string
	var cur strings.Builder
	var inSingle, inDouble, has bool

	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inSingle:
			if c == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(c)
			}
		case inDouble:
			if c == '"' {
				inDouble = false
			} else {
				cur.WriteByte(c)
			}
		case c == '\'':
			inSingle, has = true, true
		case c == '"':
			inDouble, has = true, true
		case c == ' ' || c == '\t':
			// An empty word is never a path, and joined to the working folder
			// it would name the folder itself.
			if has && cur.Len() > 0 {
				words = append(words, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteByte(c)
			has = true
		}
	}
	if has && cur.Len() > 0 {
		words = append(words, cur.String())
	}
	return words
}

// Protected reports whether any capture mechanism that backupBeforeIrreversible in
// cmd/synapse engages for an irreversible command applies to cmd: content backup,
// overwrite backup, trash, recursive-permission backup, or a git restore point. It
// says nothing about whether that capture would actually restore the prior state.
func Protected(cmd, wd string) bool {
	if len(ContentMutationTargets(cmd, wd)) > 0 {
		return true
	}
	if _, ok := CpOverwriteTarget(cmd, wd); ok {
		return true
	}
	if _, ok := RawWriteOverwriteTarget(cmd, wd); ok {
		return true
	}
	return len(TrashTargets(cmd, wd)) > 0 ||
		len(RecursivePermissionTargets(cmd, wd)) > 0 ||
		IsGitResetHard(cmd) || IsGitCleanForce(cmd)
}

// special reports a FIFO, socket or device, which has no content to save and
// can block whatever opens it.
func special(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode()&(os.ModeNamedPipe|os.ModeSocket|os.ModeDevice) != 0
}
