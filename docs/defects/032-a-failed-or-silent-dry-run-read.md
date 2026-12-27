# Defect 32: a failed or silent dry run read as "nothing to lose"

## Overview

Defect 32 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a failed or silent dry run read as "nothing to lose". It was recorded on 2026-12-25. It is tracked as issue #316. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `tar -xf cut.tar` and `unzip cut.zip` on a truncated archive, `git reset --hard`, `git checkout -- .`, `git restore .`, `git stash` in a repository whose index cannot be read, `rename .txt .md *.txt` with util-linux `rename`, and `apt-get install` when the simulation fails without printing an `E:` line.

**Cost:** each adapter read the output of a dry run and ignored how it ended. A listing cut short by an error stood for everything the command would touch, so the analysis could call a command that overwrites or removes files confident, with nothing captured. util-linux `rename -n` prints nothing without `-v`, so the dry run was silent by design and read as "renames nothing". No loss was demonstrated on a real run; each row below was reproduced on the real tool with a failing-first test.

**Reproduced on the real tool (2026-12-25):** tar and zip (truncated archive listed the members before the cut, then exited non-zero), git (corrupt `.git/index` printed nothing on standard output and exited non-zero), util-linux `rename.ul -n` (nothing printed, exit 0; with `-nv` it prints each rename; exit 4 means no file matched). The Perl `rename` is not affected: its `-n` prints each rename. The apt row is covered by a fake runner only, since a simulation that fails without `E:` was not produced on this machine.

**Fix:** one helper, `dryChecked` in `adapters.go`, runs a dry run inside the status wrapper that `rsync` and `git clean` already used, and treats a non-zero status or a missing status line as unresolved, so the command asks. `rename` now passes `-n -v` and accepts exit 4. The soundness check understands the wrapper and still requires `-n` on rename. Test: `prototype/internal/effects/dryfail_test.go`; each case fails with the status check switched off.
