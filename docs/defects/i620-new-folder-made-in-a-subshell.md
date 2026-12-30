# Defect #620: a folder made in a subshell was not moved back

## Overview

On a line such as `(cp a.txt e/keep; mkdir new); mv e new`, `synapse` asked, and after the line was approved its undo restored the overwritten file but left the folder `e` inside `new`. Every subshell was treated as something that might stop part way, so the new folder might never have been made, and no move into it was recorded. A subshell whose steps cannot end it early is now treated like the same steps written without the brackets, so the move is recorded and undone. Nothing was lost in either case.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `(<write into e>; mkdir new); mv e new`.

**Cost:** undo left `e` moved. Its files were at `new/e`, none lost.

**Fix:** a child shell counts as sure to run to its end only when the whole line is calls of `cp`, `ln`, `mkdir`, `mv`, `rm`, `rmdir`, `touch`, `true` and `false`, with every word taken as written and no redirect anywhere, and the brackets themselves hold only `mkdir` and `cp`, with no option (nor a word that could expand to one) and every path written in its clean form. On any other line a subshell is treated as before: what it makes may not exist, and a move into it asks and says so. A check of the subshell alone was not enough: a child shell can also end early because of an option, a limit or a closed output set elsewhere on the line, or because a printing builtin is killed while writing. Nor is every command safe inside the brackets: a `cp` or `mv` that refuses an option, or an `mv` that fails, makes no folder but was taken as done, and the later moves then overwrote a file without asking. So can a `mkdir` that bash refuses as a whole, for an option given a value or for a path such as `x/../new` or `new/.` that reads as `new` once cleaned. A `cp` with no option cannot make a folder.

**Not covered:** a line that does anything else beside the subshell, such as printing with `echo`, redirecting or joining steps with `&&`, still asks, and its undo still leaves `e` inside `new`. So does a subshell holding any other command, or `mkdir -p`. A plain `mkdir new > nope/x; mv e new`, with no subshell, still moves `e` to `new`, and its undo stops with an error. Nothing is lost. *Since [defect #618](i618-mkdir-not-run-read-as-made.md) that line asks, because its redirect names a folder that is not there (checked with `effexplain` on 2026-12-29).* Without brackets, a `cp` or `mv` that refuses an option and a `mkdir` that is refused were still taken as done when this was fixed; [defect #641](i641-refused-option-read-as-done.md) and [defect #642](i642-refused-mkdir-read-as-made.md) fixed them.

**Tests:** `TestMoveOntoFolderNeverMadeIsUndoneOrSaidNotToBe`, in the strict and capture modes.

```
cd prototype && go test ./cmd/synapse -run TestMoveOntoFolderNeverMade
```

Last passed 2026-12-29.

**Landed:** 2026-12-29, `36bb906a`, `75211495`, `6f785adb`, `4bf2a01c`.
