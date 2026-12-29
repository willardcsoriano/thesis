# Defect #619: undo lost track of a file moved below the folder's first level

## Overview

With the analysis off (`SYNAPSE_ANALYSIS=off`), `synapse` learns what a line did by listing the working directory before and after it, one level down. A plain `mv` whose source or destination is deeper, or outside the folder, showed there only as a file gone or a file made. Undo then left the moved file where it went, or, where the destination looked new, removed it, without asking or warning first. Undo now also follows the one file a plain `mv` names, by its identity, and moves it back. A plain `mv` to another filesystem, which copies the file and cannot be followed this way, now asks first.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `mv a sub/deep`, `mv sub/deep/x y`, `mv sub/deep newdir`, `mv a ..`, `mv /elsewhere/file .`, `mkdir d && mv sub/deep/x d`.

**Cost:** undo did not bring the file back. It stayed at the destination, or was removed from there and left only in the copy undo keeps before removing anything.

**Fix:**

- Before a plain `mv` with the analysis off, the file at the source name is noted by its identity. After the line, it is looked for at the two places the destination can mean. Where the very same file is there, the move is journaled in place of what the listings made of those files.
- Nothing is recorded where the file is still at its source, or is at neither place.
- Nothing is recorded to a place that already held the file before the line, as a second name of it (a hard link) does: undo would rename that name away, though nothing was moved.
- Nothing is recorded for a line that resets a repository (`git reset --hard`), whether or not the reset ran. Undo resets after it moves files back, so the file moved back would be written over, with any edit not committed. The moved file stays where the line put it, as it did before this fix.
- A plain `mv` whose source and destination are on different filesystems asks, with the warning that undo will not bring the files back.

**Not covered:** with the analysis on, a move to another filesystem is still not put back (#631). A move inside a loop, which can overwrite a file unasked with the analysis off, is #632. *Both fixed on 2026-12-29, and the two numbers above are the wrong way round: the move to another filesystem is #632 (`7bca1750`, undo puts the file back) and the move inside a loop is #631 (`b58442c1`, the line asks). What is still limited across filesystems is limitation 4 in `recoverability-analysis.md`, section 11.*

**Tests:** `TestOffMoveOutsideTheListingsIsUndone`, `TestOffMoveFromOutsideTheFolderIsUndone`, `TestOffMoveBesideAGitResetKeepsTheUncommittedEdit`, `TestOffUndoLeavesAHardLinkOfAFileNotMoved`, `TestMoveWatch` and the cases beside it, and `TestKnownPlainShapes`.

```
cd prototype && go test ./cmd/synapse ./internal/undo ./internal/precapture -run 'TestOffMove|TestOffUndo|TestMoveWatch|TestKnownPlainShapes'
```

Last passed 2026-12-29.
