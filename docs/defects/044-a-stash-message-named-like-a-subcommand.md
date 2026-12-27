# Defect 44: a stash message named like a subcommand read as that subcommand

## Overview

Defect 44 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a stash message named like a subcommand read as that subcommand. It was recorded on 2026-12-26. It is tracked as issue #419. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git stash -m list --include-untracked`, and the same with `show`, `-u`, `--all`, `--message list`, `--message=list` and `-um list`.

**Cost:** the stash rule took the first word that does not begin with a dash as the subcommand, so the value of `-m` was read as `list` or `show`. The line was judged read-only: no question and no capture, although git runs it as a push that removes every untracked file. With the analysis strict, confirm and then undo left the folder without `work/important` and the other untracked files. `git stash push -m list --include-untracked` was judged correctly.

**Reproduced on real git (2026-12-26):** `git stash -m list` and `git stash -m show` push with that message. `git stash -q list`, `-u list` and `-k list` stop with "subcommand wasn't specified; 'push' can't be assumed due to unexpected token", and `git stash -- list` pushes with `list` as a path. So git takes the subcommand from the first argument only, and a leading option makes the call a push.

**Fix:** one helper, `stashSub` in `adapters.go`, returns the first argument when it does not begin with a dash and nothing otherwise. The read-only test, the stash rule and the drop and clear check use it. A bare word after options, which git refuses, is judged as a push and asks.

**Effect:** `git stash -q list` and similar lines that git refuses now ask instead of reading as a listing; none of them changes a file. Tests: `prototype/internal/effects/stashsub_test.go`, and `prototype/cmd/synapse/stashmessage_test.go`, which runs each line through the loop with the analysis strict and checks the folder after a refusal or an undo. Both fail on the code before the fix.
