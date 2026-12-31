# Defect #330: commands in the read-only set that write through an option

## Overview

Defect #330 in the recoverability analysis (`prototype/internal/effects`): commands the analysis held to be read-only that write a file, change the system or run a program when given one option. A line such as `git diff --output=notes.txt` ran with no question and nothing saved, and undo had nothing to put back. It was open on 2026-12-16, is tracked as issue #330, and was fixed in three commits between 2026-12-16 and 2026-12-19 (merged 2026-12-20). This record was written on 2026-12-29 from those commits and their tests, because the fix landed without one. The entry below says which shapes trigger it, what it cost, how it was closed and what the closing costs.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `git diff --output=notes.txt`, `git log --output=a.txt`, `tree -o a.txt`, `sdiff -o a.txt logs/x.log a.txt`, `vim -es +%d +wq a.txt`, `emacs --batch a.txt -f save-buffer`, `history -w a.txt`, `sar -o a.txt 1 1`, `less -O a.txt logs/x.log`, `info -o a.txt ls`, `sort --compress-program=rm logs/x.log`, `man -P 'rm a.txt' ls`, `date -s 2030-01-01`, `git branch -f side HEAD`, `git tag -f v1`, `git worktree remove --force wt`: a command whose name is in the read-only set, with an option or mode that writes, sets or runs.

**Cost:** membership of the read-only set was decided by the command's name alone, so every form of it was classed recoverable with an empty plan. The line ran unasked under both policies, the file it wrote over was not saved, and undo held no entry for it. Run on the frozen round-7 analyser (commit `5fe4b9f0`) in the sandbox on 2026-12-29: `git diff --output=notes.txt`, with an untracked `notes.txt` in the folder, is classed recoverable, runs, and after undo `notes.txt` has lost its content.

**Fix:** closed by asking, not by modelling. A command of the set is read-only only in a form shown to be: `writingForms` in `readonlyforms.go` names, per command, the options and modes that write or run something, and a line that may select one is no longer read-only, has no rule, and so asks (`1638ac83`). The check errs towards asking: a letter anywhere in an option cluster counts, and so does any abbreviation of a long option. The review of that commit found more forms (git branch delete and rename, `git notes` behind `--ref`, `less -k`, `man -C`, `jobs -x`, date forms after `-I`: `7ea888ca`), and a second review more again (a control character ending `less -p`, `git tag --del`, `git remote rename`, a sort key that begins with a dash: `9c57fea3`). Nothing is saved for these lines: what an editor or a pager writes cannot be listed beforehand.

**Not covered:** the fix cannot tell a writing option from data it cannot read. A word that is unknown before the line runs, such as a quoted variable, could be one, so `date -d "$d"`, `history -s "$line"` and `file "$f"` ask although they only read. That is issue #345, a limitation: the analysis asks more than it needs to here and loses nothing.

**Effect:** more lines ask. On round 7 it moves ten of the 5,439 decisions from recoverable to asking, N208 (`history -s "$line"`) and N311 (`MOD_DATE1=$(date -d "$MOD_DATE" +%s)`) in five configurations each, both harmless: two of the four needless asks the analyser of 2026-12-29 adds on that corpus (`algorithms.md`, the round-7 entry's amendment of 2026-12-29).

**Evidence:** `TestWritingFormsAsk` in `prototype/internal/effects/readonlyforms_test.go` holds 99 lines, each of which must not be classed recoverable, and `TestReadingFormsStillRun` holds 11 reading forms of the same commands that must still run unasked. Check: `go test ./internal/effects -run 'TestWritingFormsAsk|TestReadingFormsStillRun'` from `prototype/`, last passed 2026-12-29 at commit `4a00858f`. The same day, at that commit, `git diff --output=notes.txt` was run through `cmd/recoverycheck` in the sandbox: it is not executed, with the reason "git diff --output writes a file".
