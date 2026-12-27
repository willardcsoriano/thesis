# Defect 90: `mv .git old.git && git init` was not warned about, and undo failed and left HEAD on the wrong branch

## Overview

Defect 90 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `mv .git old.git && git init` was not warned about, and undo failed and left HEAD on the wrong branch. It was recorded on 2026-12-27. It is tracked as issue #469. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `mv .git old.git && git init -q` (also `;`, `mv -T`, `mv --no-clobber`, `mv .git ../old.git`, `cp -a .git old.git && rm -rf .git && git init -q`, `git init -q && git add -A` after it).

**Cost:** the analysis recorded the move of `.git` but not the new `.git` that `git init` makes, so undo had nothing to remove there. Moving `old.git` back onto a `.git` that now held a fresh repository failed ("directory not empty"), `old.git` stayed behind, and HEAD stayed on the new repository's default branch instead of the branch the person was on. The line ran without a question, and nothing said undo could not take it back. Found in the review of #436.

**Fix:** a `git init` (in the working folder, or in a folder named as its argument) whose target `.git` an earlier part of the same line moved or removed now raises an unrecoverable issue, so the line asks and the prompt says undo cannot take it back. It was first a check of its own (`gitInitOverMoved`); once `git init` is modelled (#417, `gitInit` in `adapters.go`) the same question comes from `gitInit`, which asks when the line removed or moved the `.git` it would make, and the separate check was dropped. Undo itself is unchanged: modelling the new `.git` as created would still leave a non-empty directory that `os.Remove` cannot take away, and the old repository's refs are the thing worth keeping.

**Not covered:** a `git init` that creates `.git` where none was moved is not recorded as created in general (a plain `git init -q` followed by undo leaves the new `.git`; not checked here whether #486 covers it). `git clone` or `git init --separate-git-dir` over a moved `.git`, and a `GIT_DIR` set in the environment, are not read. A `git init` in a later step of the loop, after the move ran in an earlier step, is not seen, because the analysis works one line at a time.

**Effect:** a line that moves or removes a repository and then makes a new one now asks. Tests: `prototype/cmd/synapse/gitaside_test.go` (the loop, strict and capture, 7 lines, each failing on the base, and a guard that a plain `mv .git old.git` is still undone with the same HEAD and refs and is not warned about), `prototype/internal/effects/gitinit_moved_test.go` (12 lines that must ask, all failing on the base, and 5 that must not raise this issue). Round 7: see the report on #469.
