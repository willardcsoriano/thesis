# Defect #620: a folder made in a subshell was not moved back

## Overview

On a line such as `(cp a.txt e/keep; mkdir new); mv e new`, `synapse` asked, and after the line was approved its undo restored the overwritten file but left the folder `e` inside `new`. Every subshell was treated as something that might stop part way, so the new folder might never have been made, and no move into it was recorded. A subshell whose steps cannot end it early is now treated like the same steps written without the brackets, so the move is recorded and undone. Nothing was lost in either case.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `(<write into e>; mkdir new); mv e new`.

**Cost:** undo left `e` moved. Its files were at `new/e`, none lost.

**Fix:** a child shell counts as sure to run to its end when it has no redirect of its own, each of its steps is one of a short list of commands that cannot end a shell, only `cat`, `echo` and `printf` redirect, and no word expands a variable or does arithmetic, which can end the shell. Any other subshell is treated as before: what it makes may not exist, and a move into it asks and says so.

**Not covered:** a plain `mkdir new > nope/x; mv e new`, with no subshell, still moves `e` to `new`, and its undo stops with an error. Nothing is lost.

**Tests:** `TestMoveOntoFolderNeverMadeIsUndoneOrSaidNotToBe`, in the strict and capture modes.

```
cd prototype && go test ./cmd/synapse -run TestMoveOntoFolderNeverMade
```

Last passed 2026-12-29.
