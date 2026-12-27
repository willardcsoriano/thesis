# Defect 19: single copies listed wrongly

## Overview

Defect 19 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): single copies listed wrongly. It was recorded on 2026-12-14. It is tracked as issue #255. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 19 | 2026-12-14 | The first development seed of `pilot/make_copies.py`, the generator written for #208's held-out test. 65 of the 71 distinct copies its failures ended in failed on their own, on `main` and on the #208 branch alike | `cp -r SRC/. DST`, a copy of a tree's contents. `rsync -a` or `cp -a` onto an existing directory or file whose mode differs. `rsync` into a destination that does not exist. `cp -r . dir_a`, a copy of a directory into itself | The contents copy was listed as a copy of `SRC` into `DST/SRC`: its files landed unlisted, and an existing file was overwritten uncaptured (`cp -r dir_b/. dir_c` lost `dir_c/item.txt`'s content under "recoverable"). rsync's mode change was not recorded, so undo left the new mode. The directory rsync created was left behind (#254's first item). The copy into itself ran partway and left its copies | A source whose last name is `.` targets the destination itself. A copy into itself asks. rsync's destination becomes a creation whenever its dry run itemizes anything (the dry run prints no `created directory` line for an empty source directory, which the first held-out copy seeds found), and an attribute-only change (permissions, owner, group, ACL, extended attributes) a metadata capture, as does `cp -a`/`-p` onto an existing directory. Tests: `TestSingleCopiesRestore` and `TestCopiesIntoThemselvesAreSafe` in `cmd/recoverycheck`, both run in the sandbox and judged on V3 |

**Effect** (dev VM, 2026-12-14, with defects 15 to 18's fixes beneath it):
- **The 71 single copies:** 71 of 71 restored exactly under V3, against 6 of 71 on `main`.
- **Round 7:** none of the 5,439 decisions changes beyond defect 15's N024; 631 of 631 restored exactly.
- **`make composecheck`** on seed 20261015: 3,096 of 3,096.
- **The generator's first development seed:** 408 of 408 lines it runs restored, against 301 of 414 on defect 15's guard alone. That seed is development data for both defects: it is where they were found.
