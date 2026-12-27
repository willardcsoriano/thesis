# Defect 78: rsync's old spelling `--remove-sent-files` deleted the source unasked

## Overview

Defect 78 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): rsync's old spelling `--remove-sent-files` deleted the source unasked. It was recorded on 2026-12-26. It is tracked as issue #479. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `rsync -a --remove-sent-files dir_a/item.txt dir_c/`, and the same with `dir_a/` as the source or the option before `-a`.

**Cost:** `--remove-sent-files` is the old name of `--remove-source-files`: rsync deletes each file it sent under either one. The analysis tested only the new name, so the line was resolved by a dry run as a plain copy, ran without asking, and undo did not bring the source back. Checked on rsync 3.5.0 (2026-12-26): the old spelling deletes the source, and rsync accepts no abbreviation of its options (`--remove-sent`, `--remove-source`, `--remove-s` and `--remove-sent-file` all fail with "unknown option" and leave the source), so the exact spelling is the only other form.

**Fix:** `ruleRsync` in `adapters.go` treats `--remove-sent-files` like `--remove-source-files`: the line asks, and no dry run is trusted to list what it leaves. The dry-run safety model in `soundness_test.go` and the resolver table in `resolvers_test.go` list the old spelling beside the new one.

**Effect:** more lines are warned about: any rsync line with the old option. Tests: `prototype/cmd/synapse/rsyncsentfiles_test.go` (the loop with the resolver on, strict and capture, three lines with the old spelling and the new spelling as a control; 6 of the 8 runs fail on the base, the two controls pass), and a row in `prototype/internal/effects/resolvers_test.go`. A first version of the loop test passed on the base because the loop tests turn the resolver off, and without a resolver rsync asks anyway; the test now sets `SYNAPSE_RESOLVE=auto`.
