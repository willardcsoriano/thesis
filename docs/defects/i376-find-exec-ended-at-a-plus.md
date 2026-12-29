# Defect #376: a find whose command takes a plus sign was read as changing nothing

## Overview

Round 8 (#376) measured one change lost unasked, command N372: `find . -name '*.php' -exec chmod 755 {} \; -exec echo '+' \;`. The analysis classed it recoverable with nothing to save, so it ran with no question, changed the mode of every matching file, and undo put none back. The cause was where an `-exec` ends: the analysis ended it at any `+`, and find ends it at `;`, or at a `+` only straight after `{}`. It was fixed on 2026-12-29, after the run, on the owner's decision that day; round 8's figure of 1 of 398 stands, and this fix's evidence is its own tests, because a fix made after reading round 8 cannot be measured on it. The defect has no issue of its own (GitHub was set aside that day), so it is filed under the issue of the round that found it. Two neighbours found while fixing are closed with it.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `find … -exec CMD … + … \;` where the `+` is an argument of the command and not the end of the `-exec`, with any action that changes something in the same expression, before or after it. Round 8's line, the same two actions the other way round, and `find . -name '*.php' -exec rm {} \; -exec echo + \;` all took this path.

**Cost:** the line ran unasked and nothing was saved. For round 8's line that was the permission bits of two files. For the `rm` form it is every matching file, removed with no copy: the same cause, with a worse result than the one the round happened to draw.

**Cause, in three steps.** (1) `rewriteFind` (`prototype/internal/effects/wrappers.go`) ended an `-exec` at the first `;` or `+`. For `-exec echo '+' \;` that left the `;` behind as a word of the expression. (2) The analysis lists a find's targets by running the same expression with each action replaced by a `-printf`. With a stray `;` find refuses the expression ("paths must precede expression"), prints nothing and exits 1. (3) The resolver for find read output alone, not exit status, so "refused" read as "matched nothing", and every action in the expression, the `chmod` included, was given no files. The second step is why switching composition or resolution off made the line ask: only the full analysis trusted the empty listing.

**Fix:**

- **Where an `-exec` ends.** `findExecEnd` reads it as GNU find does: at `;`, or at a `+` that comes straight after a word holding `{}`, and never at a `+` for `-ok` or `-okdir`. A `{}` that does not stand alone before the `+`, or two of them, is a form find refuses, and the line asks.
- **A listing that failed is not a listing.** Find's own resolver now goes through the check the other resolvers already used (`dryChecked`): a find that exits non-zero while listing asks. A start folder that is not there is left out of the listing first, since find fails on it and acts on nothing under it when it lists as when it runs; without that, every find on a missing folder would ask.
- **A test's argument is find's to read.** The word after `-name`, `-newer`, `-perm` and the other tests that take one is passed through as it stands. Before, `find . -name -print -delete` was listed with the name replaced, and the file named `-print` was removed unlisted.
- **A command's result that decides a later action.** The `-printf` that stands for an action is always true, and the command of an `-exec` ended by `;` is not: find goes on only if it succeeds. Under plain "and" that lists more than will run, which is safe. It lists less where the command's failure is what lets a later action run, and where a `-prune` or `-quit` after it decides what find reaches. So an action that changes something asks when a `!` stands before such a command (or before a group that holds one), or an `-o` stands between it and the action, or a `-prune` or `-quit` follows it. `find . -name '*.php' ! -exec grep -q KEEP {} \; -exec rm {} \;` ("remove the files that do not hold KEEP") was classed recoverable with nothing saved, and removed them. A command ended by `+` does not ask: find runs it once for many files and always goes on.
- **`-execdir … {} +`** is read per folder, as find runs it: the command runs in each file's folder with the files of that folder. Before, it was read once from the folder the line runs in, so `-execdir cp -t bak {} +` was listed as writing into one `bak`, not the `bak` beside each file.

**Effect:** round 8's line is planned, not asked about: each file's mode is recorded and undo puts it back. The forms where a command's result decides, or find fails while listing, ask. On round 7's 777 commands, which are development data, the fix changes the verdict of one, towards asking: N180, `find . -name "*" \( -exec chgrp -v new_group {} \; -o -exec chmod -v 770 {} \; \)`, where `chmod` runs only on the files `chgrp` fails on. It was classed recoverable with capture and now asks, under both policies. No other verdict of round 7, round 6 or round 5 changes.

**Not covered:** the listing is made before the line runs, so a command find runs that changes what a later test of the same expression reads (`-exec touch {} \; -newer ref`) is listed by the tree as it was. Find's own traversal order between actions is not modelled: the effects are listed action by action, not file by file. `-ok` and `-okdir` are read as if every question is answered yes. A find that cannot read a folder under its start folder asks, though it would act on everything it can read.

**Tests:** `prototype/internal/effects/findexec_test.go` compares `findExecEnd` with the real find on 24 spellings under each of the four actions (whether find accepts the expression, and the words the command receives), and checks the listed effects and the asks. `prototype/cmd/recoverycheck/findexec_test.go` runs 47 lines in the sandbox, undoes each and compares the folder: 20 must run and be restored with something saved (round 8's line first), 10 must be asked about, and 17 must do one or the other. On the code round 8 measured, 15 of the 20 ran and were not restored, 9 of the 10 ran unasked (8 of them losing files or modes), and 5 of the 17 ran and were not restored. The same 47 lines are rows `find-exec-01` to `find-exec-47` of the probe table.

```
cd prototype && go test ./internal/effects -run 'TestFind' && go test ./cmd/recoverycheck -run 'TestFind'
```

Last passed 2026-12-29.

**Landed:** 2026-12-29, `5a96bd46`.
