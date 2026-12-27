# Defect 79: Racing glob copies, list-file and destination writes

## Overview

Defect 79 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): racing glob copies, list-file and destination writes. It was recorded on 2026-12-26. It is tracked as issue #481. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `{ sleep 0.3; cp dir_a/* dir_b; } | touch dir_a/new.txt` (also `cp -r`, `install`, a `for` loop over `dir_a/*`, and `mv dir_a/* dir_b/` against `mv b.txt dir_a/`); `{ sleep 0.3; rsync -a --files-from=list dir_a/ dir_c/; } | echo other > list`; `{ sleep 0.3; rsync -a --delete dir_a/ dir_c/; } | mv b.txt dir_c/`; `{ sleep 0.3; cp -r dir_a/. dir_c; } | mv b.txt dir_c/item.txt`.

**Cost:** the four gaps #253 left open. A glob is expanded from the disk before the line, so a name another stage adds to the directory may or may not be in the set the command acts on, and undo left what it copied or moved behind. rsync decides what to transfer or prune by a dry run of its destination and list files as they were before the line, so a racing write to the `--files-from` list, or a write under a destination it prunes, left its effects unlisted. A move demoted to a captured removal because another stage overwrites its destination was captured as a hardlink, which shares the inode the move puts at the destination and the other stage writes through, so undo returned the overwriting stage's bytes in place of the moved file. Reproduced in the sandbox: 16 of 16 racing runs (8 lines, strict and capture) failed on #253's head.

**Fix:** a glob expansion records the directories it listed (`globDirs`); a command, or a `for` loop, whose words came from a glob and which changed the tree is recorded as a copy read of those directories, so `racingCopies` and the check against a job sent to the background ask when another part creates a name there. rsync records its destination and every list or filter file as roots it compares by content, so any racing create, write, removal, metadata change or touch there asks, even when its own dry run listed nothing. A move demoted by `racingMoves` now also records a write of its source, so the plan keeps its bytes. Tests: `TestGlobAndListRacesAsk` and `TestRacingMoveOverwrittenInPlaceKeepsItsBytes` (unit, every check fails on #253's head) and `TestRacingStagesAskOrAreUndoneExactly` (sandbox, eight racing lines in strict and capture, with two controls that must not ask).

**Effect:** `make ci` passes (skipgate 3285 tests, 0 failed, 4 skipped, analysis coverage 86.2%, 2026-12-26). The round-7 rerun is unchanged: 0 of 5439 rows differ from the committed results.

**Not changed:** the fix asks; it does not resolve the glob or the transfer against everything the other stages can add. `wait` is not modelled. A glob in a directory another stage creates is refused by the existing check.
