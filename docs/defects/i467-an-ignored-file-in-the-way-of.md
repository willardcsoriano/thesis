# Defect #467: an ignored file in the way of an unforced switch was overwritten unwarned

## Overview

Defect #467 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): an ignored file in the way of an unforced switch was overwritten unwarned. It was recorded on 2026-12-26. It is tracked as issue #467, and it was numbered defect 67 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `git checkout dev`, `git switch dev`, `git switch --detach dev`, `git checkout dev~0`, and `git switch -c nb dev` or `git checkout -b nb dev`, where `dev` tracks a file that the working tree holds as an ignored file with other content (`.gitignore` lists `cfg.local`, `dev` tracks it, a local `cfg.local` stands on `main`).

**Cost:** git refuses an unforced switch only over an untracked file that is not ignored. An ignored file is overwritten (`--overwrite-ignore` is the default) and the line exits 0. The analysis left every unforced switch alone, on the reasoning in defect 37, so the local content was replaced and nobody was asked. For a line that creates a branch at a start point, the line asked, but only because it makes a branch, and undo switched back and deleted the branch without bringing the ignored file back: `cfg.local` did not exist afterwards. Found by the review of #435; measured on main and on #435's head.

**Fix:** an unforced switch or checkout with no paths now reads the target commit too, and a line that creates a branch reads its start point. For these lines only the files git ignores count: `ls-files --others --ignored --exclude-standard --directory` through the read-only resolver lists them (a folder that is all ignored is listed once), and the target's files that stand there as one are saved, as in defect 37. An ignored folder where the target has a file, or an ignored file where it has a folder, makes the line ask. An untracked file that is not ignored is left to git, which refuses and changes nothing. A name that is no commit (a path of the index, a branch git would make from a remote) writes nothing here and does not ask.

**Not covered:** the ignore rules are read from the working tree as it is before the line, which is what git uses to decide, but a `.gitignore` that the target branch changes is not predicted. Undo of a plain branch switch still does not switch back; only the saved file is restored.

**Effect:** more lines save a file: an unforced switch over an ignored file. Tests: `prototype/cmd/synapse/gituntracked_test.go` (`TestIgnoredFileInTheWayOfAnUnforcedSwitchIsSavedOrAskedAbout`, ten lines in the strict and capture modes; eighteen rows failed on the base) and `TestGitUnforcedSwitchOverIgnoredFiles` in `internal/effects`. Round 7: see the report on #467.
