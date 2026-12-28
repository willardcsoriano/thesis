# Defect #399: `..` after a symlink cleaned as text

## Overview

Defect #399 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `..` after a symlink cleaned as text. It was recorded on 2026-12-26. It is tracked as issue #399, and it was numbered defect 52 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** with `lk2` a symlink to `sub/deep`, `cp -r dir_a lk2/../out`, `echo x > lk2/../r.txt`, `rm lk2/../z.txt`, `mv`, `mkdir`, `touch`, `chmod` and `ln -s` with a `lk2/..` path, and the same after `cd lk2` with `../z.txt`.

**Cost:** the analysis cleaned a path as text (`absIn` used `filepath.Clean`), so `lk2/../out` became the folder holding the link. The shell hands `..` to the kernel, which goes to the folder above where the link leads, `sub`. Every effect was listed in the wrong folder: the copy, the redirect or the mkdir created `sub/out` and undo reported it as extra and left it; a `rm` or `mv` removed `sub/z.txt` with nothing saved, and a write or `chmod` changed it with nothing captured. Found by the independent review of #293's fix; it predates that change.

**Reproduced in the sandbox (2026-12-26):** 19 of 28 lines in `TestDotDotAfterASymlinkAsksOrRestores` left the tree different after undo (`extra sub/out`, `missing sub/z.txt`, `content sub/z.txt`, `mode sub/z.txt`). The other nine already restored: `..` after a real folder, `cd -P`, and lines such as `cd lk2 && cp ../z.txt out_z` where only the file read is misplaced and what is written lands where it was listed.

**Fix:** the analysis does not model where such a path leads. A line that changes something and names a path through `..` where the part before it is a symlink, goes through one, or is a link the line made, removed or moved away, asks and says undo will not bring things back (`checkDotDot` and `climbsElsewhere` in `analyze.go`), under the owner's decision on rare shapes (#552). That covers every operand and redirect, `cd -P` (every statement after `set -P` asks already), the operands of `git`, and the names `tar` is given. A plain `cd` keeps the shell's logical path, because bash cleans `cd a/../b` as text. A `..` that leads where the text says does not ask: after a real folder, or after a link whose target is beside it.

An earlier form of the fix walked such a path the way the kernel does. Review found shapes it still got wrong, so it was taken out.

**Tests:** `internal/effects/dotdot_test.go` (which lines ask and which do not) and `cmd/recoverycheck/dotdot_test.go` (sandbox lines, each asking or restored exactly by V3, and `git` lines in a repository).

**Not covered:** a symlink that a command the analysis does not follow creates, then `..` after it.
