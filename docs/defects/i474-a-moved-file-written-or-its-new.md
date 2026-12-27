# Defect #474: a moved file written, or its new folder removed, through another spelling of the new name

## Overview

Defect #474 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a moved file written, or its new folder removed, through another spelling of the new name. It was recorded on 2026-12-26. It is tracked as issue #474, and it was numbered defect 73 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** with `d2` a link to `dir_a` and `ld` a link to `s`: `mv d2/item.txt d2/x && echo n > d2/sub/../x`, `mv dir_a/item.txt dir_a/x && echo n > d2/x`, the same with `>>` and `rm`, `cd lk2 && mv d.txt ../deep/e.txt && echo n > e.txt` (`lk2` a link to `sub/deep`), and the removal case `mkdir s/n && mv a.txt ld/n/ && rm -rf s/n`.

**Cost:** the fix of defect 47 matched a write to the moved file's new name by the path as written. Another spelling of the same name was not the same string, so the write was a create of a path the analysis did not know, the source stayed a plain removal kept as a hardlink in the trash, and the write went through the inode the hardlink shares. Undo restored the source empty or holding what was written, or, when the line removed the new folder, left it gone for good with the line classed recoverable and nothing captured. Found in the reviews of #403 and #439.

**Fix:** the overlay's bookkeeping (`created`, `removed`, `recreated`, `movedFrom`, `shares`) is keyed by one canonical spelling, `canonSpelling` in `analyze.go`: the links above the last element are resolved and `..` is applied as text (a `..` that would lead elsewhere asks, #399), and the last element is kept as written, since a link there is the name itself. The comparisons in `destroyMoved`, `demoteMove` and `racingMoves` use it too. The effects themselves keep the path as written, so the plan's display, the escape policies and the other analyses are unchanged.

**Tests:** `cmd/synapse/movedspelling_test.go` runs 13 lines through the loop under `strict` and `capture` and compares every file after undo (26 runs; all 26 failed on the base), and `internal/effects/movedspelling_test.go` checks the plan, the controls that stay plain moves and `canonSpelling`.

**Not covered:** a link the same line creates (#257), and a created-then-removed path through another spelling is matched only when the link already exists on disk.

**Below a removed link (found in review):** `canonSpelling` resolves a path against the disk, so after `rm ld` or `mv ld keep`, with the line using the name `ld` again, `ld/a.txt` was still keyed as a file in the link's old target. Five shapes lost a file, or left one changed, with an undo offered: a write or move under the new folder (`rm ld && mkdir ld && ln src.txt ld/a.txt && mv ld/a.txt real/a.txt`, and three like it) and `..` after the removed link (`rm up && mkdir up && echo z > up/../notes.txt`). The analysis does not model these: a path below a link that an earlier part of the line removes or moves away, or `..` after one, asks and says undo will not bring things back (`underGoneLink` in `analyze.go`). `cmd/synapse/gonelink_test.go` runs 12 lines under `strict` and `capture`; 10 of its 24 runs fail without the check.

**Through a link to a changed name (found in review):** matching by the resolved spelling reads the disk as it is before the line. With `ld` a link to `real`, `mv real k && ln -s other real && echo n > ld/a.txt` writes `other/a.txt`, but `ld/a.txt` resolved to the moved `real/a.txt`, so it was taken for a new file and the line ran unasked. A path that follows a link on disk and then passes a name the line removed, moved away or made into a link now asks and says undo will not bring things back (`staleWalk` in `analyze.go`). `internal/effects/movedspelling_test.go` covers the shapes and the neighbours that do not ask; `cmd/synapse/movedspelling_test.go` checks the warning under `strict` and `capture`.

**Cost of asking here:** two of these lines were put back exactly before, and now ask and restore only the content if confirmed: `mv real k && ln -s k real && echo n > ld/a.txt` and `mv real k && mkdir real && echo n > ld/a.txt`. The bytes survive at `k/a.txt`, but the names are not moved back (#553).
