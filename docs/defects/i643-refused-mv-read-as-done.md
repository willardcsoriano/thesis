# Defect #643: a mv that is refused for its paths was read as done

## Overview

On `mv e x/y; mkdir x; mv a x/y; mv b x/y`, with no folder `x`, the first `mv` fails because its destination's parent is missing. `synapse` read it as done, so `x/y` was taken to be a folder and the later moves were read as going into it. The line ran with no question, `a` was renamed to `x/y` and `b` was renamed over it, and undo lost both. A folder moved onto a file (`mv e b; mv a b; mv e/f b`) was read the same way and lost `a`. A `mv`, `cp` or `ln` whose paths let the tool refuse it now asks and says that undo will not bring things back.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `mv <paths the tool refuses>; <moves judged against what it was to make>`.

**Cost:** files overwritten or left moved, and not restored by undo. The first line ran with no question at all.

**Fix:** the rule for the whole class is described in [defect #641](i641-refused-option-read-as-done.md). For the paths of `mv`, `cp` and `ln` it asks when: a name on the way to the source or the destination is missing or is not a folder; several sources are given and the last name is not a folder; a folder would replace a file, or a file a folder; a folder would go into itself or onto a folder that is not empty; a name that ends in a slash is not a folder; `.` or `..` is moved; a hard link is made to a folder or to a file that is missing; the source is a name an earlier part of the line moved away or removed, as in `mv e new; mv e new2; mv a new2; mv b new2`; a link without `-f` is made onto a name that is there only where an earlier part of the line ran, as in `until test -e z && cp s z; do ln -s k2 z; done`, the last line of #587 that still lost a file; or the folder that would lose or gain a name cannot be written to. One existing analyzer case changed with it: `false && touch new; mv e new` was listed as needing no question, and now asks, because where the `touch` does run the `mv` is refused and the moves after it overwrite a file.

**Not covered:** a source that is missing is not asked about for `mv` and `cp`: the tool skips it and the rules record nothing for it. `cp` of a folder without `-r` is the same. A move that fails only while it runs, such as one across file systems that stops part way, is not foreseen.

**Tests:** the #643 and #587 rows of `TestRefusedCommandIsNotReadAsDone`, in the strict and capture modes, and `TestMoveOntoFolderMadeOnlyOnAConditionAsks`.

```
cd prototype && go test ./cmd/synapse -run TestRefusedCommandIsNotReadAsDone && go test ./internal/effects -run TestMoveOntoFolderMadeOnlyOnAConditionAsks
```

Last passed 2026-12-29.

**Landed:** 2026-12-29, `c6becc6a`.
