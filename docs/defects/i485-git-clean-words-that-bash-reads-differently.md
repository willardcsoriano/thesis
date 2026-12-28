# Defect #485: `git clean` words that bash reads differently from the parser: a carriage return, a tilde after `=`

## Overview

Defect #485 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `git clean` words that bash reads differently from the parser: a carriage return, a tilde after `=`. It was recorded on 2026-12-26. It is tracked as issue #485, and it was numbered defect 82 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `git clean -fd -e keep<CR>zz` (a carriage return not before a newline, in a repository with untracked `keep` and `u`) and `git clean -fd -e a=~` (untracked `a=~` and `u`).

**Cost:** bash keeps a carriage return as an ordinary character, so `-e keep<CR>zz` is one exclude pattern that matches nothing and both files are removed. The parser ended the word at the carriage return, read `zz` as a path and listed nothing to save, so both files were lost with the analysis off and in strict mode. Bash also expands a tilde after `=` in a word that starts like an assignment, so `-e a=~` is a pattern naming the home folder; the analysis kept it as typed, listed `a=~` as excluded and did not save it. Undo reported nothing it could not restore.

**Fix:** two readers of the line were wrong, so both are fixed. In `precapture.planClean` (the copy made before the line runs) a line that holds a carriage return is marked incomplete, and as a `git clean` line if it mentions `clean`, so `Covered` is false and the person is told undo may not put the files back; `gitClean` gives such a line no dry run (the guard #460 added), while what `rm` and a redirect name in it is still saved. For a tilde after `=` or `:`, a `git clean` holding such a word is marked incomplete. The check is made for `git clean` words alone: bash keeps `rm ./a=~`, `rm a:~` and `cd x:~` as written, and refusing such a word everywhere lost what those lines removed, with no warning and the analysis off. Its dry run is still made: `shellWord` leaves the tilde unquoted, so the dry run's shell reads the word as the line's does and the listed files are saved. `effects.gitClean` (strict and capture) marks a clean whose source holds a carriage return, `=~` or `:~` unresolved, so it asks and says it cannot list what is removed beforehand.

**Not covered:** every other spelling that bash reads differently from the parser is still the open list of #367, with the backquote and backslash-newline forms in #460. The check in `effects` looks at the source text, so a quoted `'a=~'`, which bash leaves alone, asks too.

**Effect:** a few more lines ask. Tests: `prototype/cmd/synapse/gitclean_options_test.go` (four new rows), `prototype/internal/effects/analyze_test.go`, `prototype/internal/precapture/precapture_test.go`, and `prototype/cmd/synapse/tildenames_test.go` (the `rm` and `cd` lines a check in `plainWord` had lost). Measured on the merged head (2026-12-27) with `precapture/cleanplan.go` and `effects/gitclean.go` as on main: the strict rows for `-e keep<CR>zz` and `-e a=~`, the unit test in `effects` and the `Covered` rows for `-e a=~` and `-e keep:~` fail.
