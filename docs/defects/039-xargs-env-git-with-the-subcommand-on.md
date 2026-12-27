# Defect 39: `xargs env git` with the subcommand on stdin read as read-only

## Overview

Defect 39 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `xargs env git` with the subcommand on stdin read as read-only. It was recorded on 2026-12-26. It is tracked as issue #412. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `echo reset -q --hard | xargs env git`, `echo -q --hard | xargs env git reset`, and the same with `env VAR=x`, `env -i`, `env -u HOME` or `nice env` in front of git.

**Cost:** the fix of defect 34 added its stand-in operand only when the command xargs runs is named `git`. With `env` in front, the line was read as `env`, which is read-only in every form, so it gave no question and no undo, and each one lost local changes. The fail-closed check let the same lines through.

**Fix:** the stand-in is added to a git call behind any wrapper (`env`, `nice`, `timeout` and the rest of the wrapper table), since a wrapper hands its command the same late operands. The read-only shortcut for `env` under xargs now judges what `env` runs, with its stand-in, and no longer `env` alone. The rest reaches the wrapper's own resolution, which judges the subcommand that arrives. `xargs env git status` and `log` stay read-only.

**Effect:** `xargs env git` with no subcommand asks when it cannot be resolved. Tests: `prototype/internal/effects/gitxargs_test.go`, and `prototype/cmd/synapse/gitxargs_test.go`, which runs each line through the loop with the analysis strict and checks the folder after undo; with the fix reverted, three loop rows and most of the new unit rows fail. Round 7: see the report on #412.
