# Defect 36: a forced branch create, or one from another commit, was never previewed

## Overview

Defect 36 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a forced branch create, or one from another commit, was never previewed. It was recorded on 2026-12-25. It is tracked as issue #391. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git checkout -f -b nb HEAD~1`, `git switch -f -c nb HEAD~1`, `git switch --discard-changes -c nb HEAD~1`, and the same without the start point (`git checkout -f -b nb`), with `--force`, with `-m`/`--merge`, or from a start point alone (`git switch -c nb HEAD~1`), also inside `cd sub &&`, `sh -c` and after `;`.

**Cost:** the rule for a branch create recorded the new branch and returned before any preview ran. `-f` and `--discard-changes` throw away local changes to tracked files while the create moves the tree, and a start point moves the files that differ between the two commits. With the analysis in capture mode the line ran with no question and nothing saved, so undo had no file to put back. With the analysis strict every branch create is asked about already, which is why only capture mode showed the loss. Found by the review of #332 (#318); the loss is the same on main before it.

**Fix:** in `ruleGit`, a create that is forced, merged or given a start point is previewed as the forced switch it also is: every tracked file that differs from HEAD gets a write effect, so it is captured and undone. A plain `git checkout -b feature` or `git switch -c feature` is unchanged: it moves nothing and keeps its two state inverses.

**Effect:** more branch creates are captured, and with a changed tracked file the entry holds the files as well as the branch. Tests: `prototype/internal/effects/analyze_test.go` (`TestForcedOrMovedBranchCreateCapturesTheChanges`, six hand mutants of the condition all fail it) and `prototype/cmd/synapse/gitnewbranch_test.go`, which runs each line through the loop in strict and in capture mode and checks the folder after undo; with the change taken out, 8 capture rows fail. Round 7: no decision changed (0 of 5439). Not covered: abbreviated options (`--forc`, `--discard`) reach this rule only once #390 lands, and a create that git refuses still journals its inverse, so undo deletes a branch that was already there (#409).
