# Defect #399: `..` after a symlink cleaned as text

## Overview

Defect #399 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `..` after a symlink cleaned as text. It was recorded on 2026-12-26. It is tracked as issue #399, and it was numbered defect 52 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** with `lk2` a symlink to `sub/deep`, `cp -r dir_a lk2/../out`, `echo x > lk2/../r.txt`, `rm lk2/../z.txt`, `mv`, `mkdir`, `touch`, `chmod` and `ln -s` with a `lk2/..` path, and the same after `cd lk2` with `../z.txt`.

**Cost:** the analysis cleaned a path as text (`absIn` used `filepath.Clean`), so `lk2/../out` became the folder holding the link. The shell hands `..` to the kernel, which goes to the folder above where the link leads, `sub`. Every effect was listed in the wrong folder: the copy, the redirect or the mkdir created `sub/out` and undo reported it as extra and left it; a `rm` or `mv` removed `sub/z.txt` with nothing saved, and a write or `chmod` changed it with nothing captured. Found by the independent review of #293's fix; it predates that change.

**Reproduced in the sandbox (2026-12-26):** 19 of 28 lines in `TestDotDotAfterASymlinkAsksOrRestores` left the tree different after undo (`extra sub/out`, `missing sub/z.txt`, `content sub/z.txt`, `mode sub/z.txt`). The other nine already restored: `..` after a real folder, `cd -P`, and lines such as `cd lk2 && cp ../z.txt out_z` where only the file read is misplaced and what is written lands where it was listed.

**Fix:** `absIn`, which resolves every operand and redirect, now walks a path containing `..` the way the kernel does (`physicalClean` in `analyze.go`): each `..` applies to the part before it with its symlinks resolved (`resolvedPath`). A part that does not exist cannot be resolved, so there the text is cleaned as written, which is also where the command fails. A path without `..` is cleaned as before. `cd` keeps the shell's logical path (`absLogical`), because bash cleans `cd a/../b` as text; `cd -P` was already physical.

**Tests:** `internal/effects/dotdot_test.go` (the path table and `cd lk2 && touch ../t.txt`) and `cmd/recoverycheck/dotdot_test.go` (the 28 lines, each asking or restored exactly by V3). Both fail without the fix.

**Not covered:** a symlink the same line creates, then `..` after it (`ln -s sub lk && cp a lk/../b`). The link does not exist when the line is analysed, so the part before `..` cannot be resolved and the text is cleaned. #257 (created symlinks) is the place for it.
