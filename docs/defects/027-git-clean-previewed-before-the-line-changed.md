# Defect 27: `git clean` previewed before the line changed what it reads

## Overview

Defect 27 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `git clean` previewed before the line changed what it reads. It was recorded on 2026-12-16. It is tracked as issue #314. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `rm .gitignore; git clean -fdq`, or any line whose earlier part changes an ignore file, an exclude file, git's settings, a repository folder or the index.

**Cost:** the analysis asked git what `git clean` would remove before the line ran, so files that stopped being ignored were neither saved nor warned about. Confirm and then undo lost them, with the analysis strict.

**Fix:** not modelled, failed closed. `git clean` is confident only when the line holds nothing but `cd`, read-only commands and that one clean, joined by `;` or `&&`, outside any loop, substitution, pipe or background job, and the git directory and `info/exclude` are plain files under `.git`. Every other line with `git clean` is shown as one undo may not restore. A first fix that tracked what earlier parts change was dropped after its review found four shapes it missed: a clean in a loop condition, a removal or a clean running beside it, and a git directory or exclude file elsewhere.

**Effect:** more lines with `git clean` are warned about, including harmless ones such as `rm x; git clean -fd`, which is accepted. Test: `prototype/cmd/synapse/gitclean_after_test.go`. Round 7: none of the 5,439 decisions changes.
