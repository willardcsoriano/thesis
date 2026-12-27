# Defect 28: `git reset --hard`, `checkout`, `restore`, `switch` and `stash` previewed before the line changed the index

## Overview

Defect 28 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `git reset --hard`, `checkout`, `restore`, `switch` and `stash` previewed before the line changed the index. It was recorded on 2026-12-25. It is tracked as issue #318. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git add important; git reset -q --hard`, `git add -A && git reset -q --hard`, `git add -f ignored.log; git reset -q --hard`, `git add important; git checkout -q -f HEAD`, and the same with `restore`, `stash`, `git update-index`, `sh -c`, `xargs`, `GIT_INDEX_FILE`, or `rm .git/index` as the earlier part.

**Cost:** the analysis listed what these commands put back by asking git, before the line ran, which tracked files differ from HEAD. A file the line added to the index first was not on that list, so `reset --hard` deleted it unsaved and unwarned. Confirm and then undo lost it, with the analysis strict.

**Fix:** the line rule of defect 27 now covers these commands. They are confident only when the line holds nothing but `cd`, read-only commands and one such git command that changes files, joined by `;` or `&&`, outside any loop, substitution, pipe or background job. A first fix that tracked what earlier parts change was dropped, as for defect 27: it missed a command in a loop condition, in `<(...)` and under `coproc`, and it carried the same tracking code into more places. The owner chose the rule over the tracking on 2026-12-25.

**Effect:** more lines are warned about, including harmless ones such as `git add -A; git stash`, `rm x; git reset --hard` and `git reset --hard | cat`, which is accepted. Test: `prototype/cmd/synapse/gitreset_after_test.go`, which runs each line through the loop with the analysis strict and checks the folder after undo. Round 7: see the report on #318. Found while testing it and raised apart (#328): a whole-tree `git checkout -f` or `git stash` run from a subfolder lists only that subfolder's changes.
