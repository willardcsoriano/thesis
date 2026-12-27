# Defect 80: `git rm` and `git mv` in a repository named by `GIT_DIR` or `GIT_WORK_TREE` on the line

## Overview

Defect 80 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `git rm` and `git mv` in a repository named by `GIT_DIR` or `GIT_WORK_TREE` on the line. It was recorded on 2026-12-26. It is tracked as issue #482. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `GIT_DIR=r2/.git GIT_WORK_TREE=r2 git rm -f keep.txt`, the same after `export GIT_DIR=r2/.git GIT_WORK_TREE=r2`, with `env`, and `GIT_DIR=r2/.git GIT_WORK_TREE=r2 git mv -f keep.txt untracked.txt`, run in a folder that is itself a repository.

**Cost:** the two variables name another repository, so git removes or overwrites that repository's `keep.txt` and `untracked.txt`. The analysis judged the line against the folder it ran in, called it recoverable, captured the folder's own copy and ran it unasked. The other repository's uncommitted edits were gone, and `synapse undo` restored the wrong files. Two causes: `git rm` and `git mv` never asked when a repository was named elsewhere, and the check that did ask for `reset --hard`, `checkout`, `restore`, `switch`, `stash` and `git clean` (defect 38) read only the process environment and the caller's, so a `NAME=value git ...` prefix or an earlier `export` on the line itself was never seen. Those callers asked only because another check also fired.

**Fix:** `git rm` (without `--cached`) and `git mv` call `gitRepoElsewhere`, and `gitRepoElsewhere` now also asks when the line's own scope has set either variable, or when the analysis cannot tell (`lineSetsGitRepo` in `gitrepo.go`). The command-line forms (`--git-dir`, `--work-tree`, `-c core.worktree`) are the business of #448 and are not changed here.

**Effect:** a line that sets `GIT_DIR` or `GIT_WORK_TREE` for a git command that overwrites files now asks with the reason "GIT_DIR or GIT_WORK_TREE may be set" instead of the reason from a later check. Tests: `prototype/cmd/synapse/gitrmmvenv_test.go` (the loop, strict and capture, 11 lines, 10 subtests failing on the base) and `TestGitRmAndMvInARepositoryNamedByTheEnvironmentAsk` in `prototype/internal/effects/gitrepo_test.go`. CI: 3283 tests, 0 failed, 4 skipped (4 allowed), analysis coverage 85.7%. Round 7 rerun (2026-12-26): 5439 of 5439 rows unchanged.
