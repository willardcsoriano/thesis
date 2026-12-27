# Defect 38: `git reset --hard`, `checkout`, `restore`, `switch` and `stash` with no repository yet, or one named by an option

## Overview

Defect 38 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `git reset --hard`, `checkout`, `restore`, `switch` and `stash` with no repository yet, or one named by an option. It was recorded on 2026-12-25. It is tracked as issue #393. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `cp -a ../src/.git .git && git reset --hard`, and the same with `checkout -f`, `restore .`, `switch -f --detach`, `stash`; `git --git-dir=../src/.git --work-tree=. reset --hard` (and `--git-dir ../src/.git` with a space, `-c core.worktree=.`, `GIT_DIR=… GIT_WORK_TREE=… git reset --hard`, `export GIT_DIR=…`, `env GIT_DIR=…`, and a `GIT_DIR` already in the environment).

**Cost:** the analysis looks for a repository around the folder when the line is analysed, and returned at once when it found none, before the line check of defects 27 and 28 ran. A line that makes the repository first (copies a `.git` in, runs `git init` and `git fetch`) was therefore listed as touching nothing, and the reset or checkout overwrote local edits unsaved. A `--git-dir` or `--work-tree` was skipped as an unknown global option (or, written with a space, read as the subcommand), so the repository found around the folder was not the one git used. Nothing was captured and nothing warned that undo could not put the files back.

**Fix:** `git reset --hard`, an overwriting `checkout`, `restore` or `switch`, `stash` and `git clean` now ask when the line is not one that can change nothing but the git command (the same line rule), even with no repository found, and ask whenever `--git-dir`, `--work-tree`, `-c core.worktree` or `GIT_DIR`/`GIT_WORK_TREE` in the process environment name the repository (`gitrepo.go`). `gitSplit` takes the value after `--git-dir` and `--work-tree`, so it is not read as the subcommand. The issue said `git init; git fetch; git reset --hard FETCH_HEAD` already asked; it does, because of the fetch, and the loop test passes that row on the base too. Two of the 18 lines that need a warning already passed on the base (that one and `git switch -f --detach`, which was not traced); 16 failed in each mode.

**Not covered:** `git -C OTHER reset --hard` keeps the wrong HEAD for the undo (#401, with #329).

**Effect:** more lines are warned about: any `reset --hard`, forced checkout or stash that follows a command that may make a repository, and every one given a `--git-dir`. Tests: `prototype/cmd/synapse/gitnorepo_test.go` (the loop, strict and capture, 22 lines, 32 failing on the base), `prototype/internal/effects/gitrepo_test.go`. Round 7: see the report on #393.
