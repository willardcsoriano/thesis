# Defect 34: `xargs git` with the subcommand on stdin read as read-only

## Overview

Defect 34 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `xargs git` with the subcommand on stdin read as read-only. It was recorded on 2026-12-25. It is tracked as issue #389. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `echo reset -q --hard | xargs git`, `echo stash | xargs git`, `echo checkout -q -f | xargs git`, and the same with `-C .` after `git`. The review of the first fix found `echo . reset -q --hard | xargs git -C` and `echo user.name=x stash | xargs git -c`, where a trailing `-C` or `-c` takes the one stand-in operand as its value.

**Cost:** `git` with no subcommand on the line is read-only (it prints its help), and xargs adds the words from stdin only when it runs. So the line gave no question and no undo, and each one lost local changes. Found by the review of #332; the loss is the same on main before it.

**Fix:** a git call that xargs adds operands to, and that names no subcommand yet, is analysed with one stand-in operand, as `git config` already was (#346), so it is no longer read-only. With resolution on, the producer is read and the subcommand that arrives is judged as usual. The fail-closed check of the line does the same. When that operand is consumed as the value of a trailing `-C` or `-c`, a second one is added. A subcommand on the line, or `-I` replacement, is not changed.

**Effect:** `xargs git` with no subcommand asks when it cannot be resolved. A bare `git` or `git --version` on its own stays read-only. Tests: `prototype/internal/effects/gitxargs_test.go`, and `prototype/cmd/synapse/gitxargs_test.go`, which runs each line through the loop with the analysis strict and checks the folder after undo; with the new case taken out of the xargs rule, seven rows fail across the two; with the second stand-in taken out, the two `-C` and `-c` rows fail in the loop test and two lines fail in the unit test. Round 7: see the report on #389.
