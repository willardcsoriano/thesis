# Defect 60: `git checkout -m` and `switch -m` read as a plain switch

## Overview

Defect 60 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `git checkout -m` and `switch -m` read as a plain switch. It was recorded on 2026-12-26. It is tracked as issue #459. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git checkout -m HEAD~1`, `git checkout --merge HEAD~1`, `git checkout -qm HEAD~1`, `git switch -m --detach HEAD~1`, `git switch --merge --detach HEAD~1`, with a tracked file that differs between the two commits and carries a local edit. Found while reviewing #408; `checkout -m -b` is #410 and is not this.

**Cost:** a switch with no `-f` refuses to overwrite a local edit, so the analysis read any switch without `-f` as one that overwrites nothing and listed no file. `-m` (`--merge`) carries the edit into the target with a three-way merge, which rewrites the file with the merged text. The line ran as recoverable with nothing captured, and undo could not put the edit back, in strict and in capture mode.

**Fix:** `-m` and `--merge` now count with `-f`, `--force` and `--discard-changes` as a switch that rewrites dirty tracked files, so the preview lists them and the loop captures them. The listing is every dirty tracked file, which is more than the merge touches and never less.

**Effect:** a `checkout -m` or `switch -m` to another commit in a repository with local edits is captured and undone exactly; one that changes nothing is the same as before. Tests: `prototype/cmd/synapse/gitcheckoutmerge_test.go` (loop, strict and capture, seven lines that failed on the base and three controls that must stay undone) and `TestCheckoutMergeListsTheDirtyTrackedFile` in `prototype/internal/effects/gitcheckoutmerge_test.go` (six lines that failed on the base).
