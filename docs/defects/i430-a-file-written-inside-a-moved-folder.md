# Defect #430: a file written inside a moved folder was not restored on undo

## Overview

Defect #430 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a file written inside a moved folder was not restored on undo. It was recorded on 2026-12-26. It is tracked as issue #430, and it was numbered defect 54 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `mv sub moved && echo x > moved/f`, the same with `>>`, `: >`, `sed -i` or `cp`, `mv sub moved && mv moved/f g && echo x > g`, `mv sub moved && mv moved/f moved/h && echo x > moved/h`, and a new file made inside the moved folder (`mv sub moved && echo x > moved/new`).

**Cost:** after undo, `sub/f` held `x`, or was missing, or `sub/new` and `sub/h` were left behind. Two causes. The analysis asked the disk whether `moved/f` exists, and it does not until the line runs, so the write read as a creation of nothing: the effect never reached the redirect to the original path that `destroyMoved` applies to anything inside a moved folder, and nothing captured the file's bytes. A move out of `moved/f` read a missing source. The second cause is in undo: a file made inside the moved folder was removed at `moved/new`, but undo had already moved the folder back, so the path was gone and `sub/new` stayed. Both fail the same way on `main`, with a 37,800-byte `sub/f`.

**Fix:** `overlay.movedOrigin` maps a path inside a folder the line moved to where its data is on disk now, and `lstat` and `isDir` answer from there unless the line removed it, so a write or move of `moved/f` is the write or move of `sub/f`, captured as content. `undo.Apply` removes a path made inside a moved folder under the folder's old name when it is gone at its own, unless that path is a file the line moved or a capture restored.

**Not changed:** a folder moved, with something inside it moved again, is still handled by `destroyMoved`'s demotion of the earlier move.

**Effect:** the loop test `prototype/cmd/synapse/moved_then_written_test.go` runs the folder lines through the loop with the analysis strict, undoes each and compares every file's content; all eleven folder lines failed before the fix. Unit tests in `prototype/internal/effects/movedwritten_test.go` check the plan. Round 7: see the report on #430.
