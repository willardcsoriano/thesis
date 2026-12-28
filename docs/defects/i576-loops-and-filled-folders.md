# Defect #576: loops, early exits and filled folders

## Overview

Recorded on 2026-12-28 under issues #575, #576 and #579. The analysis reads a loop body a fixed number of times, treats every statement in it as running, and reads a move by the names it gives. Where bash did otherwise, an existing file could be overwritten without a question: a later pass wrote through a name the body had changed, `break` or `continue` skipped the statement that would have redirected a write, or a move onto a folder filled earlier in the line renamed a folder over it. These shapes now ask and say that undo will not bring things back.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shapes:** `until cp s n/f; do mv m n; ln -s o m; done` (#576), `d=n; while true; do d=o/f; break; d=n; done; cp s $d` (#579) and `cp s n/f; mv o n` (#575), each with an existing `o/f`.

**Cost:** the existing file was overwritten or removed without a question.

**Fix:** ask instead of following each spelling, as for the other rare shapes ([#552](i552-rare-shapes-ask.md)). A line asks where a loop body moves or links a name; where `break`, `continue` or a command that cannot be read may leave a loop with part of its body still to run; where a loop's condition holds a loop; and where a move goes onto a folder the line has put something in. A `while` or `until` condition is read again after the body however the loop may be left, since `continue` returns to it. A confirmed line still keeps the copies of what was listed.

**Why not follow them:** following each pass, each way out of a loop and each name a move gives was the alternative. Each round of review of the earlier loop fix ([#569](i569-loop-condition-read-once.md)) found another spelling that lost a file, and these shapes are rare in real lines.

**What now asks that ran before:** a `while` or `until` loop, or a `for` loop over items not known beforehand, that moves or links a name; a `for` loop over known items that does so and can be left early; a loop that may skip part of its body, such as `[ -s "$f" ] || continue; rm "$f"`; and a loop with a loop in its condition.

**Not covered:** the check for a filled folder compares names as the line spells them, so a `cp`, `touch` or redirect into a folder inside one the line has renamed is not seen as filling it. Every such line tried was undone completely.

**Tests:** from `prototype/`, `go test ./cmd/synapse -run 'LoopAndMoveShapes|OrdinaryLoopsAndMoves|ApprovedLoopShape'` (`loopshapes_test.go`), last passed 2026-12-28.
