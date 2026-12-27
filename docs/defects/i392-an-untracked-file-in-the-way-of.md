# Defect #392: an untracked file in the way of the target commit was overwritten unwarned

## Overview

Defect #392 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): an untracked file in the way of the target commit was overwritten unwarned. It was recorded on 2026-12-25. It is tracked as issue #392, and it was numbered defect 37 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git checkout -f other`, `git reset --hard other`, `git switch -f other` (and `--discard-changes`), `git checkout other -- .`, `git restore --source=other .`, each with an untracked or ignored file that has the same name as a file `other` holds.

**Cost:** the preview listed only the files that differ from HEAD, so a file git does not track was never on it. Git overwrites such a file with no refusal when the line forces the switch, resets hard, or names paths, and nobody was asked. Found by the review of #318, on the code before #318 as well. A second fault came out of the first test: `git reset --hard other` removes a folder that only `other` holds, and undo's content restore could not write a saved file back into the folder that was no longer there.

**Fix:** the analysis reads the target commit's file list and the index (`git rev-parse`, `ls-tree`, `ls-files` through the read-only resolver) and writes, for each file of the target that the index lacks and that exists, the file itself, or the first file standing where the target has a folder. A folder where the target has a file, or a commit that cannot be read, makes the line ask. A resolver that exits non-zero is not an error, so the commit is first checked with `rev-parse --verify` to tell a missing commit from an empty tree. Undo's content restore now makes the saved file's folder again. The reviewer's other option, a snapshot of the whole working tree and index before every such command, was not taken: it is a larger design that would also change what the other git rules save, and the narrow read covers the lines in the issue.

**Not covered:** a switch or checkout without a force flag and without paths is left alone, because git refuses when a non-ignored untracked file is in the way. It still overwrites an ignored file silently, which is raised apart. A branch name that only exists on a remote (`git checkout feature`) is not forced, so it is not read.

**Effect:** a forced switch, a hard reset to another commit and a checkout or restore of paths from another commit save the files in their way, and ask when the commit cannot be read. Tests: `prototype/cmd/synapse/gituntracked_test.go` runs twelve lines through the loop in the strict and capture modes and checks the folder after undo (twenty rows failed before the fix); `TestGitTargetOverUntrackedFiles` in `internal/effects` and `TestContentRestoreMakesItsFolderAgain` in `internal/undo`. Round 7: see the report on #392.
