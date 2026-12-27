# Defect #486: `git init` left the `.git` folder it made behind after undo

## Overview

A defect in the recoverability analysis (`prototype/internal/effects`): `git init` recorded nothing, so undo left the new repository behind. It was recorded on 2026-12-26 and is tracked as issue #486 (#417 was closed as its duplicate). No file was lost, but a line reported as undone was not. The entry below says which command shapes trigger it, what it cost, how it was fixed and how that was tested.

## Details

**Command shape:** `git init`, `git init -q fresh`, `git -C ../plain init`, `git init deep/er/fresh`, `mkdir made && git init made`.

**Cost:** the git adapter recorded nothing for `git init` (it sat in the set of subcommands treated as local-safe), so the line was called recoverable with no created path. Undo then had nothing to remove, and the repository stayed in the folder. Nothing was lost, but "undone" was untrue: a later command in that folder (`git clean`, `git reset --hard`) acted on a repository the person had asked to take back.

**Fix:** `gitInit` (`internal/effects/gitinit.go`) records the `.git` folder as a create when it is not there yet, and each missing folder on the way to the target (`git init fresh`, `git init a/b/c`), shallowest first. A folder that already holds a repository is left alone (re-running `git init` there only adds missing template files). The line asks when it cannot say what git will make: `--bare`, `--separate-git-dir`, `--template`, an option it does not know, more than one folder, or a repository named by `--git-dir`, `--work-tree`, `GIT_DIR` or `GIT_WORK_TREE`.

**What undo does with it:** the analysis lists the `.git` folder only, not the files git puts in it. `undo.Apply` removes a created folder only when empty, so it would leave `.git` behind; `ApplySafely`, the undo the person runs, first sets aside everything inside a created folder that the entry does not list, then removes the folder. The loop test therefore undoes with `ApplySafely`. The sandboxed recovery check (`cmd/recoverycheck`) uses `Apply`, so it would still report a `git init` row as left behind. Whether it should use `ApplySafely` is an open decision, not changed here.

**Not covered:** a repository made by `git clone` or by copying a `.git` in is a different adapter. A reinit in a folder that already holds a repository does not list the template files it may add.

**Tests:** `prototype/internal/effects/gitinit_test.go` and `prototype/cmd/synapse/gitinit_test.go` (the loop, strict and capture, 12 lines each; 18 of the 24 subtests fail without the fix, the other 6 pass either way).
