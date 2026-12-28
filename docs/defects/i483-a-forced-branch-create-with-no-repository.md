# Defect #483: a forced branch create with no repository yet, or one named elsewhere

## Overview

Defect #483 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a forced branch create with no repository yet, or one named elsewhere. It was recorded on 2026-12-26. It is tracked as issue #483, and it was numbered defect 81 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `cp -a src/.git .git && git checkout -f -b nb other` (also `mv`, `;`, `-B`, `switch -f -c`, `-C`), `git --git-dir src/.git --work-tree . switch -f -c nb other`, `GIT_DIR=src/.git GIT_WORK_TREE=. git checkout -f -b nb other` (also after `export` and with `env`), run in a folder with untracked files the branch's commit also holds.

**Cost:** a forced creation writes the starting point over the working tree, over files git does not track. The block that handles it (#451) returned at once when no repository was found around the folder, and never asked when the repository was named elsewhere, so the person's untracked `gone.txt` and `deep/x` were overwritten with nothing saved and nothing said. A forced switch already asked in both cases (defects 38 and 80).

**Fix:** a forced creation (`-f`, `--force`, `--discard-changes`) now calls `gitRepoElsewhere` and `gitDirtyWrites` before the no-repository return, as a forced switch does. Forms that name the current repository (`--git-dir=.git --work-tree=.`) now ask too instead of being restored. This is built on #451 (the forced-create block) and on #482 (`lineSetsGitRepo`, for the inline and `export` forms).

**Effect:** more lines are warned about: every forced creation that follows a command that may make a repository, and every one given `--git-dir`, `--work-tree` or `GIT_DIR`. Tests: `prototype/cmd/synapse/gitforcedcreateelsewhere_test.go` (the loop, strict and capture, 16 lines, 24 subtests failing on the base; the three controls and the `--discard-changes` line pass on it) and `TestForcedBranchCreateInARepositoryElsewhereAsks` in `prototype/internal/effects/gitrepo_test.go` (7 asks in a folder with no repository failed on the base). CI: 3367 tests, 0 failed, 4 skipped (4 allowed), analysis coverage 85.7%. Round 7 rerun (2026-12-26): 5439 of 5439 rows unchanged.
