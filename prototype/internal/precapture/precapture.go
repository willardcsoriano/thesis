// Package precapture takes the backups the loop makes before a confirmed
// irreversible command on the path where the effect analysis is not confident.
// It is its own package so cmd/studyscore replays the same captures the
// product takes, not a copy of them.
package precapture

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"mvdan.cc/sh/v3/syntax"

	"synapseos/internal/classifier"
	"synapseos/internal/executor"
	"synapseos/internal/termsafe"
	"synapseos/internal/undo"
)

// Runner runs the one command a capture needs run, git clean's dry run, in the
// folder dir. The line holds nothing else from the confirmed command.
type Runner func(ctx context.Context, dir, line string) executor.Result

// overwriters are the commands that change or replace a file that is there.
var overwriters = regexp.MustCompile(`\b(awk|cp|dd|install|ln|mv|rsync|sed|shred|tee|truncate)\b`)

// Covered reports whether Backup can save everything cmd overwrites or removes.
// It is false, and the person is told before being asked, for a line that
// writes a file its text does not name, that moves something and also removes or
// writes, that changes folder and also overwrites, or that holds a git clean next to a part whose effect cannot be told without
// running it, and for a git reset --hard that may be of another repository.
// It is false for a command that replaces files it cannot name from the line
// (after a change of folder), and for a forced ln onto a file that is there
// (#568). It is also false for a line this package would read differently from
// bash (see Misread).
func Covered(cmd, wd string) bool {
	if Misread(cmd) || !Known(cmd, wd) {
		return false
	}
	if classifier.IsOptionedGitResetHard(cmd) || classifier.RedirectTargetsUnknown(cmd) || classifier.WritesUnresolvable(cmd) {
		return false
	}
	if _, replaces := classifier.ForcedLinkReplaces(cmd, wd); replaces {
		return false
	}
	// Backup follows a cd for what rm and git clean remove, but reads what
	// another command overwrites from the starting folder (#560, #568).
	if classifier.ChangesFolder(cmd) && overwriters.MatchString(cmd) {
		return false
	}
	// Backup saves the first command of each kind of overwrite, so a line with
	// two of them leaves the other file overwritten (#589).
	if classifier.MostOverwritesOfOneKind(cmd, wd) > 1 {
		return false
	}
	// A command inside a substitution is checked as a line of its own, so a
	// removal or a write there is not hidden behind the ")" that closes it.
	inner, ok := classifier.SubstitutionCommands(cmd)
	if !ok {
		return false
	}
	for _, c := range inner {
		if !coveredLine(c, wd) {
			return false
		}
	}
	return coveredLine(cmd, wd)
}

// Misread reports a line whose words the copy made before running may read
// differently from bash: one holding a carriage return, which bash keeps as
// part of a word and the parser ends the word at, or an unquoted ~ after = or :,
// which bash may expand where the text keeps it (#550). cd and rm are followed
// with such words as bash keeps them, and echo and printf change no file their
// words name, so a line of those alone is not one unless a redirect targets such
// a word.
func Misread(cmd string) bool {
	if strings.ContainsRune(cmd, '\r') {
		return true
	}
	if !strings.Contains(cmd, "=~") && !strings.Contains(cmd, ":~") {
		return false
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil {
		return true
	}
	tilde, other := false, false
	syntax.Walk(f, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Word:
			tilde = tilde || laterTilde(n)
		case *syntax.Redirect:
			other = other || n.Word != nil && laterTilde(n.Word)
		case *syntax.CallExpr:
			args := n.Args
			for len(args) > 1 {
				if v, _, ok := plainWord(args[0]); !ok || (v != "command" && v != "builtin") {
					break
				}
				args = args[1:]
			}
			if len(args) > 0 {
				switch v, _, ok := plainWord(args[0]); {
				case !ok:
					other = true
				case v != "cd" && v != "rm" && v != "echo" && v != "printf":
					other = true
				}
			}
		}
		return true
	})
	return tilde && other
}

