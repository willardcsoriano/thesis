# Defect #460: `git clean`'s dry run was built from source text, so a backquoted substitution could turn a quoted pathspec into a command

## Overview

Defect #460 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `git clean`'s dry run was built from source text, so a backquoted substitution could turn a quoted pathspec into a command. It was recorded on 2026-12-26. It is tracked as issue #460, and it was numbered defect 62 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** ``if false; then echo "`git clean -fd -e \"p\" -- \"q;rm -f important;\"`"; fi``, found in the review of #452.

**Cost:** the dry run that previews `git clean` was assembled from slices of the line's source text. Inside a backquoted substitution in double quotes the shell strips the `\"` escapes before it parses, but the slice kept them, so the quoting turned inside out: what the line showed as a quoted pathspec ran as a command when the dry run ran. `important` was deleted although the line itself runs nothing, and what the person approved read as a `git clean` with a quoted pathspec. The `$( )` spelling was safe, because the parser keeps its escapes and the word is then not a plain one.

**Reproduced (2026-12-26):** a dry run run for real in a fresh repository with a file `important` removed it, and a `touch` written the same way made a file, for each of `-- "q;…"`, `-e "x;…"`, `--exclude="x;…"` and a pathspec with an apostrophe.

**Fix:** it landed on main through #452 (`024487e8`) and, for the backquote itself, `9cd84c77`; this PR keeps only the record and the tests. `shellWord` in `cleanplan.go` writes each plain word from its parsed parts, never from the line's source text, so what the dry run is given is what the shell read: a quoted part is written in single quotes (with `'\''` for an apostrophe), and a pattern character in an unquoted part stays live so the pattern still expands in the dry run as it will in the line. A `git clean` inside a backquoted substitution is not previewed at all: `planClean` marks such calls in `p.backtick`, and the plan says it cannot be previewed, so the line is asked about.

**Not covered:** a `git clean` that is not a plain word list (a variable, a substitution, a backslash) still makes no dry run, as before, and is asked about.

**Tests:** `prototype/internal/precapture/quotedpreview_test.go`: seven lines run through a real dry run in a real repository (the file survives and no marker file appears; the five backquoted lines get no dry run, the two others are run), the dry run's text for four word shapes, and the spellings that make no dry run, now including the backquote under an `if`. Measured on the merged head (2026-12-27): with the backquote skip switched off `TestPreviewIsSkippedWhereTheQuotesCannotBeRead` fails; with the skip off and `shellWord` replaced by a slice of the source text, `TestPreviewNeverRunsWhatTheLineOnlyQuotes` (two lines), `TestPreviewQuotesEachWordByItsValue` and `TestPreviewIsSkippedWhereTheQuotesCannotBeRead` fail.
