# Defect 35: an abbreviated long option bypassed the `git reset`, `checkout`, `restore`, `switch` and `stash` rules

## Overview

Defect 35 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): an abbreviated long option bypassed the `git reset`, `checkout`, `restore`, `switch` and `stash` rules. It was recorded on 2026-12-25. It is tracked as issue #390. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git reset -q --har`, `git reset --ha`, `git checkout --forc`, `git checkout --for`, `git stash --incl`, `git stash --inc`, and the same for `switch --discard`, `restore --worktre` and `stash push --include-un`.

**Cost:** git takes any unique prefix of a long option, but the rules matched option names exactly. A line with `--har` was not read as `--hard`, so it got no question and no undo, and it lost local changes. Found by the review of #332; the loss is the same on main before it.

**Fix:** `prototype/internal/effects/gitopts.go` holds the long options of those five commands. Before the rules match names, each `--name` is written in full the way git resolves it: an exact name wins, otherwise a prefix that fits one option. A name that fits none or several is asked about, since git would reject it or the table may be missing it, and a question costs less than a lost file. For `stash` the reading stops only at a stash subcommand other than `push` and `save` (`list`, `show`, `pop`, `apply`, `drop`, `clear`, `branch`, `create`, `store`) and steps over the value of `-m` or `--message`, so `git stash push -m msg --incl` and `git stash save msg --incl` are expanded (found by the review). `git clean` already asked on options it does not know and is not changed.

**Effect:** an option that git accepts is judged as the full one; an unknown option on these commands asks. The tables come from git's completion helper, its usage text and manual pages, so an option missing from them only costs a question. Tests: `prototype/internal/effects/gitopts_test.go` (every prefix of six options in nine lines is judged as the full form or asked about), and `prototype/cmd/synapse/gitabbrev_test.go`, which runs each line through the loop with the analysis strict and checks the folder after undo; with the expansion taken out, ten rows fail. Not covered, raised apart: `git stash -m list --include-untracked` is read as `stash list` and loses the untracked files on `main` (#419); the same weakness in the rules for the other git subcommands (`push --forc`, `branch --forc`, `tag --delet`, `fetch --prun`, and the like) and in the classifier's `--hard` pattern (#407). Round 7: see the report on #390.
