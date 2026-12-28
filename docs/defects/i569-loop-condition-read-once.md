# Defect #569: a loop's condition was read only before the body

## Overview

Recorded on 2026-12-28 under issue #569. The analysis read a `while` or `until` loop's condition once, before the body, although bash runs it again after every pass, in whatever state the body left. A link the body made, a folder it moved or a variable it changed could turn a harmless write in the condition into an overwrite of the user's file, and the line ran unasked. The condition is now analysed before the first pass and again after the body.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `until cp s n/f; do ln -s o n; done`, the same with `echo >`, `tee` or `mv` in the condition, `until cp s n/f; do mv o n; done`, and `d=n; until cp s $d/f; do d=o; done`.

**Cost:** `o/f` was overwritten without a question and, with the analysis strict, without a way back.

**Fix:** the condition is read before the loop, as it was, and read once more after the analysed body, in the state the body left. The second reading only adds what the condition would do; the names stay as the body left them. Where it would change what a name stands for (a move, a link, a folder it makes, or a removal of a name an earlier move filled), the line asks, since the names cannot be carried either way. A variable or working folder it would change is treated as not known from then on.

**Where the condition is not read again:** the loop keeps the old single reading, so #569 still applies to it, where the loop holds `break`, `continue`, `return`, something that can run one (`eval`, `source`, `.`, `command`, `builtin`, `trap`, `mapfile`, `readarray`) or a command not named in plain text. Such a loop can be left between the body and the condition. An earlier version of the fix read the condition as part of the body and forgot what the body had done: `while a=new; do a=keep; break; done; echo x > $a` ran unasked and lost `keep`. The same holds where the condition holds a loop of its own, which would otherwise be analysed three times over at every depth (14 levels took over five minutes).

**Found in review:** one line can name one file two ways, the folder as the line reaches it and as it really is, when the session folder is reached through a symlink, or through a link inside it. Reading the condition twice made more lines do this, and lines with no loop already did. Undo put the copy of the file's contents back, then compared the names as spelled, took the file it had just restored for one the line had created, and removed it (`until mv keep bak && cp s keep; …` and, with no loop, `mv keep bak && echo x > bak && ln -s o keep`). Undo now compares them by the folder each is really in. Dropping the second copy when it is taken was tried first and rejected: undo also uses that copy to keep hard-linked names together, so other lines lost files.

**Found in review, a second time:** taking a move in the second reading for done hid a later loss, because the condition may be skipped or fail: `until test -e new || mv new z; do mv keep new; done; unlink new` ran unasked and lost `keep`. This is why the names are put back.

**Found in review, a third time:** putting the names back without asking hid losses too. A move the second reading turned back into a copy was taken for a move again (`until test -e new || unlink new; do mv keep new; done; cp s new`), and a name the second reading made was forgotten (`until mv z n; do mv keep z; done; echo x > n`, and the same with a link, a folder or a variable). All ran unasked and lost `keep`. This is why a changed name now asks.

**What now asks that ran before:** a loop whose condition writes something the body has just changed, and a loop that only tries a move (`until mv a b; do sleep 1; done`). Some loops that end on their condition's first success now warn that undo will not bring things back, where before they promised an undo: the analysis cannot tell that the body never runs. With the analysis capturing, such a line may still run unasked where the copies taken before it restore it. Where the condition would change what a name stands for on its second reading, the line now asks, although `main` or an earlier version of the fix followed the change: `d=y; until cp s $d/f; do d=o; done`, and `d=zz/y; until mv keep $d; do d=n/k; done; unlink n/k`.

**Not covered:** as for any loop body, one pass is analysed from the join of the states, not each pass in turn. `break` and `continue` are not followed (#579). `cp s n/f; mv o n` with no loop still runs unasked (#575). In a session folder reached through a symlink, `until mv h1 lk && grep -q new lk; do cat s > lk; break; done`, with `h1` hard-linked, is not fully undone, as before this change.

**Tests:** from `prototype/`, `go test ./cmd/synapse -run 'ALoopCondition|NamingAFileTwoWays|ALoopLeftEarly|AMoveInALoopCondition|ASecondReading'` (`loopcondition_test.go`) and `go test ./internal/effects -run LoopsInLoopConditions`, last passed 2026-12-28.
