# Defect #626: a break in a loop condition, or hidden in eval, left the loop unread

## Overview

Two more spellings of the loop shape of defect #576 lost a file. On `d=n; while d=o/f; break; d=n; do :; done; cp s $d` the analysis read the condition to its end and took `d` to be `n`, while bash left the loop with `d=o/f`, so the existing `o/f` was overwritten with no question. On `d=n; for i in 1; do d=o/f; eval 'br\eak'; d=n; done; cp s $d` the question promised that undo could put things back, and undo then had nothing. Both now ask and say that undo will not bring things back.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shapes:** a `break` or `continue` in the condition of a `while` or `until` loop; and one inside a loop body that `eval` reads out of a backslash or a quote, as in `eval 'br\eak'`, `eval br\\eak` and `eval 'b"r"eak'`. Each with an existing `o/f` and a write through a variable the skipped statement would have set.

**Cost:** the existing file was overwritten, with no question in the first shape and with a promise of undo that was not kept in the second.

**Fix:** in `prototype/internal/effects/rareshapes.go`, the check for a loop left early ([defect #576](i576-loops-and-filled-folders.md)) now also walks the condition: any jump there that can leave the loop asks, because the rest of the condition and the body are read as run. The `eval` test took its text as unread only when it held the word `break` or `continue` or an expansion character. `eval` reads its text as shell once more, so a backslash or a quote left in the text can hide the word, and such text is now unread as well.

**What now asks that ran before:** a loop whose condition holds `break` or `continue`, such as `while read x || break; do …; done`; and a loop body that runs `eval` on text holding a quote or a backslash and has a statement after it.

**Not covered:** nothing known. A function, a trap or a sourced file that jumps out of a loop was tried, and each already asked; an alias for `break` is not run at all.

**Tests:** the #626 rows of `TestLoopAndMoveShapesAsk`, in the strict and capture modes, with a plain and a linked session folder.

```
cd prototype && go test ./cmd/synapse -run 'LoopAndMoveShapes|OrdinaryLoopsAndMoves|ApprovedLoopShape'
```

Last passed 2026-12-29.

**Landed:** 2026-12-29, `343bff26`.
