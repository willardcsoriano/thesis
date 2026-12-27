# Defect #559: a file moved into a renamed folder was lost when the line wrote or removed it

## Overview

Defect #559 in the recoverability analysis (`prototype/internal/effects`): after a line renamed a folder and moved a file into it, a later write or removal of that file saw nothing there, so nothing was captured and undo could not bring the file back. It came in with the fix for #496 and was found by the review after that fix merged, on 2026-12-27. It is tracked as issue #559. The analysis now looks at what a move of the line put at a path, and carries records below a folder along when the folder moves again. The list of all defects is the files in this folder.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `mv other m && mv a.txt m/d ; echo y > m/d`, with `>>` as the write, with the write in the same `&&` chain or after `;`; and `mv dist dist.old && mv a.txt dist.old/notes && mkdir dist && rm dist.old/notes`.

**Cost:** the first line ran without asking and undo did not bring `a.txt` back. The second asked, gave no warning that undo could not restore it, and `a.txt` was lost.

**Cause:** the destination of a move into a renamed folder is recorded as made at the folder's original path. Looking up the new path therefore found neither a created entry nor, for the path itself, a moved one (`movedOrigin` only looks at the folders above a path). The path read as holding nothing, so a write to it counted as creating a file and a removal as removing nothing.

**Fix:** two parts. `movedHere` reports the data that a move of the line put at a path itself and that has not left it since, and the analysis's `lstat` and `isDir` use it. `recordMove` also records, under the new name, whatever earlier moves had put below the folder being moved, together with whether each name has been emptied; the old names stay, in case the move does not run.

**Effect:** `prototype/cmd/synapse/movedinto_test.go` runs the lines through the loop with the analysis strict and in capture mode, undoes each and compares every file and folder. Each line restores exactly or asks with the warning that undo will not restore it. A mutation check of the six pieces of the fix catches all six. Round 7: see the report on #559.

**Found while probing, not caused by this and not fixed here:** `mv sub m ; mv b.txt sub` runs without asking and loses `b.txt`, listed on #552; a move that does not run (`&& false && mv …`) followed by a removal asks without the warning and loses `a.txt`, listed on #560. Undo of some moves into folders that are then moved still leaves empty folders or copies behind, with nothing lost; that is on the rolling list #553.
