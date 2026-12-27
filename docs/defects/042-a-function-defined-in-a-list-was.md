# Defect 42: a function defined in a list was never called as far as the analysis could see

## Overview

Defect 42 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a function defined in a list was never called as far as the analysis could see. It was recorded on 2026-12-26. It is tracked as issue #415. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `f() { unlink dir_a/item.txt; } && f`, `true && f() { … } && f`, `f() { … } || f` and `function f { … } && f`. With `;` in place of `&&` the line already asked.

**Cost:** the shell parser reads `f() { … } && f` as a function whose body is the whole list, where bash takes only the compound command as the body and then runs `f` as the next part of the list. The analysis saw a definition, which runs nothing, and never the call, so the removal inside it was classed recoverable and ran with no question. Undo then left the file missing. A plain `rm` was still asked about by the pattern list, so the loop lost a file only for a deleting command the list does not name (`unlink`); the sandboxed recovery check, which uses the analysis alone, lost it for `rm` too.

**Fix:** a function definition whose body is a list, negated or backgrounded is unresolved, so the line asks. Tests: `prototype/internal/effects/fnlist_test.go` (11 of its 15 lines fail without the fix) and `prototype/cmd/synapse/functionlist_test.go` (the `unlink` rows fail without the fix; declining leaves the file).
