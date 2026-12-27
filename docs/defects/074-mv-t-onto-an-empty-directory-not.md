# Defect 74: `mv -T` onto an empty directory not restored

## Overview

Defect 74 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `mv -T` onto an empty directory not restored. It was recorded on 2026-12-26. It is tracked as issue #475. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `mv -T full emptyd` (also `--no-target-directory`, `-fT`, `-Tv`, `mv -T full/sub emptyd`, `mv -T emptyd emptyd2`) with `emptyd` an existing empty directory.

**Cost:** `-T` makes `mv` replace the target instead of moving into it, which it may do to an empty directory. The rule listed that as a write to `emptyd`, so the plan took a content capture of it, and the content capture skips a directory. Undo moved `full` back and `emptyd` was gone. Capture mode ran the line without asking.

**Fix:** `ruleMv` lists the replaced directory as a removal, which the plan trashes, followed by the creation of the new name, so a later part of the line finds something there (`mv -T full emptyd && rm -r emptyd` now trashes `full` as well). A target an earlier part of the same line created or moved into cannot be told to be empty, so the line asks.

**Reproduced:** on the base, 18 of the 30 runs of the loop test failed (9 lines under each policy); the 6 control lines (a free name, `-n`, a non-empty target, a file source, no `-T`, and a plain move followed by `rm -r`) pass on the base and still pass.

**Not covered:** `mv -T full emptyd && echo n > emptyd/k` loses `full/k` on undo. The same happens with a free name (`mv full newname && echo n > newname/k`), so it is not this defect; it is #403.

**Effect:** the plan trashes an empty folder where it took a content capture, and a few chained lines ask. Tests: `prototype/cmd/synapse/mvtargetdir_test.go` (the loop, strict and capture, compares the tree after undo), `prototype/internal/effects/mvtargetdir_test.go`.
