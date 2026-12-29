# Defect #642: a mkdir that is refused was read as having made its folder

## Overview

On a line such as `mkdir x/../new; mv a new; mv b new`, with no folder `x`, `mkdir` fails and makes nothing. `synapse` cleaned the path to `new` and read the folder as made, so the two moves were read as going into it and the line ran with no question. In fact `a` was renamed to `new` and `b` was renamed over it, and undo did not bring `a` back. The same happened when `mkdir` refused an option, as in `mkdir --parents=x new`. A `mkdir` whose path the system cannot walk as it is written, or whose options the tool refuses, now asks and says that undo will not bring things back.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `mkdir <an option or a path that is refused>; mv a new; mv b new`.

**Cost:** a file overwritten with no question, and not restored by undo.

**Fix:** the rule for the whole class is described in [defect #641](i641-refused-option-read-as-done.md). For `mkdir` it adds a walk of the path as written, one name at a time: every name before the last must be a folder that is there, or one that `-p` makes. So `x/../new` is refused where `x` is missing or is a file, and `new/.` is refused because `new` is not there yet. Without `-p` the last name's parent must exist. A name longer than 255 bytes is refused, and so is a parent folder the user cannot write to.

**Not covered:** `mkdir -p x/../new` with `x` missing makes `x` and then `new`, and is read that way. A `mkdir` that fails for a reason the line itself sets up while it runs, such as a redirect that cannot be opened, is #618 (fixed the same day, [defect #618](i618-mkdir-not-run-read-as-made.md)).

**Tests:** the `mkdir` rows of `TestRefusedCommandIsNotReadAsDone`, in the strict and capture modes, which hold every line of the issue.

```
cd prototype && go test ./cmd/synapse -run TestRefusedCommandIsNotReadAsDone
```

Last passed 2026-12-29.

**Landed:** 2026-12-29, `c6becc6a`.
