// Package gate joins the effect analysis to the undo mechanisms: it decides
// whether a command needs confirmation, captures what the analysis says must be
// captured before the command runs, and builds the journal entry that undoes it.
//
// It is the only place that knows both internal/effects (what a command will do)
// and internal/undo (how to put it back), so the runtime and the recovery harness
// exercise the same code.
package gate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"synapseos/internal/birthtime"
	"synapseos/internal/effects"
	"synapseos/internal/undo"
)

// Policy is when the gate asks the user.
type Policy string

const (
	// Strict asks unless the command is recoverable with no capture needed — the
	// behaviour of the gate before the analysis existed.
	Strict Policy = "strict"
	// Capture asks only when the command is unrecoverable. Anything that can be
	// captured is captured silently and undone with `synapse undo`.
	Capture Policy = "capture"
)

// Decision is the analysis of one command and what to do about it.
type Decision struct {
	Analysis *effects.Analysis
	Verdict  effects.Verdict
	Plan     effects.Plan
	Confirm  bool
	// Confident is true when the analysis found nothing it could not resolve, so
	// the effect set is complete and the plan can stand in for the legacy backups.
	Confident bool
	// PlanStands is true when Capture is what to run before the command: always
	// when Confident, and also for a shape that only asks (effects.IssueUnfollowed),
	// so that saying yes does not give up the copies.
	PlanStands bool
}

// Decide analyses cmd in dir. The analyzer decides how resolution runs: a nil Run
// disables it and anything that needs it fails closed.
func Decide(ctx context.Context, an *effects.Analyzer, cmd string, p Policy) Decision {
	res := an.Analyze(ctx, cmd)
	v := res.Verdict()
	d := Decision{Analysis: res, Verdict: v, Plan: res.Plan(), Confident: len(res.Issues) == 0, PlanStands: res.PlanStands()}
	switch p {
	case Capture:
		d.Confirm = v.Class == effects.Unrecoverable
	default:
		d.Confirm = v.Class != effects.Recoverable
	}
	return d
}

// rewritten lists the files that are under a removed path and written again, apart
// from those in have. The removal may not run (rm -i answered no), and the write
// then lands in the original, which the hardlink kept for the removal shares, so
// these need a copy of their own (#560).
func rewritten(efs []effects.Effect, have []string) []string {
	var removed, out []string
	seen := map[string]bool{}
	for _, p := range have {
		seen[p] = true
	}
	for _, ef := range efs {
		if ef.Kind == effects.Remove && ef.MovedTo == "" {
			removed = append(removed, ef.Path)
			continue
		}
		if (ef.Kind != effects.Create && ef.Kind != effects.Write) || seen[ef.Path] {
			continue
		}
		for _, r := range removed {
			if ef.Path != r && !strings.HasPrefix(ef.Path, r+"/") {
				continue
			}
			if fi, err := os.Lstat(ef.Path); err == nil && fi.Mode().IsRegular() {
				seen[ef.Path] = true
				out = append(out, ef.Path)
			}
			break
		}
	}
	return out
}

// Capture takes every capture in the plan and returns a journal entry that undoes
// the command: renames and compressions move back, what the command created is
// removed, and what it overwrote, removed, or re-moded is restored from capture.
// Call it immediately before running the command. Failures are returned beside
// whatever did succeed, because a partial safety net is better than none.
func (d Decision) Capture(dir, cmd string) (undo.Entry, []error) {
	e := undo.Entry{Timestamp: time.Now(), Command: cmd, Dir: dir}
	var errs []error

	var content, trash, meta []string
	for _, c := range d.Plan.Captures {
		switch c.Mechanism {
		case effects.Content:
			// A content capture copies a file. Of a folder it saves nothing and
			// reports nothing, so the failure is raised here (#621).
			if fi, err := os.Lstat(c.Path); err == nil && fi.IsDir() {
				errs = append(errs, fmt.Errorf("backing up %s: it is a folder, and only a file can be copied", c.Path))
				continue
			}
			content = append(content, c.Path)
		case effects.Trash:
			trash = append(trash, c.Path)
		case effects.Metadata:
			meta = append(meta, c.Path)
		case effects.Inverse:
			for _, argv := range c.Inverse {
				e.Inverses = append(e.Inverses, undo.Inverse{Argv: argv, Sudo: c.Sudo})
			}
		case effects.GitHead:
			sha, err := undo.CaptureGitHead(c.Path)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			// One commit for each repository: the line may reset several, and
			// none of them need be the folder it runs in.
			e.GitRepos = append(e.GitRepos, undo.GitRepo{Dir: c.Path, SHA: sha})
		}
	}
	if !d.Confident {
		content = append(content, rewritten(d.Analysis.Effects, content)...)
	}
	// Read before the captures: what mv may copy is saved along with them.
	var copied []string
	e.Moves, copied = moves(dir, d.Analysis.Effects)
	var cerrs []error
	if len(content) > 0 {
		e.ContentBackups, cerrs = undo.BackupContent(content)
		errs = append(errs, cerrs...)
	}
	// What mv copies is saved apart from the other removals: see keepCopied.
	trash = slices.DeleteFunc(trash, func(p string) bool { return slices.Contains(copied, p) })
	if len(trash) > 0 {
		keep := undo.TrashPreserve
		if d.Plan.CopyTrash {
			keep = undo.TrashCopy
		}
		e.Trashed, cerrs = keep(trash)
		errs = append(errs, cerrs...)
	}
	if len(copied) > 0 {
		saved, cerrs := keepCopied(d.Analysis.Effects)(copied)
		e.Trashed = append(e.Trashed, saved...)
		errs = append(errs, cerrs...)
	}
	if len(meta) > 0 {
		e.MetadataBackups, cerrs = undo.BackupMetadataPaths(meta)
		errs = append(errs, cerrs...)
	}

	moveTargets := map[string]bool{}
	for _, ef := range d.Analysis.Effects {
		if ef.Kind == effects.Remove && ef.MovedTo != "" {
			moveTargets[ef.MovedTo] = true
		}
	}
	seen := map[string]bool{}
	for _, ef := range d.Analysis.Effects {
		if ef.Kind == effects.Create && !moveTargets[ef.Path] && !seen[ef.Path] {
			seen[ef.Path] = true
			e.Created = append(e.Created, rel(dir, ef.Path))
			if id, ok := undo.IDOf(ef.Path); ok {
				if e.Preexisting == nil {
					e.Preexisting = map[string]undo.FileID{}
				}
				e.Preexisting[rel(dir, ef.Path)] = id
				if born := birthtime.Of(ef.Path); born != 0 {
					if e.PreexistingBorn == nil {
						e.PreexistingBorn = map[string]int64{}
					}
					e.PreexistingBorn[rel(dir, ef.Path)] = born
				}
			}
		}
	}
	sort.Strings(e.Created)
	return e, errs
}

func rel(dir, p string) string {
	if r, err := filepath.Rel(dir, p); err == nil {
		return r
	}
	return p
}
