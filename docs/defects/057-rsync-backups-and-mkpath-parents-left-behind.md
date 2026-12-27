# Defect 57: rsync backups and `--mkpath` parents left behind by undo

## Overview

Defect 57 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): rsync backups and `--mkpath` parents left behind by undo. It was recorded on 2026-12-26. It is tracked as issue #268. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `rsync -aI -b dir_a/ dir_c/`, `rsync -aI -b --suffix=.old dir_a/ dir_c/`, `rsync -aI -b --backup-dir=bk dir_a/ dir_c/` and `rsync -a --mkpath dir_a/ new/deep/`.

**Cost:** rsync's itemized dry run lists no creation for a backup (`-b` and `--backup-dir` itemize only the transfer), and with `--mkpath` it reports the missing parents only as a count. Undo therefore removed what was listed and left the backup or the parents: `dir_c/item.txt~`, `dir_c/item.txt.old`, `dir_c/bk/` and, at V1 and V2, `new/` and `new/deep/`. No content was lost; undo did not restore the tree exactly. Reproduced in the sandbox on main with the real rsync 3.5.0, seven shapes at all three variants. The shapes appear in no corpus.

**Fix:** `ruleRsync` asks for `-b`, `--backup`, `--backup-dir` and `--mkpath` (clusters such as `-aIb` included), after the dry-run early return, so `rsync -n -b` still runs. Modelling the backups instead was rejected: a backup's name depends on `--suffix` and on where `--backup-dir` is relative to, `--delete` makes backups too, and an existing backup is overwritten. Tests: `TestRsyncBackupsAndMkpathAsk` (sandbox, V1 to V3, fails on main) and rows in `TestRuleTable`; the neighbour `rsync -aI dir_a/ dir_b/` still restores exactly.

**Not changed:** `--suffix` alone is not a trigger: it makes no backup without `-b` (checked with rsync 3.5.0), and `rsync -aI --suffix -n dir_a/ dir_c/`, where `-n` is the suffix, still runs and restores exactly. A configuration that turns backups on without these options (a popt alias) already asks through the alias checks. rsync abbreviates no long option (`--mkp` and `--backu` are refused by rsync 3.5.0), so only the exact names are matched.

**Effect:** none on round 7: no round-7 line uses these options (the rerun is compared on the pull request).
