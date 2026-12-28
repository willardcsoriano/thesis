# Defect #569: a loop's condition was read only before the body

## Overview

Recorded on 2026-12-28 under issue #569. The analysis read a `while` or `until` loop's condition once, before the body, although bash runs it again after every pass, in whatever state the body left. A link the body made, a folder it moved or a variable it changed could turn a harmless write in the condition into an overwrite of the user's file, and the line ran unasked. The condition is now analysed before the first pass and again after the body.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `until cp s n/f; do ln -s o n; done`, the same with `echo >`, `tee` or `mv` in the condition, `until cp s n/f; do mv o n; done`, and `d=n; until cp s $d/f; do d=o; done`.

**Cost:** `o/f` was overwritten without a question and, with the analysis strict, without a way back.

**Fix:** each analysed pass of a loop is the body followed by the condition, which is what bash runs between two entries of the body.

**Found in review:** reading the condition twice could name one file two ways, the folder as the line reaches it and as it really is, when the session folder is reached through a symlink. The file was then saved both by a copy of its contents and by the trash, undo put it back twice, and the second time moved the first aside, leaving it out of the folder (`until mv keep bak && cp s keep; …`; without a loop, `mv keep bak && cp s keep || { mv keep bak && cp s keep; }` did the same before this change). The trash now leaves out a name whose contents were copied, the two compared by the folder they are really in.

**What now asks that ran before:** a loop whose condition writes something the body has just changed. With the analysis capturing, such a line may still run unasked where the copies taken before it restore it.

**Not covered:** as for any loop body, one pass is analysed from the join of the states, not each pass in turn. In a session folder reached through a symlink, `until cp s n/f; do mv o n; done` still runs unasked with the analysis capturing, and undo does not put `o/f` back; with the analysis strict it asks, but says undo can put things back, which it does not (#575).

**Tests:** `prototype/cmd/synapse/loopcondition_test.go`, which runs the loops in a plain folder and in one reached through a symlink.
