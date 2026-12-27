# Defect #478: changes inside a moved folder lost after `cd`, a remade folder or `chmod`

## Overview

Defect #478 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): changes inside a moved folder lost after `cd`, a remade folder or `chmod`. It was recorded on 2026-12-26. It is tracked as issue #478, and it was numbered defect 77 while the log was one file. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

**Command shape:** `mv sub moved && mkdir sub && echo x > sub/f && echo y > moved/f`, `mv sub moved && cd moved && echo x > f` (and `>>`, `: >`, `rm`, `sed -i`, a new file, a subshell `(cd moved && …)`), `mv sub moved && chmod 600 moved/g` (and `chmod u+x moved`, `chmod 700 moved/f moved/g`, `chmod -R go-rwx moved`).

**Cost:** after undo `sub/f` held `y` (the folder remade at the old name took the blame and the moved data was not captured), or `x` after a `cd` into the moved folder, or `sub/g` kept mode 600. Three causes, all in how a line that moved a folder is read, and none caught by defect 54's fix: `cd` asked the disk whether the folder exists and stayed where it was when it did not, so every relative path after `cd moved` was resolved in the wrong folder (the same held for a folder the line made, `mkdir d && cd d && echo x > f`, which recorded a create beside it); `add` treated an effect on a path "made by this line" as covered, so a translated effect on the data the move carried off was swallowed when the line had remade that name; and a mode change was never translated to the folder's old name at all, and `chmod -R` walked the moved name on disk, where nothing exists yet, so it recorded nothing.

**Fix:** `st.cd` follows a folder the line made or moved (`st.isDir`). A change to the folder's own mode, or to anything inside it, is translated through `destroyMoved` like a write, and recorded without touching the overlay when the line remade the old name (`addOriginal`). A recursive mode change of a moved folder walks the folder where its data is on disk (`diskTree`), records each entry at the moved name, which `destroyMoved` maps back, and skips what the line removed since the move.

**Not covered:** a folder moved twice in one line (`mv sub moved && mv moved moved2`) is not restored by undo, with or without a change inside it; it fails the same way on main and is #496. Stacked on defect 54 (#430, PR #440, which stacks on #431).

**Effect:** the loop test `prototype/cmd/synapse/movedfolderchanges_test.go` runs 30 lines through the loop, strict and capture, undoes each and compares every file's content and mode: 38 of the 60 runs failed on the base, all pass now. Unit tests in `prototype/internal/effects/movedfolderchanges_test.go` check the plan and fail on the base. Round 7: see the report on #478.
