# Defect #462: with the analysis off, a write inside a substitution was not saved

## Overview

Defect #462 in the text scans that protect a line when the analysis is off (`SYNAPSE_ANALYSIS=off`, `prototype/internal/precapture` and `prototype/internal/classifier`): a write inside a command or process substitution was not saved and sometimes not asked about. It was recorded on 2026-12-27. It is tracked as issue #462, and it was numbered defect 89 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Table of Contents

- [Overview](#overview)
- [Details](#details)

## Details

**Command shape:** `x=$(cp a important); rm u`, the same with `tee` or `sed -i`, `v=$(cp a important)`, `rm u > >(rm a); sleep 1`, and a backquote form.

**Cost:** with `SYNAPSE_ANALYSIS=off` the copy and edit scans read the first match of a command name up to the next `|`, `;` or `&`, and `)` is none of those. So `cp a important)` named a destination that does not exist, nothing was saved, and `rm u > >(rm a)` read only the first `rm`. Confirm and then undo lost the overwritten or removed file with no warning, and `v=$(cp a important)` ran without being asked.

**Fix:** `classifier.SubstitutionCommands` cuts every simple command out of every `$(...)`, backquote and `<(...)` or `>(...)` with the shell parser, at any depth. `precapture.Backup` reads each one as a line of its own for content backups, trash and permission changes. `precapture.Covered` requires each one to be covered, and says no when the line does not parse or a backquote holds a backslash. `ClassifyForDir` applies the `cp` overwrite check to each.

**Not covered:** content backups are restored on undo even when the line never wrote the file, so `rm u; false && x=$(cp a important)` puts the old `important` back over a later edit. This holds for a plain `rm u; false && cp a important` too, so it is a limit of undo, not of substitutions (raised as #509).

**Effect:** more lines with a substitution are saved or warned about.

**Evidence:** `prototype/cmd/synapse/off_substitution_test.go` (the loop, 11 lines, 9 failing on the old code), with unit tests in `prototype/internal/classifier/substitution_test.go` and `prototype/internal/precapture/precapture_test.go`.
