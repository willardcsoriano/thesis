# Defect 46: `git --git-dir=… --work-tree=… reset --hard` was analysed against the folder the line ran in

## Overview

Defect 46 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `git --git-dir=… --work-tree=… reset --hard` was analysed against the folder the line ran in. It was recorded on 2026-12-26. It is tracked as issue #401. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git --git-dir=../r2/.git --work-tree=../r2 reset -q --hard`, and the same with `HEAD~1`, run from inside another repository (`r1`) or from any folder.

**Cost:** `gitSplit` models `-C` and skips every other option that starts with a dash, so git's own `--git-dir`, `--work-tree`, `--namespace` and `--bare` were ignored and the analysis read the line as acting on the repository it ran in. It judged the line recoverable and captured the wrong repository's commit. After the line, `synapse undo` left the other repository at the commit the reset moved it to, or reset the wrong repository, and nothing warned beforehand. The space form (`--git-dir ../r2/.git`) read the value as the subcommand and was already unresolved by accident.

**What #401 reported was already fixed:** `git -C OTHER reset --hard` is analysed against OTHER and the gate's `GitHead` capture names OTHER's own folder; since #329 undo resets each repository in its own folder. The legacy capture in `precapture` does not run for an optioned reset (`classifier.IsGitResetHard` leaves it out, `precapture.Covered` says so), so it never read the id from the session's folder on this code. The fixture test for the issue's row, run from inside one repository against another, passes for `-C` on the code after #329.

**Fix:** `gitGlobal` (`gitSplit` is now its short form) reports when the options before the subcommand name a repository by `--git-dir`, `--work-tree`, `--namespace` or `--bare`, in both the `=` and the separate-word form, and reads the value as a value, not as the subcommand. `ruleGit` marks such a line opaque unless the subcommand only reads, so the loop asks and says undo will not bring it back. Modelling the options (resolving the work tree and the repository the options give, including how they combine with `-C`) was rejected: the cost is a second repository model for a form that is rare in what a person types, and asking is the safe answer.

**Not changed:** several `-C` options on one command (git composes them, `gitSplit` keeps the last) are not looked at, and neither are `GIT_DIR` and `GIT_WORK_TREE` set in the environment of the line (`GIT_DIR=../r2/.git git reset --hard`).

**Effect:** tests: `prototype/cmd/synapse/gitreset_fromrepo_test.go` runs the four lines from inside a repository through the loop with the analysis strict and, when the loop did not warn, undoes them and compares both commits and the files; two of the four fail on the code before the fix. `prototype/internal/effects/gitretarget_test.go` covers the option forms, which fail on the code before the fix too.
