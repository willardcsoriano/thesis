# Defect #353: with the analysis off, only some of the files a line's redirects overwrite were saved

## Overview

Defect #353 is in the list path, the mode a user gets with `SYNAPSE_ANALYSIS=off`, not in the recoverability analysis: before a line with a `>` redirect ran, the prompt promised a copy of what it overwrites, and only the file after the last `>` was copied. `date > a; date > b` lost `a`, and a redirect inside a `trap` or a `bash -c` script was lost the same way. It was open on 2026-12-16, is tracked as issue #353, and was fixed in two commits that day (merged 2026-12-17). This record was written on 2026-12-29 from those commits and their tests, because the fix landed without one. The entry below says which shapes trigger it, what it cost and how it was closed.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `date > a; date > b`, `date > a 2>b`, `date | tee a > b`, `trap 'date > a' EXIT`, `bash -c "date > a; echo $HOME"`: a line with more than one truncating redirect, or with one inside a script the shell runs later.

**Cost:** the list path found what to copy by scanning the line's characters for its last `>` and took the word after it. Every other file the line truncates was overwritten with no copy, while the prompt said the old content would be kept. The user was asked, said yes on that promise, and undo then restored one file and reported success. Run on the frozen round-7 commit (`5fe4b9f0`) through its loop on 2026-12-29, every question answered yes: after `date > a; date > b` and undo, `b` is back and `a` holds the date; after `trap 'date > a' EXIT` and after `date > a 2>b`, `a` holds the date. No warning was printed in any of the three.

**Fix:** the line is parsed as bash and every redirect that truncates is read, including those in the script after a shell's `-c`, in `eval`'s arguments and in a `trap`'s action (`readRedirects` in `prototype/internal/classifier/redirect.go`, `4278b8e6`). Each named file is copied before the line runs and restored by undo. Where the file cannot be told from the line, a name known only when the line runs, the copy is not promised: the prompt says undo will not restore it. A file the line may write somewhere else is not saved either, since undo would put the old copy over later edits: a relative name after a change of folder, or `~/` in a line that sets `HOME`. FIFOs, sockets and devices are never copied, since opening one can block (`ea7fb7c5`). So the defect is closed by saving and restoring where the file is known, and by a warning in the prompt where it is not.

**Not covered:** the list path stays a character scan for its verdicts and asks more than it needs to. Since #612 (2026-12-28) a line that is not one of the plain shapes this mode is known to save also carries the warning, though its files are still copied: of the lines above, the `trap` and `bash -c` ones.

**Effect:** none on the analysis's decisions, which do not use this path. In round 7's pattern-list arm (L0) the related fix for #210, which reads redirects from the same parse, removed nine claims of a copy the list did not have (`algorithms.md`, the round-7 entry's amendment of 2026-12-29).

**Evidence:** `TestEveryRedirectedFileIsUndone` in `prototype/cmd/synapse/redirect_backup_test.go` runs eight lines through the loop with the analysis off, undoes each and checks that both files hold what they held; `TestUnknownRedirectTargetIsNotPromised` holds four lines whose file is not known and checks the prompt's wording; `TestUndoKeepsLaterEditsToFilesTheLineNeverWrote` and `prototype/internal/classifier/redirect_elsewhere_test.go` hold the files that must not be saved. Check: `go test ./cmd/synapse -run 'TestEveryRedirectedFileIsUndone|TestUnknownRedirectTargetIsNotPromised|TestUndoKeepsLaterEdits'` and `go test ./internal/classifier -run 'Redirect'` from `prototype/`, last passed 2026-12-29 at commit `4a00858f`.
