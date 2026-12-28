# Defect #409: a branch create that git refuses was undone by deleting the branch already there

## Overview

`git checkout -b other` and `git switch -c other` with `other` already there are refused by git and change nothing. The analysis had still recorded the create with the inverse `git branch -D other`, and undo then deleted the branch that was there before the line ran. A branch that was never merged is reachable only by that name, so its commits were lost. An existing name now asks and records no inverse, and the inverse of a new name deletes only a branch that is there.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

Recorded on 2026-12-26.

**Lines:** `git checkout -b other`, `git checkout -q -b other`, `git switch -c other`, `git switch -c other HEAD~1`. A create at a start point that is not a branch with `--track` (`git switch -c nb --track HEAD~1`) is refused too, and is covered by the rule of #466.

**Fix (`gitNewBranch` in `prototype/internal/effects/adapters.go`):**

- `refs/heads/<name>` is read first. When it exists, the line is unrecoverable and records no inverse. It still asks, because the branch is looked for in the repository as it is before the line runs: the line may run in another one (`-C`, `--git-dir`, `GIT_DIR`) or remove the branch first, and then it does create one and rewrites the tree.
- A name containing `@{` asks and records no inverse (#414). Git expands `@{-1}` to the branch checked out before this one, at the create and again at undo, so a recorded delete would take whatever branch that is by then.
- The inverse of a create runs `git branch -D` only if the branch exists when undo runs, so a create that failed for a reason the analysis does not predict leaves nothing to delete.

The guard is weaker than knowing the line succeeded: a branch that appears between the line and its undo is still deleted. Recording the line's exit status in the journal would close that and is a larger change, not made here.

**Tests:** `prototype/internal/effects/gitnewbranch_test.go` (the analysis, and the guarded delete run for real), `prototype/cmd/synapse/gitbranch_refused_test.go` (the refused lines through the loop, refs compared before and after undo), `gitbranchexists_test.go` (an existing name still asks) and `gitbranchname_test.go` (no spelling of a create leaves undo deleting another branch).
