# Defect #468: `git rm` of a pathspec saved nothing, and of a staged change dropped the staged version

## Overview

Defect #468 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `git rm` of a pathspec saved nothing, and of a staged change dropped the staged version. It was recorded on 2026-12-26. It is tracked as issue #468, and it was numbered defect 68 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git rm -qf ':/tracked.txt'` and `git rm -qf 'track*'` on a file with an uncommitted line; `git rm -qf f` on a file staged as one version and edited again.

**Cost:** the adapter saved only an operand that named an existing path literally. A `:/` pathspec or a glob named none, so the line asked, undo promised nothing, and the file with its uncommitted line was gone. For a literal path the file came back, but `git rm` also drops the index entry, and undo did not put it back: the staged version was lost and only the working copy returned. Both reproduced on the real tool with a failing-first loop test.

**Fix:** `gitRm` in `adapters.go` asks git which index entries the operands name (`ls-files -s -z --full-name`, read-only, run through `dryChecked`), saves each file that exists as a removal, and records for each entry an inverse `update-index --add --cacheinfo <mode>,<blob>,<path>` from the blob the index held. An entry that is unmerged asks, since one entry cannot restore three stages. With resolution off, or a failed listing, the line asks.

**Not covered:** `git rm --cached` returns before this and still records nothing for the dropped index entry.

**Effect:** `git rm` lines in a repository are now resolved, so with resolution off they ask. Tests: `prototype/cmd/synapse/gitrm_test.go` (the loop, strict and capture, six lines, twelve rows failing on the base) and `prototype/internal/effects/gitrm_test.go` (seven failing on the base). Round 7: see the report on #468.
