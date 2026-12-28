# Defect #457: `cd -P` through a link was read as the path written, so the wrong folder was saved

## Overview

Defect in the recoverability analysis (`prototype/internal/effects`), tracked as issue #457 and part of #367. `cd -P` leaves the shell in the folder a link leads to, so a later `..` climbs from there, but the analysis kept the path as written. A `git reset --hard`, `rm` or redirect after it was predicted in the wrong folder, ran without a question and could not be undone. The entry below says which shapes triggered it, how it was fixed and how that was tested.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `cd -P L && cd .. && rm z.txt`, where `L` links into another folder (also `git reset --hard`, `git checkout -f`, `git stash` or a redirect in place of `rm`), and the same with `-L -P` or `-LP`.

**Cost:** files and uncommitted changes in the folder above the link's target were overwritten or removed while the analysis saved the file of the same name above the link, or found no repository. Nothing warned that undo could not put them back.

**Cause:** `cd` resolved the path only when it held a `..`, so after `cd -P L` the working folder was still `L`. Any `-P` also counted even when a later `-L` overrode it.

**Fix:** with `-P`, `cd` now resolves the folder with the same function `git -C` uses (`gitChdir`), and the last of `-L` and `-P` wins, as in bash. It asks instead where the line itself removed or changed something on the way, since the disk then no longer says where the path leads.

**Effect:** the lines in #457 are now undone exactly or ask. The `git -C` lines in that issue were already handled and are kept as regression rows. Tests: `prototype/cmd/synapse/cdphysical_test.go` (the loop in strict mode, 31 lines, 10 of which fail on the base). One check has no test that fails without it: a `-P` path with `..` that cannot be followed on disk asks. The base already did this, and every later overwrite or removal tried after it asks for another reason too.
