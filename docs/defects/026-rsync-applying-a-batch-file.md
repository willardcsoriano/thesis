# Defect 26: rsync applying a batch file

## Overview

Defect 26 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): rsync applying a batch file. It was recorded on 2026-12-16. It is tracked as issue #267. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 26 | 2026-12-16 | Review of defect 15's fixes | `rsync -a --read-batch=b dir_c/`, also with `b` as a separate word, from standard input (`--read-batch=- < b`) or with `-n` | With one operand the rule took the line for a listing and predicted nothing, so it ran with nothing captured. A batch made from another tree overwrote `dir_c/item.txt`, and undo left the batch's content | Any `--read-batch` asks, whatever its operands, because the dry run is not shown to list what a batch would change. Tests: `TestRsyncReadBatchAsks` in the sandbox, a rule-table row, and `--read-batch` among the options a resolver must never receive |

**Effect.** Round 7: none of the 5,439 decisions changes.
