# Defect 88: `rm -d` of an empty folder recorded no removal

## Overview

Defect 88 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): `rm -d` of an empty folder recorded no removal. It was recorded on 2026-12-27. It is tracked as issue #505. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `rm -d dir`, `rm --dir dir`, `rm --di dir`, `rm --d dir` and the same in a cluster (`rm -fd dir`, `rm -df dir`, `rm -rd dir`), where `dir` is empty.

**Cost:** the rule for `rm` handled files and recursive removal only. With `-d` and no `-r`, a folder operand matched neither, so the line recorded no effect and read as harmless: nothing was saved first, and undo could not bring the folder back. It was found while fixing #489, where it showed up as a "missing dir" for an ordinary mode-755 folder.

**Fix:** with `-d`, `--dir` or an abbreviation of it (`--d` and `--di` are the only ones, since no other `rm` option starts with "d"), an empty folder now records a `Remove`, which is captured to the trash and put back with its mode (defect 84). A folder that is not empty now, cannot be read, or was made earlier in the same line asks (`removeEmptyDir` in `internal/effects/rules.go`). This differs from `rmdir`, which records nothing for a folder that is not empty because it fails there; here the line may empty the folder first, so it asks.

**Not covered:** a folder emptied earlier in the same line (`rm f && rm -d dir`) asks and is not modelled.

**Evidence:** `prototype/internal/effects/rmd_test.go` (every spelling and the full, unreadable and plain-file cases; 5 of its rows fail on the base), `prototype/cmd/synapse/rmdir_flag_test.go` (the loop runs ten lines in folders of mode 755, 555 and 500, under strict and capture, with the question approved, and undo must give back every byte and the mode with no warning; 54 of 60 subtests fail on the base, the remaining 6 are the non-empty line, which asks with a warning on both), and `prototype/cmd/recoverycheck/nowritedir_test.go` (the recovery check's undo-from-capture variant now runs `rm -d`, `--dir`, `-fd` and `-rd` as well, and adds mode 755; 15 failures on the base). `make ci`: 3332 tests ran, 0 failed, 4 skipped, analysis coverage 85.8%. Round 7 rerun: `5439 5439 changed 0 []`.
