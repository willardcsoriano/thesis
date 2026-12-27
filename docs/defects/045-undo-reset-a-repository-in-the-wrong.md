# Defect 45: undo reset a repository in the wrong folder, and kept one commit for a line that reset two

## Overview

Defect 45 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): undo reset a repository in the wrong folder, and kept one commit for a line that reset two. It was recorded on 2026-12-26. It is tracked as issue #329. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git -C r1 reset --hard HEAD~1` and `cd r1 && git reset --hard HEAD~1`, run from a folder that holds the repository but is not one; and a plan that captures two repositories (`git -C r1 reset --hard HEAD~1 && git -C r2 reset --hard HEAD~1`).

**Cost:** the journal entry kept one commit id (`Entry.GitReset`) and undo ran `git reset --hard <id>` in the folder the command ran from. For a repository somewhere else that failed with "not a git repository" and the repository stayed at the older commit; `synapse undo` said "nothing was undone". With two captures only the second id was kept, so neither repository came back.

**Fix:** the entry holds each repository with its own commit (`Entry.GitRepos`, a folder and a commit id), the gate and the recovery check write it, and `Apply` and `ApplySafely` reset, and stash uncommitted changes in, each repository in its own folder. `Entry.GitReset` is still read, for journals written before and for the legacy capture, which always means the folder the command ran in; `Entry.GitResets()` merges the two. The undo preview names the repository when it is not the working folder.

**Not changed:** a line with two git commands that change files is still not trusted for the listing of what it changes (#318), so in the loop it asks and says undo will not bring it back; the two-repository journal is tested at the gate (`TestCaptureTwoRepositoriesResetsEachInItsOwn`), where the plan is built by hand. Several `-C` options on one command (git composes them, `gitSplit` keeps the last) are not looked at here.

**Recovery check (2026-12-26):** it undoes with `undo.Apply`, and `synapse undo` runs `undo.ApplySafely`, which also sets aside what is there and stashes uncommitted changes. On the curated rows V3 is exact with both. With `ApplySafely` V1 and V2 each recover one more row (S45, where `Apply` stops on an existing file). The instrument was not changed, so the figures stay comparable with the committed results.

**Effect:** tests: `prototype/cmd/synapse/gitreset_otherrepo_test.go` runs each line from outside the repositories through the loop (`undo.Apply`) and through `synapse run` then `synapse undo`, and compares both commits and the folder's files afterwards; `prototype/internal/gate/gate_test.go` covers the two-repository entry. The tests fail on the code before the fix.
