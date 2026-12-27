# Defect #403: a moved file written at its new name came back empty on undo

## Overview

Defect #403 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a moved file written at its new name came back empty on undo. It was recorded on 2026-12-26. It is tracked as issue #403, and it was numbered defect 47 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `mv x.cfg notes.md && echo x > notes.md`, the same with `;`, `>>`, `: >`, `truncate`, `tee`, `sed -i` or `cp` as the write, with the destination new or already there, and through a chain of moves (`mv a t && mv t b && echo x > b`).

**Cost:** a write into a moved file's new name demotes the move to a plain removal of the source, which the plan kept as a hardlink in the trash. The write goes through the inode that hardlink shares, so the source came back from undo empty, or holding what was written. The verdict was recoverable and the plan held nothing of the source's content. Found by the exhaustive check of #380: 8 of 40 instances of the `move` family in its draw (seed 20261227), for example `mv x.cfg notes.md && echo x > notes.md` with a 60,000-byte `x.cfg`; the recovery check's difference was `content SRC`.

**Fix:** when the destination of a move is written later on the line, the analysis records a write of the source as well, which the plan captures as content, since a write takes precedence over a removal ("a path both overwritten and removed needs the bytes"). It follows a chain of moves: a new map in the overlay, `shares`, remembers that the new name holds the inode of the removed source. Only a regular file gets the capture. A directory source does not: a file written inside a moved folder is a different defect, which fails the same way on the base and is raised apart (#430). The capture copies the file's bytes, so a large source costs its size where a plain move cost nothing, and only on a line that writes the destination.

**Not changed:** a move whose destination is never written is still undone by moving back (nothing is copied); a chain of moves with no write is already captured by hardlink, which is safe because nothing changes the inode.

**Effect:** the loop test `prototype/cmd/synapse/moved_then_written_test.go` runs eleven lines through the loop with the analysis strict, undoes each and compares every file's content; ten of the eleven failed before the fix. Unit tests in `prototype/internal/effects/movedwritten_test.go` check the plan. Round 7: see the report on #403.

### Review fix (2026-12-27, PR #431)

The first fix missed three shapes, each of which still lost the source's bytes.

1. The write ran in a nested shell (`bash -c`, `sh -c`, `env sh -c`, `eval`). That analysis has its own effect list, so the demotion could not reach the outer move. It is now kept as a pending demotion in the overlay and settled when the nested effects are merged.
2. The file was moved into a folder that was then moved, and was written under the new folder name. The share is re-keyed under that name.
3. A removal of the moved name that may not run (`&& false && rm`, `|| rm`, inside an `if` or loop, `rm -i`) ended the share at once. It now ends it only if the line is certain to reach the removal, and a create onto a still-shared name writes through the same inode, so it captures the bytes.

Joined with #496 (2026-12-27), which lets a write demote a whole chain of moves: a write in a nested shell demotes the chain through the same pending list, and a share follows a later move of the file or of a folder above it.

**Evidence:** `prototype/internal/effects/movedwritten_test.go` and the added rows of the loop test fail without this fix. The undo of a move into a folder that is then moved can still leave a stray copy or folder behind, with or without a write (checked 2026-12-27 by running the three folder rows as exact comparisons: two fail). That is no loss and is on the rolling list #553 (first filed as #534), so those rows check only that the bytes come back.