// coveredLine is Covered for one line, without reading its substitutions.
func coveredLine(cmd, wd string) bool {
	if classifier.IsOptionedGitResetHard(cmd) || classifier.RedirectTargetsUnknown(cmd) {
		return false
	}
	plan := planClean(cmd, wd)
	switch {
	case plan.found:
		return plan.complete
	case plan.astray:
		return false
	}
	// Undo puts a moved file back by moving it, so a later write or removal under
	// its new name takes the file with it: "mv a b; echo n > b".
	removes := len(plan.removes) > 0 || len(classifier.TrashTargets(cmd, wd)) > 0
	writes := len(classifier.ContentMutationTargets(cmd, wd)) > 0
	return !(plan.moves && (removes || writes)) && !classifier.IsGitCleanForce(cmd)
}

// ContentTargets are the files Backup copies the contents of before cmd runs.
func ContentTargets(cmd, wd string) []string {
	targets, _, _ := backupTargets(cmd, wd, true)
	return targets
}

// Backup runs every pre-execution backup that applies to
// a confirmed Irreversible cmd, matching each shape the classifier
// recognizes to the mechanism that actually protects it: a content copy
// for something that mutates a file's existing bytes in place, a hardlink
// into trash for something that only removes a directory entry, a
// captured commit SHA for a git reset, and a metadata record for a
// recursive permission change. Every piece is independent and
// best-effort — errOut gets a warning on failure, but nothing here ever
// blocks the execution the user already confirmed.
func Backup(ctx context.Context, cmd, wd string, errOut io.Writer, run Runner) (contentBackups []undo.ContentBackup, trashed []undo.TrashedItem, gitReset string, metadataBackups []undo.MetadataBackup) {
	targets, plan, inner := backupTargets(cmd, wd, true)
	if len(targets) > 0 {
		var errs []error
		contentBackups, errs = undo.BackupContent(targets)
		for _, e := range errs {
			warn(errOut, "could not back up a file before running", e)
		}
	}

	var trashCandidates []string
	// A line with git clean that is fully read has its removals in the plan,
	// each in the folder it runs in. Otherwise rm's names are also read against
	// the starting folder: a cd may be skipped or fail.
	if !(plan.found && plan.complete) {
		trashCandidates = classifier.TrashTargets(cmd, wd)
		for _, c := range inner {
			trashCandidates = append(trashCandidates, classifier.TrashTargets(c, wd)...)
		}
	}
	// An mv onto a file that is there: what it moves away is gone from the
	// folder afterwards, and the file it replaced is saved with the content.
	trashCandidates = append(trashCandidates, classifier.MvSources(cmd, wd)...)
	// The plan follows cd, which the classifier does not.
	trashCandidates = append(trashCandidates, plan.removes...)
	for _, p := range plan.previews {
		dryCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		result := run(dryCtx, p.dir, p.line)
		cancel()
		if result.Err != nil {
			warn(errOut, "could not preview git clean's effect before running", result.Err)
			continue
		}
		for _, path := range parseGitCleanDryRunOutput(result.Stdout) {
			path, ok := unquotePath(path)
			if !ok {
				warn(errOut, "could not read a name git clean would remove", path)
				continue
			}
			if !filepath.IsAbs(path) {
				path = filepath.Join(p.dir, path)
			}
			trashCandidates = append(trashCandidates, path)
		}
	}
	trashCandidates = outermost(trashCandidates)
	if len(trashCandidates) > 0 {
		var errs []error
		keep := undo.TrashPreserve
		if plan.other {
			keep = undo.TrashCopy
		}
		trashed, errs = keep(trashCandidates)
		for _, e := range errs {
			warn(errOut, "could not preserve a file before deleting it", e)
		}
	}

	if classifier.IsGitResetHard(cmd) {
		sha, err := undo.CaptureGitHead(wd)
		if err != nil {
			warn(errOut, "could not capture git HEAD before resetting", err)
		} else {
			gitReset = sha
		}
	}

	permTargets := classifier.RecursivePermissionTargets(cmd, wd)
	for _, c := range inner {
		permTargets = append(permTargets, classifier.RecursivePermissionTargets(c, wd)...)
	}
	if len(permTargets) > 0 {
		var errs []error
		metadataBackups, errs = undo.BackupMetadata(permTargets)
		for _, e := range errs {
			warn(errOut, "could not back up permissions before changing them", e)
		}
	}

	return contentBackups, trashed, gitReset, metadataBackups
}

