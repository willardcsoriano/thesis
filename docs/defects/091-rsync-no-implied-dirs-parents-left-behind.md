# Defect 91: rsync `--no-implied-dirs` parents left behind by undo

## Overview

Defect 91 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): rsync `--no-implied-dirs` parents left behind by undo. It was recorded on 2026-12-27. It is tracked as issue #480. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `rsync -aR --no-implied-dirs dir_a/./s/t/f dir_c/`, the same with `--no-i-d`, and `rsync -a --no-implied-dirs --files-from=fl dir_a/ dir_c/`.

**Cost:** with `--no-implied-dirs` rsync still creates the parents of a `-R` path (`dir_c/s`, `dir_c/s/t`) and its itemized dry run lists only the file, the same gap as `--mkpath` (defect 57). The line ran without a question and undo left the empty parents behind. Residue only; no content was lost. Found in the review of #445.

**Fix:** `ruleRsync` asks for `--no-implied-dirs` and `--no-i-d` beside `-b`, `--backup-dir` and `--mkpath`, after the dry-run early return, so `rsync -n -aR --no-implied-dirs` still runs. rsync 3.5.0 accepts no other abbreviation of it (`--no-implied`, `--no-implied-d` and `--no-impl` are "unknown option"), so those two spellings are all there are. Checked on the real tool on 2026-12-27.

**Not covered:** a popt alias or configuration that turns the option on without naming it, as in defect 57.

**Effect:** none expected on round 7; see the report on #480. Tests: `prototype/cmd/recoverycheck/nesting_test.go` (`TestRsyncNoImpliedDirsAsks`, 4 lines in 3 variants, all 12 failing on the base, and `TestRsyncImpliedDirsStillRestore`, which keeps the same lines without the option restoring exactly).
