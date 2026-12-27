# Defect #449: a forced branch creation overwrote an untracked file in the way

## Overview

Defect #449 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a forced branch creation overwrote an untracked file in the way. It was recorded on 2026-12-26. It is tracked as issue #449, and it was numbered defect 58 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git checkout -f -b nb other` and `git switch -f -c nb other` (also `-fb`, `--force --create`, `--create=nb`), each with an untracked or ignored file that has the same name as a file `other` holds.

**Cost:** these write `other`'s files over the working tree exactly as `git checkout -f other` does, but the git rule returned after recording the new branch and never read the starting point, so defect 37's save did not run. Checked against git: `checkout -f -b nb other` and `switch -f -c nb other` overwrite the file; `checkout -f -b nb` with no starting point also discards changes to tracked files. The same forms without `-f` are refused by git, and `-B` and `-C` already asked because moving an existing branch is not undone. `--discard-changes` alone does not overwrite untracked files, and git refuses it.

**Fix:** a forced creation now runs the same two reads as a forced switch: the starting point's files against the untracked files, and the tracked changes the force discards. The branch name and starting point are read by `gitNewBranchOperands`. A name attached to its option (`-bnb`, `--create=nb`), a `--`, or an operand count it cannot read makes the line ask. The old code took the first operand as the name, so for `git checkout -bnb other` undo would have deleted the user's branch `other`; that line now asks.

**Effect:** forced creations save the files in their way or ask. Test: the eight rows added to `gituntracked_test.go` (defect 37's), six of which failed in both the strict and capture modes before the fix (the `-B` and `-C` rows already asked). Round 7: see the report on #449.
