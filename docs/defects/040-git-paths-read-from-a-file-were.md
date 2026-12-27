# Defect 40: git paths read from a file were not asked about

## Overview

Defect 40 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): git paths read from a file were not asked about. It was recorded on 2026-12-26. It is tracked as issue #413. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git checkout --pathspec-from-file=F`, `git restore --pathspec-from-file=F`, `git checkout HEAD --pathspec-from-file=F`, with `--pathspec-file-nul`, with the file as a separate word, with an abbreviated option (`--pathspec-from-f=F`), and the same options on `git stash push` and `git rm`.

**Cost:** with the paths in a file, the rule saw a `checkout` or `restore` with no path operand and no force option, and returned as if nothing was overwritten. The line ran without asking, and undo did not restore the changed file git overwrote: after undo the folder differed by `changed work/kept`. `effexplain` called each line recoverable. Found by the review of #402; it is older than that change.

**Fix:** `gitWrites` (`readonlyforms.go`) now reports a `checkout`, `restore`, `stash` or `rm` that carries `--pathspec-from-file` or `--pathspec-file-nul`, in any unambiguous abbreviation git accepts, so the line asks. Reading the file and judging its paths was not done: the file may not exist yet when the analysis runs, may come from an earlier part of the line, or may be `-` (standard input), and asking is the fail-closed answer. The paths of a file that exists and is not changed by the line could be judged later as an improvement.

**Effect:** more lines ask, only those that name the option. Tests: `prototype/internal/effects/gitpathspecfile_test.go` (11 of 12 rows fail on the base) and `prototype/cmd/synapse/gitpathspecfile_test.go`, which runs each line through the loop in strict and capture mode, declines the ask, and checks the changed file is untouched.