// backupTargets are the files Backup saves by content for a line, with the
// git clean plan and the substitution commands it read on the way. Without
// laterEdits a later in-place edit on the line is left out, as it was before
// #589.
func backupTargets(cmd, wd string, laterEdits bool) (targets []string, plan cleanPlan, inner []string) {
	targets = contentTargets(cmd, wd, laterEdits)
	// Each command inside a substitution is read on its own. A line that
	// changes folder or names a file only at run time is not read this way:
	// a name resolved here would be the wrong file (RedirectTargetsUnknown).
	inner, _ = classifier.SubstitutionCommands(cmd)
	if !classifier.RedirectTargetsUnknown(cmd) {
		for _, c := range inner {
			for _, t := range contentTargets(c, wd, laterEdits) {
				if !slices.Contains(targets, t) {
					targets = append(targets, t)
				}
			}
		}
	}
	plan = planClean(cmd, wd)
	if plan.found {
		targets = outermost(append(targets, plan.writes...))
	}
	return targets, plan, inner
}

// contentTargets are the files one line overwrites in place, by the shapes the
// classifier reads.
func contentTargets(cmd, wd string, laterEdits bool) []string {
	targets := classifier.ContentMutationTargets(cmd, wd)
	if !laterEdits {
		targets = classifier.FirstSegmentContentTargets(cmd, wd)
	}
	if dst, ok := classifier.CpOverwriteTarget(cmd, wd); ok {
		targets = append(targets, dst)
	}
	if dst, ok := classifier.RawWriteOverwriteTarget(cmd, wd); ok {
		targets = append(targets, dst)
	}
	targets = append(targets, classifier.MvOverwriteTargets(cmd, wd)...)
	return targets
}

// parseGitCleanDryRunOutput extracts the paths git clean -n reports it
// would remove — "Would remove <path>" one per line, directories reported
// with a trailing "/" — the exact shape verified empirically against a
// real git repository (Session 26).
func parseGitCleanDryRunOutput(stdout string) []string {
	const prefix = "Would remove "
	var paths []string
	for _, line := range strings.Split(stdout, "\n") {
		if rest, ok := strings.CutPrefix(line, prefix); ok {
			if strings.HasSuffix(rest, `/"`) {
				rest = strings.TrimSuffix(rest, `/"`) + `"`
			}
			paths = append(paths, strings.TrimSuffix(rest, "/"))
		}
	}
	return paths
}

// warn prints one warning line. Its detail holds file names, which are text
// from outside synapse: controls are shown, not obeyed, and a newline in a name
// cannot start a line of its own.
func warn(errOut io.Writer, what string, detail any) {
	fmt.Fprintf(errOut, "warning: %s: %s\n", what, strings.ReplaceAll(termsafe.Display(fmt.Sprint(detail)), "\n", `\n`))
}

// SavedOnlyByLaterEdits reports that Backup saves content on this line only
// because a later in-place edit is now read. Before that nothing was saved, and
// the undo entry recorded the folder's changes instead (#589).
func SavedOnlyByLaterEdits(cmd, wd string) bool {
	now, _, _ := backupTargets(cmd, wd, true)
	before, _, _ := backupTargets(cmd, wd, false)
	return len(now) > 0 && len(before) == 0
}
