# Defect #542: a cd in a subshell, pipe or untaken branch moved where the pre-run save looked

## Overview

Defect #542 in the pre-run save (`prototype/internal/precapture`): inside `if`, `for`, `while` or `case`, a `cd` that bash does not keep (in a subshell, a pipeline stage or a branch not taken) still moved the folder the save copied from. The file `rm` removed was never saved, so with the analysis off undo did not bring it back. It was found on 2026-12-27 and is tracked as issue #542. The plan now walks a compound line as bash runs it, and saves from every folder the line reaches when it cannot tell which one `rm` is in. The list of all defects is the files in this folder.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `if true; then cd sub; (cd ..); rm a; fi`, and the same with `if false; then cd ..; fi`, `true | cd ..`, a substitution or a background job in place of the subshell; `for i in 1 2; do rm a; cd sub; done`; `f() { rm a; }; if true; then cd sub; f; fi`; and `case x in x) cd sub;& y) rm a;; esac`.

**Cost:** `sub/a` was removed with no warning and undo did not restore it. All but the `;&` line needed the analysis off; the `;&` line also lost the file with it on, in strict and capture.

**Cause:** the plan walked everything inside a compound command as a flat list of calls, so each `cd` applied to the calls written after it wherever it sat. The analysis joined the items of a `case` as alternatives and did not see that `;&` runs the next item after this one.

**Fix:** in the plan, each part of a compound command starts from a copy of the folder bash gives it. Where a folder change may or may not have happened, what `rm` names is saved, and `git clean` is previewed, from every folder the line was followed into, and the line is not counted as covered. A copy of a file the line leaves alone is put back as it was; a file the line has since moved into a folder saved this way ends up only in the trash copy of that folder (#553). A pipe whose last stage changes folder, on a line that mentions `lastpipe`, is treated the same way. In the analysis, a `case` item also starts from where an earlier item without `;;` left off.

**Effect:** `prototype/cmd/synapse/cdkept_test.go` runs 23 lines through the loop with the analysis strict, in capture mode and off; 15 of the 69 runs failed before the fix. Each now restores every file or asks with the warning that undo will not restore it. Round 7: see the report on #542.

### A file removed through a link the line also removes

**Command shape:** `rm ln/f; rm ln`, where `ln` links to a folder, and `rm ln/f; cd sub; rm -f ln; cd -`.

**Cost:** the folder's `f` was removed and undo did not restore it, with the analysis off. The first line did this before #542; the second only with the first version of its fix, which saves `ln` from the starting folder.

**Cause:** the save listed `ln` and `ln/f`, and dropped `ln/f` as covered by a listed path. Saving a link saves nothing under it.

**Fix:** each path is saved under the real name of its folder, so the link and the file are saved apart. `prototype/cmd/synapse/cdlink_test.go` runs these lines in the three modes.

**Second finding (review of that fix):** a link inside a listed folder had the same effect: in `rm dd/ln2/f; cd sub; rm -r dd; cd -`, where `dd/ln2` links to a folder, saving `dd` saved the link and nothing behind it, and `dd/ln2/f` was dropped as covered. With the analysis on, `rm dd/ln2/f; rm -r dd` lost the file the same way, with no warning, through the analysis's own save plan. Both save steps now judge what a folder covers by where the file really is.
