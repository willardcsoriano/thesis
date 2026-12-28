# Defect #432: `git add`, `git rm --cached` and `git mv` changed the index and were called recoverable with an empty plan

## Overview

A defect of the recoverability analysis (`prototype/internal/effects`), tracked as issue #432 and part of #367. `git add`, `git stage`, `git rm --cached` and `git mv` rewrite the index, but the plan held no copy of it, so `synapse undo` left what was staged as the command had made it. The entry below lists the shapes, what now captures a copy of the index, where the command asks instead, and how that was tested.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `git add tracked.txt`, `git add -A`, `git add .`, `git add -u`, `git add -f FILE`, `git add -N FILE`, `git stage FILE`, `git rm --cached FILE`, `git rm --cached -r .` and `git mv OLD NEW`. Found as the follow-up of #404, which covered the index for `reset`, `checkout REV -- FILE` and `restore`; the `git mv` row was found while testing this one.

**Cost:** `git add` fell through to the list of subcommands that are safe because they leave the working tree alone, and `git rm --cached` returned at once, so the plan held nothing. After either, `git status` and `git diff --cached` differed from before and `synapse undo` did not put them back. `git mv` records the file move, but the rename it makes in the index was not.

**Fix:** each of these captures a copy of `<gitdir>/index`, the way `reset` and `restore --staged` do, and takes the line rule of [defect 27](027-git-clean-previewed-before-the-line-changed.md) (one such command plus `cd` and read-only commands). A dry run (`-n`, `--dry-run`, or any unique prefix of it) changes nothing and captures nothing, unless a later `--no-dry-run` cancels it (`git add -n --no-dry-run f` is a real add); reading stops at `--`. `git rm` without `--cached` removes files, which are captured as before, and counts as a changing command on the line, so `git rm f && git clean -fd` is untrusted and asks.

**Not changed:** the objects `git add` writes into the object store stay (they are new files nothing refers to, and `git gc` removes them), and `git add -A && git commit -m x` asks (checked with the loop on 2026-12-26), so the commit is warned about rather than undone.

**After merging #393 ([defect 38](038-git-reset-hard-checkout-restore-switch-and.md)):** a repository named by `--git-dir`, `--work-tree` or `GIT_DIR` is not the one whose index is copied, so the index copy asks in those cases (`gitIndexWrite` calls `gitRepoElsewhere`); `TestGitIndexCommandsNamingARepositoryAsk` has seven lines, five of which read as safe without it.

**Outside any repository, or through a link (review of #441):** git resolves a link in the working folder before it looks for the repository. `repoRoot` does the same for a folder that exists (#335), so a line that reaches a repository through an existing link copies that repository's index and is undone, and walks the path as written for a folder that is not there yet. `gitIndexRepo` asks when the line sets `GIT_DIR` or `GIT_WORK_TREE` for the command (`export`, a prefix assignment or something the analysis cannot read, through `gitRepoElsewhere`), when the folder or an ancestor, as written or with its links resolved, is a link made earlier on the same line (the line's links are recorded under the resolved folder, so checking only the written path missed `ln -s o p && git -C p add f` from a session folder that was itself reached through a link: fifth review of #441), and when a folder not there yet is below a link into another repository. With no repository at all git fails by itself, so nothing asks. `TestGitIndexOutsideTheRepositoryAround`, `TestGitIndexThroughALinkIsSaved`, `TestGitDryRun` and `TestPlainGitRmBesideAClean` cover these; `TestIndexLinesThroughALinkAreUndone` and the rows of `TestRewindLinesAreUndoneOrSaidNotToBe` run them through the loop.

**A repository the line brings (fourth review of #441):** "no repository at all" is read from the disk before the line runs, and an earlier part of the line can put an existing repository where git will look (`mv o p && git -C p add f`, `ln -s o/.git .git && git add -A`), whose staged version `git add` then overwrote unasked. `gitRepoBrought` asks when the line moves a folder to the working folder or above it, moves, links or writes a `.git` there, or moves or symlinks something into a `.git` there (`mkdir -p p/.git && mv o/.git/* p/.git/`, found by probing the fix). A repository the line makes or copies (`git init`, `cp -r`) is a new one that undo removes, so those still run. The price is that renaming a folder that has no repository and running `git init` and `git add` in it on one line asks. `TestIndexLinesOnARepositoryTheLineBringsAreUndoneOrSaidNotToBe` runs the lines through the loop and compares what git shows in every repository after undo; `TestGitIndexOutsideTheRepositoryAround` holds the lines that must not ask.

**Effect:** these lines are undone exactly. Tests: `prototype/cmd/synapse/git_rewind_test.go` runs 17 rows through the loop with the analysis strict and compares the branch, the index, the diffs and the tree after undo (15 of the 17 failed on the unfixed code; the two that passed are dry runs), and a second test requires the single-command rows to be undone, never asked about; `prototype/internal/effects/resolvers_test.go` checks the plan. A line with two of these commands, `git add -A && git mv a b`, asks.
