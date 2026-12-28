# Defect #552: rare shapes that ran unasked and could cost a file

## Overview

Families of defects in the recoverability analysis (`prototype/internal/effects`), recorded on 2026-12-28 under issue #552, each a rare line shape that could run without asking and cost a file or leave the work tree changed. Modelling each new spelling exactly had not ended, so these shapes now ask instead. One family is a name the line removed or moved away and then made again, which undo could not tell apart. Another is a command read as read-only by its words while a git variable or an `xargs` argument made it write a file or run a program. A third is git moving the work tree to a start point it then cannot track.

## Table of Contents

- [Overview](#overview)
- [Details](#details)
  - [A name removed and made again](#a-name-removed-and-made-again)
  - [Git variables and xargs options](#git-variables-and-xargs-options)
  - [Tracking a start point under refs/remotes](#tracking-a-start-point-under-refsremotes)

## Details

### A name removed and made again

Replaces the separate fixes for #416, #425 and #549. Undo tells what was at a name before the line from what the line made there by the name alone.

**Command shape:** `rmdir d && mkdir d && rmdir d` (#416), a move onto a name an earlier move left free (#425), and in capture mode `mkdir a/n && rmdir a/n a && mv b a && rm -r a` (#549).

**Cost:** undo left a file or folder missing, or put the wrong content at a name.

**Fix:** where an earlier part of the line removed or moved away a name, or a folder above it, a later part that makes or writes that name asks. A command that replaces a name itself (`ln -sfn`, `mv -T`) removes and makes it at once and does not ask. The question keeps the capture plan (`IssueUnfollowed`, `Analysis.PlanStands`), so an approved line still has its copies taken before it runs.

**What now asks that ran before:** swaps and rotations (`mv a t && mv b a && mv t b`), `rm -rf build && mkdir build`, `mv x x.bak && cp y x`, `mkdir L2 && rmdir L2 && touch L2`. Most of these were restored exactly.

**What the warning says:** an asked line carries "undo will NOT be able to bring things back", as every line the analysis does not follow does, although the copies are taken.

**Tests:** `prototype/cmd/synapse/rareshapes_test.go` runs the asked and unasked lines with the analysis strict and capture, and approves asked lines and requires undo to restore them.

### Git variables and xargs options

Replaces the separate fix for #490. git takes programs to run and files to write from environment variables, and `xargs` adds options and operands that arrive at run time.

**Command shape:** `GIT_PAGER=./f.sh git log`, `GIT_EXTERNAL_DIFF=./f.sh git diff`, `GIT_TRACE=./trace.out git status`, `echo --output=x | xargs sort`, `echo -o=x | xargs tree`, and `find . -exec env rm -f FILE \;`.

**Cost:** the line ran unasked, and the program or the output file could destroy a file the analysis never saw.

**Fix:** git asks when the line sets any `GIT_*` variable, or `PAGER`, `EDITOR`, `VISUAL`, `SSH_ASKPASS`, `HOME` or `XDG_CONFIG_HOME`, however it sets it. Which of them name a program or a file is git's to change, so none is allowed by name. A command behind `xargs` passes on its words only when it reads in every form (`roAlways`, the "short known-safe list" of the decision), and behind `env` with an assignment or an option it is analysed. `git config` is the exception: it is judged with a stand-in for the operand `xargs` adds, so `xargs git config --get` stays a read. `find -exec env` is analysed as the command it names.

**What now asks that ran before:** `GIT_DIR=other git log` and every other read with a `GIT_*` variable, and `... | xargs sort`, `xargs sed -n`, `xargs uniq` and other commands that have some writing form.

**Not covered:** the person's own environment, which is not the line's to set.

**Tests:** `TestGitVariablesAndXargsReadsAsk` in `prototype/cmd/synapse/rareshapes_test.go` runs the asked and unasked lines with the analysis strict and capture, and declines each asked line and requires the folder to be unchanged.

### Tracking a start point under refs/remotes

Answers #535, which follows #466 and #523.

**Command shape:** `git checkout -t origin/x` where `refs/remotes/origin/x` exists and no configured remote fetches it, and `git checkout -b nb origin/x` (or `git switch -c`) where two remotes fetch into `origin/`.

**Cost:** git moves the index and the work tree to the start point and only then refuses to set up tracking. The analysis had judged the line as creating a branch, so it took no account of the failure: with two remotes, `synapse undo` left the files at the start point.

**Fix:** `--track` (`-t`) asks unless the start point's full name is under `refs/heads/`, and a new branch at a ref under `refs/remotes/` asks unless the line says `--no-track`. Telling which remote refs git can track means reading the fetch refspecs with `git config`, which is not on the list of commands the resolvers may run; adding it is a decision of its own, so the remotes are not read. The question keeps the copies, as above.

**What now asks as something the analysis cannot read:** the ordinary `git checkout -t origin/x` and `git checkout -b nb origin/x` with one configured remote, which work. `git checkout origin/x` and `--no-track` lines do not.

**Not covered:** `branch.autoSetupMerge=always` or `inherit`, which track from other start points.

**Tests:** `TestTrackingARemoteRefAsks` in `prototype/cmd/synapse/rareshapes_test.go` declines each asked line with the resolver on, with no remote and with two, and `prototype/internal/effects/gittrack_test.go` covers the asked and unasked spellings.
