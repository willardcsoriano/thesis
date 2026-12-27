# Defect 84: a removed folder without write permission could not be restored

## Overview

Defect 84 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a removed folder without write permission could not be restored. It was recorded on 2026-12-26. It is tracked as issue #489. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `rmdir dir`, `rmdir ./dir`, `find . -empty -type d -name dir -delete` and `mv dir other`, where `dir` has mode 555, 500 or 550; and `rmdir dir` where `dir` has mode 000, 100 or 300.

**Cost:** renaming a folder into a new parent rewrites its `..` entry, which needs write permission on the folder itself. Undo put a removed folder back from the trash (`putBack`) or moved it back (`moveBack`) with a plain rename, so for a mode-555 folder it failed with "permission denied" and the folder stayed in the trash. Found by the recovery check's variant that undoes from a capture (#458). Separately, `rmdir` of a folder this process cannot read (no owner read) recorded nothing, because the rule swallowed the error from reading it: the line read as harmless while `rmdir` removed the folder, and the save of such a folder is partial.

**Fix:** `renameGranting` (`internal/undo/xfs.go`) tries the rename, and only when it is refused for a folder with no owner write, grants owner write, renames, and sets the exact mode back on the new name. When the second rename fails the mode is put back on the source. `SIGINT` and `SIGTERM` are held until the mode is back, so an interrupt does not leave the folder wider than it was. `SIGKILL` or a power cut inside that window cannot be caught and leaves owner write on the folder. `ruleRmdir` now asks when the folder cannot be read (fail closed), instead of recording nothing.

**Decision on mode 000:** the issue asked that mode 000 be restored too. A folder with no owner read cannot be read by the save, so its save is partial; asking is the safe answer, and a folder that asks is not removed unless the person confirms. `find -empty` cannot match an unreadable folder, and `mv` of it is unaffected. The recovery check's snapshot now records an unreadable folder (marked `unreadable`, its mode still compared) so the harness can set such a case up.

**Not covered:** `rm -d dir` was not modelled by the analysis at all (reproduced as "missing dir" for an ordinary mode-755 folder too); fixed apart, as defect 88 (#505).

**Evidence:** `prototype/internal/undo/nowrite_dir_test.go` (modes 555, 500, 550, each empty and with a file; a failed second rename leaves the mode as it was), `prototype/internal/effects/rmdir_unreadable_test.go`, `prototype/internal/recoverycheck/snapshot_unreadable_test.go`, and `prototype/cmd/recoverycheck/nowritedir_test.go` (the recovery check's undo-from-capture variant, 555, 500, 550 and 000, four commands). Each new test fails on the base. Round 7 rerun: `5439 5439 changed 0 []`.
