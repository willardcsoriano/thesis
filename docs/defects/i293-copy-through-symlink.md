# Defect #293: copies through a symlink, and rsync filling a removed destination

## Overview

Defect #293 in the recoverability analysis (`prototype/internal/effects`): copies through a symlink, and `rsync` filling a destination the line removed, were listed against the wrong directory. It was recorded on 2026-12-25 and is tracked as issue #293; it was numbered defect 31 while the log was one file. A second part, found by review of the fix, concerns how `cp` and `mv` backup options were read. The entries below say which command shapes trigger each one, what it would cost a user, how it was fixed and how that was tested.

## Table of Contents

- [Overview](#overview)
- [Details](#details)
  - [Copies through a symlink](#copies-through-a-symlink)
  - [Backup options read by hand](#backup-options-read-by-hand)

## Details

### Copies through a symlink

**Command shape:** with `lnk` a link to a directory, `cp -r lnk/. dir_c`, `cp -a lnk/. dir_c`, `cp -rL lnk/. dir_c`, `cp -r lnk/ out`, `rsync -a dir_a/ lnk/` and `cp -a dir_a/. lnk`; and `rm -r dir_c && rsync -a dir_a/ dir_c/` or `mv dir_c x && rsync -a dir_a/ dir_c/`.

**Cost:** the analysis looked at the link instead of the directory it leads to. A copy from `lnk/.` overwrote a file in `dir_c` that was reported as untouched, so undo lost its content; copies into `out` left files behind; and an `rsync` into a link gave the directory behind it a new mode and an extra file that undo did not remove. After a removal of the destination, `rsync` listed what it would write against the disk, which still held the removed tree, so what it wrote was missed.

**Fix:** `cp` follows a source link when the operand ends in `/` or `/.`, or under `-H` or `-L`, and the analysis lists the directory it leads to, keeping destination names relative to the operand. A destination that is a link to a directory is followed the same way. A link that leads nowhere or in a loop, or that an earlier part of the line made, removed or moved, asks, as does a trailing slash on a link to a file, a copy into itself seen through a link, and `-L` meeting a link inside the tree that leads to a folder or to nothing. A link operand given `-H` or `-L` together with `-P` or `-a` asks, since which wins depends on their order. A link the line itself made with `ln`, or moved or copied as a link, is not on disk, so a `cp` that would follow it or write through it asks. `ln -n` and `ln -T` are read as GNU reads them: a link to a folder is replaced, not linked into, unless it is written `lnk/` or `lnk/.`, which name the folder behind it. `rsync` follows a destination link the same way and asks when an earlier part removed or moved anything at, under or above its destination.

**Effect:** more lines ask, including harmless "clean then sync" lines such as `rm -r build && rsync -a src/ build/`, which is accepted. A copy or `rsync` into a link to a directory records the files under the real directory, so a later call that is not read-only and names them by the link (`cd lnk`, `lnk/x`, `--target-directory=lnk`) asks, even when it only reads them.

**Evidence:** `prototype/internal/effects/linkcopy_test.go` and `prototype/cmd/recoverycheck/linkcopy_test.go`, which runs each line in the sandbox and compares the folder after undo.

### Backup options read by hand

**Command shape:** `cp -b --suffix --par a out`, `cp -b -S --parents a out`, `cp -S .bak a out` and `cp -S.bak a out`, where `out` already holds the file the backup is written to; and the same with `mv`.

**Cost:** that file was overwritten with nothing captured. The function that predicts the backup's name had its own reader of the raw words: it did not know `--suffix` with its value as a separate word or `-S` with the value attached, and it did not know that `-S` turns backups on without `-b` (GNU coreutils 9.7). A suffix of `--parents` was also taken for the `--parents` option.

**Fix:** the backup name and `--parents` are now read from the options the shared parser produces, so a word that is an option's value is never read as an option.

**Evidence:** `TestBackupSuffixThatLooksLikeAnOption` in `prototype/cmd/recoverycheck/linkcopy_test.go`.

**Second finding (review of that fix):** `cp -b -S .one --suffix=.two a out`, `cp --backup=simple --backup a out`, `cp -b -S '' a out` and `cp -b --suffix=x/y a out`, and the same with `mv`. The shared parser keeps options by name, which lost the order of two spellings of one option, and a later bare `--backup` blanked the value given before it. The predicted backup name was then wrong, and the file really written over was lost unasked with capture on, or not restored after asking. `cp` and `mv` also use `~` for a suffix that is empty or holds a slash, which the prediction did not. The parser now keeps the values in line order, the last one counts, and an unusable suffix means `~`. `TestTheLastBackupOptionWins` in `prototype/cmd/recoverycheck` runs the lines in the sandbox.

**Later (2026-12-28, #552):** every backup option on `cp`, `mv`, `ln` and `install` now asks. The predicted name is still saved first, so an approved line can be undone: `TestEveryBackupOptionAsks` and `TestBackupNameMatchesTheTools` in `prototype/internal/effects` check both.
