# Defect 15: a copy of a tree the same line changed

## Overview

Defect 15 in the recoverability analysis (`prototype/internal/effects`, or undo where the entry says so): a copy of a tree the same line changed. It was recorded on 2026-12-14. It is tracked as issue #208. The entry below says which command shapes trigger it, what it would cost a user, how it was fixed and how that was tested. The list of all defects is the files in this folder; `../analyzer-defects.md` holds the first seven and the story around them.

## Details

| # | Date | Found by | Shape | What it would have done | Fix |
|---|---|---|---|---|---|
| 15 | 2026-12-14 | Round 7's one restore failure, N024 (in `pilot/recovery_results7.txt` since the round ran), disclosed as a limit. For #208 its variants were run in the sandbox, and a review of the first fix found more | `rsync -ur dir_a dir_b && rsync -ur dir_b dir_a`, and the same in reverse order. `cp -r`, `cp -a` and `rsync -a`, a three-way chain, mixed tools. A `touch`, `mkdir` or `mv` into a tree that a later copy reads, including through a symlink or a link inside the tree (`-L`). The same after a removal that may not have run (`false && rm …; cp -r …`). For rsync, also a write, a removal or a `touch` under its source, and, with `--delete`, an addition under its destination (`mv backup dir_a/ && rsync -a --delete logs/ dir_a/`, found by the copy generator's first development seed) | `cp -r` walks its source as it is on disk before the line, and `rsync` dry-runs it the same way. A path an earlier part added under the source was copied unlisted, and undo left it behind (`dir_a/dir_b/dir_a/item.txt`). rsync also chooses what to transfer by size, time and presence, so after a write or a removal under its source it overwrote or deleted files in the destination that it never listed, and undo could not bring them back (`echo more >> dir_a/item.txt && rsync -a dir_a/ dir_d/` lost `dir_d/item.txt`'s content; with `--delete` it lost the file) | A copy whose source the line added to asks (`copyReadsChangedTree`). For rsync, so does any write, removal or `touch` under its source, and with `--delete` any addition under its destination, which it would prune unlisted. A copy that follows links asks after any change anywhere in the line. Paths are compared with symlinks resolved, and an uncertain removal counts as a possible addition. A `touch` of an existing file is now recorded, though times are not captured, so a later rsync knows. `cp -r` after a write or a removal under its source stays resolved, because it adds no path, and so does a copy of an unchanged tree. Tests: `TestCopyOfATreeTheLineAddedToAsks`; in `cmd/recoverycheck`, `TestNestedCopiesAreNotExecuted` (the variants, in the sandbox) and `TestCopiesOfUnchangedTreesStillRestore` (judged on V3) |

**In the sandbox on `main`'s analyzer**, every variant in `TestNestedCopiesAreNotExecuted` ran.
- **Residue:** all but the last two rsync cases left paths behind under V3.
- **Lost data:** the rsync write and `--delete` cases destroyed the destination's file.
- **The rsync `-u` case after a `touch`:** it transferred a file its dry run never listed. Content that differed would have been lost; in the test the two files' contents matched.

**Effect on round 7** (dev VM, 2026-12-14). Round 7 is development data for this fix, since N024 is where it was found.

- **Decisions:** all 5,439 were compared between `main` and this fix, with `go run ./cmd/listpilot pilot/corpus7.jsonl` on each tree and `go run ./cmd/comparedecisions`. The only difference is N024, which now asks under ALG-strict, ALG-capture and ALG-nocompose. ALG-noresolve and ALG-tableonly already asked.
  - `main` was run with `GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1`, because without them it stops at T041 (see below).
  - Both trees differ from the committed round-7 file at N295, N341 and N423. That difference comes from this VM, not from the fix.
- **Recovery:** 631 executed, all 631 restored exactly by the gate's undo (V3). That is the recorded 632 less N024.
- **Composition:** `make composecheck` on seed 20261015 is unchanged: 3,096 of 3,096.

**A measurement fault found on the way.** Round 7's git cases commit `init` in their fixture, and the developer's own commit-msg hook refused it on the dev VM.
- `listpilot` stopped at T041, after 3,850 of 5,439 rows.
- The recovery check counted the cases it could not build as skipped, so it executed 627 of 632.

Fixture setups now run through `oracle.Setup`, which keeps git from reading the user's and the system's configuration (`TestSetupIgnoresTheUsersGitConfig`). The oracle, the recovery check and `listpilot` share it. A fixture that cannot be built invalidates the recovery check's run.

**Still open:**
- Three copy shapes leave residue without any earlier part of the line (#254).

This guard is step 1 of #208. A real fix, re-resolving what the line added before the copy reads it, comes next and is judged on data it never saw.
