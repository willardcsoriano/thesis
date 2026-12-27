# Defect #461: a folder change the pre-run save does not follow loses the file removed after it

## Overview

Defect #461 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a folder change the pre-run save does not follow loses the file removed after it. It was recorded on 2026-12-26. It is tracked as issue #461, and it was numbered defect 63 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** with files `a` and `sub/a`, these lines removed `sub/a` and undo could not restore it, with no warning first: `command -p cd sub; rm a`, `command -- cd sub; rm a`, `builtin -- cd sub; rm a`, `eval cd sub; rm a`, `d=cd; $d sub; rm a`, `for i in 1 2; do rm a; cd sub; done`, `case x in x) cd sub;; y) cd ..;; esac; rm a`, `if true; then cd sub; else cd ..; fi; rm a`. `cd -- sub; rm a` and `cd -P sub; rm a` were warned about but not restored.

**Cost:** the plan for the pre-run save followed a `cd` only when the command was a plain `cd` with one plain argument. Any other way of changing folder fell through as "folder unchanged" and never set `unsure`, so `rm a` was recorded in the starting folder and the line was called covered. A `cd` inside an `if`, `for`, `while` or `case` was walked with a copy of the folder, so it never reached what ran after it, or the next turn of the loop.

**Fix:** `planClean` (`cleanplan.go`) follows what it can prove and gives up the folder (`lose`), so a later removal is marked astray and the person is told before being asked, for the rest. Main already followed a folder change inside a compound in the order written, and a `pushd` with one folder (#361, landed through #452); this fix is built on that and adds the cases below.

- **Followed:** `cd` with `-L`, `-P` or `--`; `command` and `builtin` with `-p` or `--` before a plain word (so `command -p cd sub` and `command rm sub/a`; a call inside backquotes stays marked as one, so no preview is built for it); a `cd` run in the background, in its own shell; `pushd sub`, as main does.
- **Gives up the folder:** `eval`, `source`, `.`, `popd`, `pushd` with other than one folder, `command -v` and other forms with options, a command name read at run time (`$d sub`), a function defined on the same line, `CDPATH=x cd`, and any loop (`for`, `while`, `until`) that may change folder, which is decided before its body is read, since the next turn runs what comes before the `cd` in the folder the `cd` reached (`loopShifts`). After an `if` or `case` that may change folder the folder is also given up (`shifts`). A `cd` that follows `||`, or `&&` after something that may fail, and a `cd` whose redirect may fail, also give it up, since the shell may not have moved.

**Why a `cd` that may not run asks:** main said `true || cd sub; rm a` and `false && cd sub; rm a` were covered. Those two do come back, because `classifier.TrashTargets` also reads the first `rm` of a line against the starting folder. That reading stops at the first `rm` and does not follow `cd`, so `true || cd sub; rm u; rm a` and `cd sub; false && cd ..; rm a` lost a file with no warning. The plan names one folder, so it gives the folder up rather than guess which. The cost is a warning on the two one-`rm` lines that was not needed. Saving in both folders, which would cover them, was not built: the plan would have to carry a set of folders through every later `cd`.

**Effect:** more lines ask: any of the above followed by a removal. A compound statement with no folder change in it is unaffected. Tests: `prototype/internal/precapture/followedfolder_test.go` (`TestFolderChangesAreFollowedOrReported`; the followed lines run a real round trip of save, run and undo and must leave nothing unrestored; the others must ask first). On 2026-12-27, on the merged head, 21 of its 29 subtests fail with main's `cleanplan.go` put back, as do the five rows for a `cd` that may not run in `TestOverwriteThenRemoveIsUndoneOrSaidNotToBe` (`cmd/synapse/overwrite_remove_test.go`). With the loop rule switched off, `for i in 1 2; do rm a; cd sub; done` and `while rm a; do cd sub; done` fail: main alone said these were covered while the second turn removed `sub/a` unsaved. The test line `pushd sub; rm a` changed from "asks" to "followed", because main now follows a pushd of one folder and the round trip restores the file. The round-7 rerun was skipped: the change is in `precapture`, and the analysis in `effects` is untouched.
